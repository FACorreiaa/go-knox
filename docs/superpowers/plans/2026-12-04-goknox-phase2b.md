# goknox Phase 2b (events, listeners, broadcasting) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give the Templ reference app typed events with sync and River-queued listeners, and Postgres-backed broadcasting over SSE with replay, channel authorisation and live dashboard notifications.

**Architecture:**
- All work is in the reference app `templates/templ/` (module `app`), plus the Caddy overlay and the packed archives.
- `internal/events` is a generic dispatcher. Queued listeners become River jobs `listener:<name>`, registered by the same `bootstrap.Boot` wiring in `serve`, `queue:work` and tests.
- `internal/broadcast` holds the publisher (one short autocommit tx per publish, serialised by an advisory lock so ids commit in order), the hub (one `LISTEN` connection per process, fan-out to local subscribers) and channel authorisation.
- `handlers/broadcast` streams SSE for `/broadcast` (session) and `/api/broadcast` (bearer token), with replay from a cursor.
- The last task updates docs, re-packs the archives and runs the full pipeline.

**Tech Stack:**
- Go 1.26, Echo v5.4.7, pgx v5, goose, River v0.51.2, templ, Tailwind v4, htmx 2, Alpine 3, Vite+.
- New: `htmx-ext-sse` 2.2.4 (npm, pinned exactly). **Unvetted**: Sonatype is offline (token expired). Write that in the final report.

**Spec:** `docs/superpowers/specs/2026-12-04-goknox-phase2-design.md` (sections "Sub-phase 2b" and "Constraints"). Phase 2a plan, for conventions: `docs/superpowers/plans/2026-12-04-goknox-phase2a.md`.

**Where to run:**
- Branch `phase-2b`, never `main`.
- Commands run from `templates/templ/` unless they say `(repo root)`.
- DB tests need Postgres on 54329: `make ref-db` (repo root). Never stop or remove the `goknox-pg` container.
- Single package: `cd templates/templ && TEST_DATABASE_URL=postgres://postgres:postgres@localhost:54329/app_test?sslmode=disable go test -p 1 ./<pkg>/... -run <Name>`. Full: `make ref-test` (repo root). Run `go tool templ generate` first whenever a `.templ` file changed.

## Global Constraints

**Code style**
- Plain code with explicit registration. No reflection-based registries: the dispatcher keys listeners by a zero-size generic key type (`key[E]{}`), not `reflect.Type`.
- Every route is in `routes/*.go`, every worker in `jobs.All` (or added by `Dispatcher.AddWorkers`), every periodic job in `commands.Schedule`, every listener in `events/register.go`, every channel in `routes/channels.go`.
- `jobs` must not import `services`. `internal/*` must not import `services`, `events` (app) or `routes`.

**Versions and build**
- `go 1.26` in go.mod. Echo ≥ 5.4.7. River v0.51.x. No new Go deps.
- `CGO_ENABLED=0` builds. New npm deps pinned exactly (`"htmx-ext-sse": "2.2.4"`).

**Database**
- New table via goose: `database/migrations/20261204000005_broadcasts.sql`. `tests.DB` already truncates it (with `RESTART IDENTITY`).

**Tests**
- No real network, SMTP or keys. DB tests don't call `t.Parallel()`.
- Tests that use `app/tests` live in external test packages (`package <pkg>_test`), as in 2a: `tests` imports `bootstrap`, so an internal test package would be an import cycle.
- Every SSE test goes through a real `httptest.Server` (the `tests.Stream` helper, Task 5), never `ServeHTTP`.

**Process**
- Commits are conventional and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never write into `platform/infra`.

**Pinned values**

| Setting | Value |
|---|---|
| Notify channel | `broadcasts`, payload = the row id as decimal text |
| Publish lock | `pg_advisory_xact_lock(hashtext('goknox-broadcast'))` |
| `BROADCAST_RETENTION` default | `1h` |
| `BROADCAST_HEARTBEAT` default | `20s` |
| Prune job | kind `broadcasts:prune`, every 10 min, `RunOnStart: true` |
| Replay page | 500 rows (query `LIMIT 501` to detect more) |
| Subscriber buffer | 64 messages; overflow drops the subscriber |
| Hub reconnect backoff | 100 ms doubling to 5 s cap |
| Hub connection `application_name` | `goknox-broadcast-hub` |
| Channels per stream | 1–20 |
| Channel name | `^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`, ≤ 100 bytes |
| Listener name | `^[a-z0-9][a-z0-9_]*$`; job kind `listener:<name>` |
| Broadcast job kind | `broadcast` |
| SSE headers | `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no` |
| Heartbeat line | `: ping\n\n` |

## Rulings this plan makes on the spec (for the reviewer)

1. **Listener bridge.** `ListenQueued` registers a `ListenerArgs{Name, Event json.RawMessage}` whose `Kind()` is `"listener:"+Name`. `Dispatcher.AddWorkers(w)` calls `river.AddWorkerArgs(w, ListenerArgs{Name: name}, worker)` once per queued listener. River v0.51.2 keys workers on the instance's `Kind()` and its kind regex `\A[\w][\w\-\[\]<>\/.·:+]+\z` allows `:`. `AddWorkerArgs` is exported but documented "internal only"; if River removes it, fall back to one kind `listener` with the name inside the args.
2. **One wiring for all processes.** `bootstrap.Boot(s)` calls `events.Register(s.Events, s)` and `routes.Channels(s.Channels)`. `bootstrap.NewServer` calls it (serve, tests, `route:list`). `commands.Work` gets a `Boot func(*services.Services)` field and calls it. `commands.Workers(s, deps)` = `jobs.All(deps)` + `s.Events.AddWorkers(...)`, used by both `Work.Run` and `tests.DrainJobs`. Listeners read `s.Queue` when they run, never at registration: `queue:work` sets it after creating its client, via `s.SetQueue`.
3. **`SendVerificationEmail` listener enqueues the existing mail job** (`jobs.SendVerificationEmailArgs`), as the spec says. Two hops, but the mailer stays in `jobs.Deps`.
4. **Dispatch order:** sync listeners (first error stops and is returned), then queued inserts, then the broadcast if the event implements `ShouldBroadcast`. In `DispatchTx`, sync listeners run before commit and outside the tx; their side effects survive a rollback. Documented on `DispatchTx`.
5. **Hub start** is `s.StartHub(ctx)`, not `services.New` (which `route:list` calls with a nil DB). `serve` passes its signal context, so on SIGTERM the hub closes every subscription and open streams end before Echo's 10 s graceful shutdown waits on them. `tests.New` starts one per client.
6. **Hub start order:** connect, `LISTEN broadcasts`, then read `coalesce(max(id),0)` as `lastSeen`, then signal ready. On every notification (and after every reconnect) it loads all rows with `id > lastSeen` in id order, so coalesced or missed notifications cost nothing.
7. **Too-old and ahead cursors use global ids, not per-channel ids.** With `oldest = coalesce(min(id), seqLast+1)` over the whole table and `seqLast = coalesce(pg_sequence_last_value('broadcasts_id_seq'), 0)`, a cursor `last > 0` gets `event: reset` iff `last+1 < oldest` (rows were pruned) or `last > seqLast` (cursor from another database, e.g. after `migrate:fresh`). A quiet channel with a valid cursor never resets. To keep "ids below `min(id)` were all pruned" true, prune deletes a contiguous id prefix: `DELETE FROM broadcasts WHERE id <= (SELECT max(id) FROM broadcasts WHERE created_at < now() - $1)`.
8. **Empty data still dispatches.** Browsers drop an event whose data buffer is empty, so every frame writes at least one `data:` line, and `reset` is `event: reset\ndata: reset\n\n`.
9. **Slow subscriber.** When a subscriber's 64-slot buffer is full the hub closes it (`ErrSlow`) instead of blocking fan-out. The stream ends; the client reconnects with its last id and replays.
10. **No gap between page render and connect.** The dashboard renders `sse-connect` with `last_event_id=<current max id>`, so anything published while the page loads is replayed.
11. **Client shim (verified in `htmx-ext-sse` 2.2.4 `sse.js` lines 196–230).** On a clean server close the browser reconnects natively and sends `Last-Event-ID`. The extension builds a *new* `EventSource` only when `readyState === CLOSED` (HTTP error, e.g. a 502 during a deploy), via the overridable `htmx.createEventSource(url)`, and that one carries no `Last-Event-ID`. So the shim stays, but it overrides `htmx.createEventSource` to append `last_event_id` (tracked from `htmx:sseMessage`'s `detail.lastEventId`) and adds a `reset` listener that reloads the page. It does not rewrite `sse-connect`.
12. **Guests may stream.** `/broadcast` has no `RequireAuth`; public channels work for guests, private ones are denied without a user.
13. **Request validation:** `channels` missing, empty after trimming, or more than 20 distinct names → 400. A name that fails the regex, matches no pattern, or fails its callback → 403. A cursor (header or query) that is not a non-negative int64 → 400.
14. **Demo publisher:** `POST /dashboard/notify` (authed, verified, CSRF) dispatches `events.NotificationSent{UserID, Message}`, a broadcast event on `user.<id>` rendered from `components.Notification`. The `UserRegistered` sync listener only logs.
15. **Caddy:** `encode` is skipped for `/broadcast` and `/api/broadcast`, so compression never buffers a stream.

---

## File structure (new and changed)

```
templates/templ/
  internal/events/events.go            NEW  Dispatcher, Listen, ListenQueued, Dispatch, DispatchTx, ListenerArgs, AddWorkers, ShouldBroadcast
  internal/broadcast/broadcast.go      NEW  Broadcaster, Pending, Message, SendArgs, ValidName, LastID, Prune
  internal/broadcast/hub.go            NEW  Hub, Subscription
  internal/broadcast/channels.go       NEW  Channels, Params, PrivateFunc
  internal/broadcast/sse.go            NEW  WriteEvent, WriteComment, Cursor helpers (CursorState, Replay)
  events/events.go                     NEW  UserRegistered, NotificationSent
  events/register.go                   NEW  Register(d, s)
  routes/channels.go                   NEW  Channels(c)
  handlers/broadcast/stream.go         NEW  Stream(s)
  handlers/dashboard/dashboard.go      MOD  Stream URL; Notify handler
  views/components/notification.templ  NEW
  views/layouts/app.templ              MOD  Page.Stream → hx-ext/sse-connect on <body>
  views/pages/dashboard.templ          MOD  notifications list + demo button
  database/migrations/20261204000005_broadcasts.sql  NEW
  jobs/broadcast.go                    NEW  BroadcastWorker, PruneBroadcasts*
  jobs/jobs.go, commands/schedule.go, commands/work.go, commands/serve.go  MOD
  commands/workers.go                  NEW  Workers(s, deps)
  services/services.go                 MOD  Events, Broadcast, Hub, Channels, SetQueue, StartHub
  bootstrap/app.go                     MOD  Boot; Work.Boot
  config/config.go                     MOD  BroadcastRetention, BroadcastHeartbeat
  handlers/auth/register.go            MOD  DispatchTx(UserRegistered)
  models/user.go, models/token.go      MOD  SessionVersionOf, TokenActive
  routes/web.go, routes/api.go         MOD
  tests/client.go, tests/jobs.go       MOD  hub start, DrainJobs via commands.Workers
  tests/sse.go                         NEW  Server, Stream, Event
  resources/js/sse.ts (+ sse.test.ts)  NEW  shim
  resources/js/app.ts, package.json, package-lock.json  MOD
  .env.example, AGENTS.md, README.md   MOD
overlays/proxy/caddy/Caddyfile         MOD  no encode on stream paths
internal/assets/*.tar.gz (repo root)   MOD  repack
```

## Review Focus

Failure modes the spec's test list doesn't cover. Each has a test in the named task.

1. **A valid cursor on a quiet channel must not reset, and a cursor ahead of the database must.** Task 6 (`TestReplayQuietChannelNoReset`, `TestReplayCursorAheadResets`).
2. **Deploys and air restarts with a dashboard tab open.** An open stream must end within 1 s of the serve context being cancelled. Task 3 (`TestHubStopClosesSubscriptions`) and Task 5 (`TestStreamEndsWhenHubStops`).
3. **One stalled client must not stall everyone.** A subscriber that never reads is dropped; others keep receiving. Task 3 (`TestHubDropsSlowSubscriber`).
4. **Junk input gives 400, never 500 or a hang:** `channels=` empty, 21 channels, `last_event_id=abc`, `-1`, `99999999999999999999`, `Last-Event-ID: x`. Tasks 5 and 6.
5. **Messages published between page render and SSE connect are not lost.** Task 7 (`TestDashboardStreamURLCarriesCursor`) plus the replay tests of Task 6.

---

### Task 1: Event dispatcher, queued listeners, `UserRegistered`

**Files:**
- Create: `internal/events/events.go`, `internal/events/events_test.go`, `events/events.go`, `events/register.go`, `commands/workers.go`
- Modify: `services/services.go`, `bootstrap/app.go`, `commands/work.go`, `tests/jobs.go` (`DrainJobs` uses `commands.Workers`), `handlers/auth/register.go`
- Modify tests that assert `SendVerificationEmailArgs` was inserted right after register: `tests/feature/verify_test.go`, `tests/tests_test.go` (check each; they now assert `ListenerArgs` kind `listener:send_verification_email`, or drain and assert the mail)

**Interfaces:**
- Produces (`internal/events`):
  - `type Dispatcher struct` (unexported fields)
  - `func New(queue *river.Client[pgx.Tx], log *slog.Logger) *Dispatcher` (Task 2 adds a broadcaster parameter)
  - `func (d *Dispatcher) SetQueue(q *river.Client[pgx.Tx])`
  - `func Listen[E any](d *Dispatcher, l func(ctx context.Context, e E) error)`
  - `func ListenQueued[E any](d *Dispatcher, name string, l func(ctx context.Context, e E) error)` — panics on a duplicate name or a name failing `^[a-z0-9][a-z0-9_]*$`
  - `func Dispatch[E any](ctx context.Context, d *Dispatcher, e E) error` (uses `queue.Insert`)
  - `func DispatchTx[E any](ctx context.Context, d *Dispatcher, tx pgx.Tx, e E) error` (uses `queue.InsertTx`)
  - `type ListenerArgs struct { Name string \`json:"name"\`; Event json.RawMessage \`json:"event"\` }`, `Kind() = "listener:" + Name`
  - `func (d *Dispatcher) AddWorkers(w *river.Workers)` — one `river.AddWorkerArgs` per queued listener; the worker unmarshals `Event` into `E` and calls the listener
- Produces (app): `events.UserRegistered{UserID int64 \`json:"user_id"\`}`; `func events.Register(d *ievents.Dispatcher, s *services.Services)`; `func bootstrap.Boot(s *services.Services)`; `func commands.Workers(s *services.Services, d jobs.Deps) *river.Workers`; `services.Services.Events *events.Dispatcher`; `func (s *Services) SetQueue(q *river.Client[pgx.Tx])` (sets `s.Queue` and the dispatcher's queue).
- `commands.Work` gains `Boot func(*services.Services)`. `Run`: connect pool → `s := services.New(cfg, pool, nil, log)` → `Boot(s)` → `workers := Workers(s, deps)` (unless the `Workers` override field is set) → create the River client → `s.SetQueue(client)` → start.

- [ ] **Step 1: Write the failing tests** (`internal/events/events_test.go`, `package events_test`, DB via `tests.DB`; River via an insert-only client on that pool)

```go
func TestSyncListenersRunInOrderAndStopAtFirstError(t *testing.T)
// three Listen[ping] appending "a","b","c"; "b" returns errBoom.
// Dispatch returns errors.Is(err, errBoom); recorded == ["a","b"].

func TestQueuedListenerInsertsJob(t *testing.T)
// ListenQueued[ping](d, "notify_me", ...); Dispatch(ctx, d, ping{N: 7}).
// rivertest.RequireInserted on kind "listener:notify_me" with Event JSON {"n":7}.

func TestDispatchTxRollbackDropsQueuedListeners(t *testing.T)
// begin tx; DispatchTx; rollback. SELECT count(*) FROM river_job WHERE kind='listener:notify_me' == 0.
// Same with commit == 1.

func TestDuplicateQueuedNamePanics(t *testing.T)   // and TestInvalidQueuedNamePanics ("Bad-Name")

func TestAddWorkersRunsQueuedListener(t *testing.T)
// AddWorkers into river.NewWorkers(); run a River client with those workers (rivertest.NewWorker
// or a short-lived client as in tests.DrainJobs); assert listener received ping{N: 7}.
```

Feature test (`tests/feature/register_test.go` or the existing verify test): register → `rivertest.RequireInserted` kind `listener:send_verification_email`; `c.DrainJobs()` → one verification mail in `c.Mail().Sent()`.

- [ ] **Step 2: Run them and check they fail.** `go test -p 1 ./internal/events/... ./tests/feature/... -run 'Listener|Queued|Dispatch|Register|Verif'` → FAIL (package missing).
- [ ] **Step 3: Implement.** `events/register.go` lists: `Listen[events.UserRegistered]` that logs `"user registered"` with `user_id`; `ListenQueued[events.UserRegistered](d, "send_verification_email", …)` that does `s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: e.UserID}, nil)`. `register.go` replaces its direct `InsertTx` with `ievents.DispatchTx(ctx, s.Events, tx, events.UserRegistered{UserID: u.ID})` in the same tx. `services.New` builds `Events: events.New(queue, log)`. `NewServer` calls `Boot(s)` before routes; `bootstrap.Commands` sets `Work.Boot: Boot`. `DrainJobs` uses `commands.Workers(c.svc, deps)` — check `DrainJobs` keeps draining jobs inserted by jobs it runs (the listener's mail job).
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** `feat(templ): typed event dispatcher with River-queued listeners`

---

### Task 2: Broadcasts table, publisher, broadcast job, prune, broadcast events

**Files:**
- Create: `database/migrations/20261204000005_broadcasts.sql`, `internal/broadcast/broadcast.go`, `internal/broadcast/broadcast_test.go`, `jobs/broadcast.go`, `jobs/broadcast_test.go`
- Modify: `config/config.go`, `tests/tests.go` (`Config()` if it lists fields), `jobs/jobs.go`, `commands/schedule.go`, `internal/events/events.go`, `services/services.go`

**Interfaces:**
- Consumes: Task 1 `Dispatcher`, `SetQueue`.
- Produces (`internal/broadcast`):
  - `type Message struct { ID int64; Channel, Event, Data string }`
  - `func New(db *pgxpool.Pool, queue *river.Client[pgx.Tx]) *Broadcaster`; `func (b *Broadcaster) SetQueue(q *river.Client[pgx.Tx])`
  - `func (b *Broadcaster) To(channels ...string) Pending`
  - `func (p Pending) Send(ctx context.Context, event, data string) error` — rejects zero channels, an invalid channel name, an empty event or one containing CR/LF. One tx: advisory lock, one insert per channel, one `pg_notify('broadcasts', <last id>)`, commit.
  - `func (p Pending) SendTx(ctx context.Context, tx pgx.Tx, event, data string) error` — same validation, then `queue.InsertTx(ctx, tx, SendArgs{...}, nil)`; writes nothing to `broadcasts`.
  - `type SendArgs struct { Channels []string \`json:"channels"\`; Event, Data string }`, `Kind() = "broadcast"`
  - `func ValidName(channel string) bool`
  - `func LastID(ctx context.Context, db *pgxpool.Pool) (int64, error)` — `coalesce(max(id),0)`
  - `func Prune(ctx context.Context, db *pgxpool.Pool, olderThan time.Duration) (int64, error)` — contiguous prefix delete (Ruling 7)
- Produces (`internal/events`): `New(queue, b *broadcast.Broadcaster, log)`; `type ShouldBroadcast interface { BroadcastOn() []string; BroadcastAs() (event, data string, err error) }`. `Dispatch` calls `b.To(...).Send`, `DispatchTx` calls `SendTx`, after listeners and queued inserts.
- Produces (app): `jobs.BroadcastWorker` (calls `broadcast.New(d.DB, nil).To(args.Channels...).Send`), `jobs.PruneBroadcastsArgs` (kind `broadcasts:prune`) + worker using `d.Config.BroadcastRetention`; `config.BroadcastRetention time.Duration \`env:"BROADCAST_RETENTION" envDefault:"1h"\``, `config.BroadcastHeartbeat time.Duration \`env:"BROADCAST_HEARTBEAT" envDefault:"20s"\``; `services.Services.Broadcast *broadcast.Broadcaster`; `SetQueue` also sets the broadcaster's queue.

Migration: `broadcasts(id bigserial primary key, channel text not null, event text not null, data text not null, created_at timestamptz not null default now())`, `CREATE INDEX broadcasts_channel_id ON broadcasts (channel, id)`. Down drops the table.

- [ ] **Step 1: Write the failing tests**

```go
func TestSendInsertsRowPerChannelAndNotifies(t *testing.T)
// LISTEN broadcasts on a separate pgx.Conn; To("a","b").Send(ctx,"note","hi").
// two rows (channels a,b, event note, data hi); one notification whose payload == max id.

func TestSendValidates(t *testing.T)
// To().Send → error; To("bad name") → error; Send(ctx,"","x") → error; Send(ctx,"a\nb","x") → error.

func TestConcurrentPublishersCommitInIdOrder(t *testing.T)
// 2 goroutines × 50 Sends on channel "c"; while running, a third goroutine polls
// SELECT id FROM broadcasts WHERE id > $last ORDER BY id and advances $last to the max seen.
// After both finish and a final poll: the ids the poller collected == all 100 ids (none skipped).

func TestSendTxRolledBackPublishesNothing(t *testing.T)   // in jobs/broadcast_test.go, via tests.New + DrainJobs
// begin; s.Broadcast.To("c").SendTx; rollback; DrainJobs → 0 river_job kind "broadcast", 0 broadcasts rows.
// begin; SendTx; commit; DrainJobs → 1 broadcasts row.

func TestPruneDeletesContiguousPrefix(t *testing.T)
// rows id1(created_at now-2h), id2(now-30m), id3(now-2h, out of order), id4(now).
// Prune(ctx, db, time.Hour) deletes id1..id3 (everything <= max old id); id4 remains; returns 3.

func TestDispatchBroadcastsShouldBroadcastEvent(t *testing.T)   // in internal/events
// event type implementing ShouldBroadcast on ["c"] as ("evt","<p>x</p>"): Dispatch → one row.
// DispatchTx + rollback → no row and no broadcast job.
```

Job test: `PruneBroadcastsArgs` worker deletes old rows; `Schedule()` contains a periodic job of kind `broadcasts:prune` (follow the pattern the 2a prune jobs' tests use).

- [ ] **Step 2: Run them and check they fail.** `go test -p 1 ./internal/broadcast/... ./internal/events/... ./jobs/... ./commands/...` → FAIL.
- [ ] **Step 3: Implement** as in Interfaces. Register both workers in `jobs.All`; add the periodic job (10 min, `RunOnStart: true`) in `commands.Schedule`.
- [ ] **Step 4: Run the tests.** Same command: PASS. `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** `feat(templ): ordered broadcast publisher, broadcast job and prune`

---

### Task 3: Hub (LISTEN, fan-out, reconnect, replay, shutdown)

**Files:**
- Create: `internal/broadcast/hub.go`, `internal/broadcast/hub_test.go`
- Modify: `services/services.go` (`Hub`, `StartHub`), `commands/serve.go` (start it), `tests/client.go` (`tests.New` starts it, cleanup stops it)

**Interfaces:**
- Consumes: Task 2 `Broadcaster`, `Message`.
- Produces:
  - `func NewHub(db *pgxpool.Pool, log *slog.Logger) *Hub` — opens its own `pgx.Conn` from `db.Config().ConnConfig.Copy()` with `RuntimeParams["application_name"] = "goknox-broadcast-hub"`
  - `func (h *Hub) Run(ctx context.Context) error` — blocks; returns `nil` after ctx is cancelled and every subscription is closed with `ErrHubStopped`
  - `func (h *Hub) Ready() <-chan struct{}` — closed after the first `LISTEN` and `lastSeen` read (Ruling 6)
  - `func (h *Hub) Subscribe(channels []string) *Subscription`
  - `func (s *Subscription) C() <-chan Message`, `func (s *Subscription) Close()`, `func (s *Subscription) Err() error` (`ErrSlow`, `ErrHubStopped`, or nil after `Close`). `C` is closed when the subscription ends for any reason. `Close` is idempotent.
  - `func (s *Services) StartHub(ctx context.Context) error` — builds the hub, runs it in a goroutine, waits for `Ready` (10 s timeout), registers a closer that cancels and waits.
- Reconnect: on any listen error, close the conn, back off (100 ms doubling, 5 s cap, reset after a successful connect), reconnect, `LISTEN`, then load rows `id > lastSeen`. Loading happens in pages of 1000 until short.

- [ ] **Step 1: Write the failing tests** (`package broadcast_test`, DB via `tests.DB`)

```go
func TestHubDeliversToSubscriber(t *testing.T)
// Run hub; <-Ready; sub := Subscribe(["c"]); Send to "c" → message on sub.C() within 2s with ID, Event, Data.
// Send to "other" → nothing on sub.C() within 200ms.

func TestTwoHubsBothReceive(t *testing.T)     // two NewHub on the same pool, one Send, both subscribers get it

func TestHubReconnectReplaysMissed(t *testing.T)
// sub on "c"; SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name='goknox-broadcast-hub';
// immediately Send 3 messages; all 3 arrive on sub.C() in id order within 5s, no duplicates.

func TestHubDropsSlowSubscriber(t *testing.T)
// slow := Subscribe(["c"]) never read; fast := Subscribe(["c"]) read continuously.
// Send 100 messages; fast gets all 100; slow.C() is closed and slow.Err() == ErrSlow.

func TestHubStopClosesSubscriptions(t *testing.T)
// cancel ctx → sub.C() closed within 1s, Err() == ErrHubStopped, Run returned nil.
```

- [ ] **Step 2: Run them and check they fail.** `go test -p 1 ./internal/broadcast/... -run Hub` → FAIL.
- [ ] **Step 3: Implement** the hub. `serve` calls `s.StartHub(ctx)` with its signal context before starting Echo. `tests.New` calls it with a context cancelled in `t.Cleanup`, failing the test on error.
- [ ] **Step 4: Run the tests** with `-race`: `go test -race -p 1 ./internal/broadcast/...` → PASS. `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** `feat(templ): LISTEN/NOTIFY broadcast hub with reconnect replay`

---

### Task 4: Channel authorisation

**Files:**
- Create: `internal/broadcast/channels.go`, `internal/broadcast/channels_test.go`, `routes/channels.go`
- Modify: `services/services.go` (`Channels: broadcast.NewChannels()`), `bootstrap/app.go` (`Boot` calls `routes.Channels(s.Channels)`)

**Interfaces:**
- Produces:
  - `type Params map[string]string`
  - `type PrivateFunc func(ctx context.Context, u *models.User, p Params) bool`
  - `func NewChannels() *Channels`; `func (c *Channels) Public(pattern string)`; `func (c *Channels) Private(pattern string, fn PrivateFunc)` — both panic on a duplicate pattern or a pattern whose literal segments fail the channel-name regex
  - `func (c *Channels) Authorize(ctx context.Context, u *models.User, channel string) bool`
- Matching: split on `.`; same segment count; a `{name}` segment matches one non-empty segment and binds `p[name]`; literals match exactly; first registered match wins. Invalid name → false. Private with `u == nil` → false without calling `fn`.
- `routes/channels.go` is exactly the spec's example: `Public("announcements")`, `Private("user.{id}", …)` comparing `strconv.FormatInt(u.ID, 10) == p["id"]`.

- [ ] **Step 1: Write the failing tests** — table test `TestAuthorize`: public match for guest and user; private own id true; other id false; guest on private false (and `fn` not called); unknown channel false; `user.1.extra` false; `user.` false; invalid name `user 1` false; `TestDuplicatePatternPanics`.
- [ ] **Step 2: Run and check they fail.** `go test ./internal/broadcast/... -run 'Authorize|Pattern'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests:** PASS.
- [ ] **Step 5: Commit.** `feat(templ): broadcast channel authorisation`

---

### Task 5: SSE stream: live delivery, framing, heartbeat, auth and recheck

**Files:**
- Create: `internal/broadcast/sse.go` (framing part), `internal/broadcast/sse_test.go`, `handlers/broadcast/stream.go`, `tests/sse.go`, `tests/feature/broadcast_test.go`
- Modify: `routes/web.go`, `routes/api.go`, `models/user.go`, `models/token.go`

**Interfaces:**
- Consumes: Task 3 `Hub.Subscribe`, Task 4 `Authorize`, 2a `models.CurrentUser`, `auth.CurrentToken`, `auth.RequireToken`.
- Produces:
  - `func WriteEvent(w io.Writer, m Message) error` — `id: <ID>\nevent: <Event>\n`, then one `data: <line>\n` per line of `Data` split on `\r\n`, `\r` or `\n` (an empty `Data` writes one `data: \n`), then `\n`
  - `func WriteComment(w io.Writer, text string) error` — `: <text>\n\n`
  - `func handlers/broadcast.Stream(s *services.Services) echo.HandlerFunc`
  - `func models.SessionVersionOf(ctx context.Context, db DB, userID int64) (int, error)` (`pgx.ErrNoRows` if gone); `func models.TokenActive(ctx context.Context, db DB, id int64) (bool, error)` (exists and not expired)
  - Test helpers (`tests/sse.go`):
    - `func (c *Client) Server() *httptest.Server` — one per client over `c.e`, closed at cleanup
    - `func (c *Client) Stream(path string) *Stream` — GET through `Server()` with the client's headers and the jar's cookies; fails the test unless 200
    - `func (c *Client) StreamStatus(path string) int` — same request, returns the status and closes
    - `type Event struct { ID, Event, Data, Comment, Retry string }`
    - `func (s *Stream) Next(timeout time.Duration) (Event, bool)` — parses one frame (comment lines produce an `Event` with only `Comment`); false on EOF or timeout
    - `func (s *Stream) Closed(timeout time.Duration) bool` — true if the server ends the stream within timeout
- Routes: `e.GET("/broadcast", broadcast.Stream(s))` in `Web` (no auth middleware); `g.GET("/broadcast", broadcast.Stream(s), token)` in `API`.
- Handler order: parse and validate `channels` (Ruling 13) → authorise each with the token's user or `models.CurrentUser` → subscribe → set headers, `WriteHeader(200)`, flush → loop over `sub.C()`, a heartbeat ticker (`s.Config.BroadcastHeartbeat`) and `c.Request().Context().Done()`. At each tick, write `: ping` and flush, then recheck: token stream → `TokenActive`; session stream with a user → `SessionVersionOf` equals the connect-time `SessionVersion`. Recheck failure, subscription end or request done → return nil. The handler never touches the session after connect.

- [ ] **Step 1: Write the failing tests**

```go
// internal/broadcast/sse_test.go
func TestWriteEventFraming(t *testing.T)
// Data "a\nb\r\nc" → "id: 5\nevent: e\ndata: a\ndata: b\ndata: c\n\n"; Data "" → "...data: \n\n".

// tests/feature/broadcast_test.go (heartbeat set to 50ms via tests.WithServices where needed)
func TestStreamDeliversPublishedMessage(t *testing.T)    // guest, channels=announcements; Send → Event{ID,Event,Data}
func TestStreamHeaders(t *testing.T)                     // the three pinned headers
func TestStreamMultilineData(t *testing.T)               // "l1\nl2" arrives with Data "l1\nl2"
func TestStreamHeartbeat(t *testing.T)                   // Next returns Comment "ping" within 500ms
func TestStreamPrivateChannelOwnUser(t *testing.T)       // LoginAs u; channels=user.<u.ID> → 200
func TestStreamPrivateChannelOtherUser403(t *testing.T)  // user.<other> → 403; guest on user.1 → 403
func TestStreamUnknownChannel403(t *testing.T)           // channels=announcements,nope → 403
func TestStreamBadChannelsParam400(t *testing.T)         // missing, "channels=", " , ", 21 names → 400
func TestAPIStreamWithToken(t *testing.T)                // Authorization: Bearer <IssueToken>; /api/broadcast?channels=user.<id> → receives
func TestAPIStreamWithoutToken401(t *testing.T)
func TestStreamClosesAfterSessionVersionBump(t *testing.T) // UPDATE users SET session_version = session_version+1 → Closed(1s)
func TestStreamClosesAfterTokenRevoke(t *testing.T)        // DELETE token row → Closed(1s)
func TestStreamEndsWhenHubStops(t *testing.T)              // stop the client's hub → Closed(1s)
```

- [ ] **Step 2: Run and check they fail.** `go test -p 1 ./internal/broadcast/... ./tests/feature/... -run 'Stream|WriteEvent'` → FAIL.
- [ ] **Step 3: Implement.** Flush through `http.NewResponseController(c.Response())` or `c.Response().Flush()` (Echo v5.4.7 supports both).
- [ ] **Step 4: Run the tests** with `-race`: PASS. `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** `feat(templ): SSE broadcast stream for sessions and API tokens`

---

### Task 6: SSE replay: cursor, paging, reset, handoff

**Files:**
- Modify: `internal/broadcast/sse.go` (cursor part), `handlers/broadcast/stream.go`
- Test: `internal/broadcast/sse_test.go`, `tests/feature/broadcast_replay_test.go`

**Interfaces:**
- Consumes: Task 5 handler and helpers.
- Produces:
  - `func ParseCursor(header, query string) (last int64, ok bool, err error)` — query wins when both are set; empty → `ok=false`; not a non-negative int64 → error (→ 400)
  - `func CursorState(ctx context.Context, db *pgxpool.Pool, last int64) (reset bool, err error)` — Ruling 7, exactly
  - `func Replay(ctx context.Context, db *pgxpool.Pool, channels []string, after int64, limit int) ([]Message, error)` — `channel = ANY($1) AND id > $2 ORDER BY id LIMIT $3`
- Handler, between subscribe and the live loop: if a cursor is set, `CursorState`; on reset write `event: reset` / `data: reset` and go live delivering everything; otherwise `Replay(…, last, 501)`, write the first ≤ 500 and set `lastSent` to the last written id; if 501 came back, write `retry: 0\n\n` and return. Live loop skips messages with `ID <= lastSent`.

- [ ] **Step 1: Write the failing tests**

```go
func TestParseCursor(t *testing.T)   // "", "0", "42", query beats header; "abc", "-1", "99999999999999999999" → error

func TestReplayWithHeader(t *testing.T)      // publish 3; connect with Last-Event-ID: <id1> → ids 2,3 then live 4
func TestReplayWithQuery(t *testing.T)       // same via ?last_event_id=
func TestReplayBadCursor400(t *testing.T)    // ?last_event_id=abc and Last-Event-ID: -1 → 400
func TestHandoffNoDuplicate(t *testing.T)
// Publish 1..5 in a goroutine while connecting with cursor 0; collect until id 5;
// ids strictly increasing, each exactly once.
func TestReplayPagesOver500(t *testing.T)
// publish 1203 to "c"; loop: connect with the last id seen, read until EOF; each page ends with Retry "0"
// except the last, which then delivers live. Concatenated ids == all 1203, in order, no duplicates.
func TestReplayTooOldCursorResets(t *testing.T)
// publish ids 1..4 to "c", DELETE ids 1..3 (as prune would), connect with cursor 1
// → first Event is {Event:"reset", Data:"reset"}, then live delivery.
func TestReplayQuietChannelNoReset(t *testing.T)
// publish 1 to "quiet", then 50 to "busy"; prune nothing; cursor = quiet's id → no reset, no replay, then live.
func TestReplayCursorAheadResets(t *testing.T)   // publish 2; cursor 1000 → reset
```

- [ ] **Step 2: Run and check they fail.** `go test -p 1 ./internal/broadcast/... ./tests/feature/... -run 'Replay|Handoff|Cursor'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests** with `-race`: PASS. `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** `feat(templ): SSE replay with paging, reset and dedup handoff`

---

### Task 7: Client: htmx-ext-sse, shim, dashboard notifications, demo

**Files:**
- Create: `resources/js/sse.ts`, `resources/js/sse.test.ts`, `views/components/notification.templ`, `events/events.go` (add `NotificationSent`), `tests/feature/dashboard_stream_test.go`
- Modify: `package.json`, `package-lock.json`, `resources/js/app.ts`, `views/layouts/app.templ` (`Page.Stream string`), `views/pages/dashboard.templ`, `handlers/dashboard/dashboard.go`, `routes/web.go`, `../../overlays/proxy/caddy/Caddyfile`

**Interfaces:**
- Consumes: Task 2 `ShouldBroadcast`, `LastID`; Task 5 stream helpers.
- Produces:
  - `events.NotificationSent{UserID int64; Message string}` with `BroadcastOn() = ["user.<UserID>"]` and `BroadcastAs()` = `("notification", <components.Notification(Message, time.Now()) rendered to string>, err)`
  - `func dashboard.Notify(s *services.Services) echo.HandlerFunc` → `ievents.Dispatch(ctx, s.Events, NotificationSent{u.ID, "Test notification"})`, then 204. Route `POST /dashboard/notify` with `authed, verified`.
  - Dashboard sets `p.Stream = "/broadcast?channels=user.<id>&last_event_id=<LastID>"`. The layout puts `hx-ext="sse" sse-connect={ p.Stream }` on `<body>` only when `Stream != ""`.
  - Dashboard markup: `<ul id="notifications" sse-swap="notification" hx-swap="afterbegin">` and a button `hx-post="/dashboard/notify" hx-swap="none"`. Phase 1 look (plain Tailwind, indigo accent).
  - `resources/js/sse.ts`: `export function withLastEventId(url: string, id: string | null): string` (adds or replaces `last_event_id`, keeps other params) and `export function installSseShim(htmx): void` (tracks `detail.lastEventId` from `htmx:sseMessage` on `document`; sets `htmx.createEventSource = url => { const es = new EventSource(withLastEventId(url, last)); es.addEventListener('reset', () => location.reload()); return es }`). `app.ts` imports `htmx-ext-sse` after `htmx.org`, then calls `installSseShim(htmx)`. If `htmx-ext-sse` expects `window.htmx`, set it before the import, using a separate module imported first.
  - Caddyfile: `@compress not path /broadcast /api/broadcast` and `encode @compress zstd gzip`.

- [ ] **Step 1: Write the failing tests**

```go
func TestDashboardStreamURLCarriesCursor(t *testing.T)
// publish 2 rows; LoginAs verified user; GET /dashboard → body contains
// `sse-connect="/broadcast?channels=user.<id>&amp;last_event_id=<max id>"` and `hx-ext="sse"`.
func TestWelcomeHasNoStream(t *testing.T)            // GET / → AssertDontSee("sse-connect")
func TestNotifyBroadcastsToOwnChannel(t *testing.T)
// Stream /broadcast?channels=user.<id>; POST /dashboard/notify → 204; Next → Event "notification", Data contains "Test notification".
func TestNotifyRequiresAuth(t *testing.T)            // guest POST → redirect to /login
```

```ts
// resources/js/sse.test.ts (vp test)
withLastEventId('/broadcast?channels=a', null) === '/broadcast?channels=a'
withLastEventId('/broadcast?channels=a', '7') === '/broadcast?channels=a&last_event_id=7'
withLastEventId('/broadcast?channels=a&last_event_id=3', '9') === '/broadcast?channels=a&last_event_id=9'
```

- [ ] **Step 2: Run and check they fail.** `go tool templ generate && go test -p 1 ./tests/feature/... -run 'Dashboard|Notify|Welcome'` and `npx vp test run` → FAIL.
- [ ] **Step 3: Implement.** `npm install --save-exact htmx-ext-sse@2.2.4`.
- [ ] **Step 4: Run the tests:** PASS. `npx vp check && npx vp build`: PASS. `make ref-test` (repo root): PASS.
- [ ] **Step 5: Manual check** (record in the report): `npm run dev`, log in as `test@example.com`, open `/dashboard` in two tabs, click the button in one: the notification appears in both. Stop the server with a tab open: it exits in under 2 s. Restart it: the tab reconnects and anything sent while it was down appears.
- [ ] **Step 6: Commit.** `feat(templ): live dashboard notifications over SSE`

---

### Task 8: Docs, env, repack, full pipeline

**Files:**
- Modify:
  - `.env.example`: `BROADCAST_RETENTION=1h`, `BROADCAST_HEARTBEAT=20s`, with comments.
  - `AGENTS.md`: `events/` and `internal/events` (how to add an event, a sync listener, a queued listener, a broadcast event; queued names are permanent job kinds, so renaming one strands queued jobs); broadcasting (`To(...).Send` vs `SendTx`, channels in `routes/channels.go`, the stream URL, replay and `reset`); the hub needs a direct Postgres connection (`LISTEN` doesn't work through PgBouncer transaction pooling).
  - `README.md`: the live notifications demo on the dashboard.
  - `internal/assets/*.tar.gz` (repo root, via `make pack`).
- Test: the pipeline itself.

- [ ] **Step 1: Make the doc changes and commit them** (`docs(templ): events and broadcasting`). Packing reads tracked files only.
- [ ] **Step 2: Re-pack.** (repo root) `make pack && git add internal/assets && git commit -m "chore: repack templates for phase 2b"`.
- [ ] **Step 3: Full verification.** (repo root) `make pack-check test ref-test e2e`. Expected: every target passes and the output ends with `e2e: PASS`.
- [ ] **Step 4: Push the branch** (`git push -u origin phase-2b`). Merging to `main` is the user's call.
