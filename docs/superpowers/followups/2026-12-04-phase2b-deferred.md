# Phase 2b — rulings and deferred follow-ups

Recorded at the end of phase 2b (events, listeners, broadcasting). Plan:
`docs/superpowers/plans/2026-12-04-goknox-phase2b.md`.

## Rulings made during execution (supersede the plan where they differ)

1. `tests.Client.StopHub()` (and `Services.StopHub()`) added so feature tests can stop a client's hub.
2. `-race` runs only on `internal/broadcast`; feature tests run without it because of a pre-existing scs memstore race (present before 2b). **Resolved 2026-12-14:** the memstore race is gone (no `StopCleanup` call), and `go test -race ./...` reports no races; it is still not in CI, because the per-IP throttle tests are timing-sensitive under `-race`. **Later the same day:** the throttles read `Services.Now`, which `tests.New` stops, so no limit refills mid-test; `ref-test` and `inertia-test` run `go test -race`.
3. The hub reconnect test terminates only hub backends in `current_database()` (dev and test share one Postgres server).
4. Cursor = the larger of `Last-Event-ID` and `?last_event_id=` (not "query wins"): native EventSource reconnects keep the stale query and send the newer header.
5. `lastSent` starts at the cursor, so late live deliveries at or below it are dropped.
6. Every stream starts with `retry: 3000`; `retry: 0` only ends a full replay page (SSE `retry` is sticky).
7. "Too old" is per channel: `broadcast_prunes(channel, max_id)` watermarks, upserted by `Prune`; reset iff a requested channel was pruned past the cursor, or the cursor is ahead of the sequence. Replaces the global `min(id)` rule.
8. Final-review fix wave also added: `BROADCAST_RETENTION`/`BROADCAST_HEARTBEAT` must be > 0; `POST /dashboard/notify` throttled 10/min per user; 30 s safety poll on the hub's notification wait, plus a 10 s timeout on its load queries.
9. Open session streams also end on logout or session expiry (read-only session-store check at each heartbeat).
10. `queue:work` refuses to start without `Boot`; the production wiring has a test.

## Deferred (minor; triaged OK to defer by the final review)

- T1: Dispatcher.log stored but unused
- T1: non-tx Dispatch inserts queued jobs one by one, not atomic (InsertMany or doc)
- T1: untested — sync error stops queued inserts; nil queue with queued listeners errors
- T1: queue:work builds full services.New (session cleanup goroutine, Vite) just for Events
- T2: concurrency test never shown to fail without the advisory lock (no mutation check / RED)
- T2: schedule test counts jobs only, not kind broadcasts:prune; name TestScheduleHasInspireAndPrune stale
- T2: events DispatchTx broadcast test rollback-only, no commit+drain positive control
- T2: hand-rolled itoa in broadcast_test; dead 101-byte ValidName entry, 100-byte boundary untested
- T3: pre-existing scs memstore data race in services.New (present at d24d224: 81 reports in tests/feature, commands) — any -race run over tests.New users fails **Resolved 2026-12-14:** `services.New` no longer calls `StopCleanup`, which raced with the goroutine that creates its stop channel.
- T3: tests.DrainJobs compares Go-clock scheduled_at with DB now(); clock skew (~80ms on old container) made mail tests fail — pre-existing fragility. Resolved 2026-12-14 (see 2026-12-14-phase3b-deferred.md).
- T3: hub_test startHub stop() not goroutine-safe (called from goroutine + cleanup; can hang/race on failure) — use sync.OnceValue
- T3: backoff resets when LISTEN succeeds but max(id)/catch-up load then fails → 10 Hz reconnect loop on persistent post-LISTEN failure **Resolved 2026-12-15:** the backoff resets only once the hub has caught up (`TestHubBacksOffWhenCatchUpKeepsFailing`).
- T3: reconnect test relies on sends landing inside 100ms backoff window
- T3: StartHub timeout error drops underlying listen error
- T3: SIGTERM before hub Ready makes serve exit with error instead of nil
- T3: untested paging >1000 after reconnect and backoff schedule; dead `if err := h.Run(ctx)` branch in services.go
- T4: dead strings.Contains(name,".") check in channels.go:105
- T4: extra registration panics (shape-duplicate, repeated placeholder, nil fn, bad placeholder name) untested
- T4: silent shadowing — order matters, undocumented on Channels/Public
- T4: pattern >100 bytes accepted though unmatchable
- T5: stream keeps streaming into a 500 if session commit fails at WriteHeader (check res.Status after WriteHeader)
- T5: heartbeat recheck query has no timeout; a stalled DB blocks hub-stop handling until graceful cutoff **Resolved 2026-12-15:** each recheck gets one heartbeat, then the stream closes (`TestStreamClosesWhenRecheckStalls`).
- T5: tests/sse.go parser doesn't treat bare CR as a line end
- T5: no feature test for slow-subscriber stream end or nil-hub 503
- T5: repeated channels= params silently ignored after the first
- T6: prune landing between CursorState and Replay could skip rows without reset **Resolved 2026-12-15:** `broadcast.ReplayAfter` reads both from one snapshot (`TestReplayAfterSurvivesPruneBetweenItsReads`).
- T6: no exactly-500 / exactly-1000 pending test
- T6: TestReplayCursorZeroNeverResets lacks syncHub, can pass via live delivery
- T6: TestReplayBadCursor400 map+switch structure; replay() takes http.ResponseWriter not io.Writer
- T6: after a full page retry:0, a network-level reconnect failure (no 200) still uses 0 ms delay
- T7: app/events imports app/views/components (plan-mandated layering; add comment); BroadcastAs uses server-local time.Now
- T7: shim tracks last id only for events with sse-swap/sse: listeners; other event names replay after a hard reconnect
- T7: installSseShim untested; browser two-tab / restart-resume check not done
- T7: htmx-ext-sse lock entry lacks license field; package unvetted (Sonatype offline)
- T8: AGENTS.md "one hub per serve process" unverified wording; DispatchTx broadcast path could be explicit
- Final review: tabs that get 403 after logout keep retrying (htmx-ext-sse backoff capped at 64 s); the shim could close on 403.
- Final review: `broadcast_prunes` keeps one row per channel ever pruned (grows with distinct channels such as `user.{id}`).
- Final review: `commands/work_test.go` poll loop ignores early `Run` failure; `TestStreamDoesNotTouchSession` is a weak guard.

## Before merge

- Manual browser check — done 2026-12-09 (Chrome 158, built assets, `serve` only):
  - two dashboard tabs; two notifications appear live in both;
  - `serve` stopped, two rows inserted while down, `serve` restarted: both tabs replay exactly those two, no duplicates;
  - a notification after restart arrives once in both tabs;
  - logout in one tab ends both streams at the next heartbeat; reconnects get 403 with doubling backoff (0.5 s → 8 s seen).
- `htmx-ext-sse` 2.2.4 is unvetted (Sonatype offline).
