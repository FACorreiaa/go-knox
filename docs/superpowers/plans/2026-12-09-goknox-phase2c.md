# goknox Phase 2c — Workflows, CLI Prompts, Fold-ins — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add DBOS durable workflows (with an onboarding example that takes over the verification mail) to the templ reference app, make `goknox new` prompt for missing options on a terminal, and reject a trailing `\` in the app name.

**Architecture:**
- **DBOS system tables:** they live in the `dbos` schema. `database.Migrate` migrates them inside its existing advisory lock.
- **`queue:work`:** owns the only DBOS runtime. It has a fixed executor ID `worker` and a version pinned by `WORKFLOW_VERSION`. It registers every workflow by hand in `workflows/register.go`.
- **`serve`:** only enqueues workflows by name, through a `dbos.Client`.
- **The CLI:** gains a `prompter` interface. Its huh/v2 implementation runs only when stdin and stdout are terminals and `--yes` is absent.

**Tech Stack:**
- Go 1.26
- `github.com/dbos-inc/dbos-transact-golang` v1.10.0 (MIT)
- `charm.land/huh/v2` v2.0.3 (MIT)
- `golang.org/x/term` v0.49.0
- River v0.51.2, pgx v5, Echo v5

**Spec:** `docs/superpowers/specs/2026-12-04-goknox-phase2-design.md`, sections "Sub-phase 2c" and "Constraints (all sub-phases)".

## Global Constraints

**Process**
- Work on branch `phase-2c` from `main` (45b5535).
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never write into `platform/infra`.

**Versions and dependencies**
- Go: the ref app go.mod stays `go 1.26.10` (go-mail's floor). The CLI go.mod stays `go 1.26.0`.
- New Go deps are pinned in go.mod:
  - ref app: `github.com/dbos-inc/dbos-transact-golang v1.10.0`
  - CLI: `charm.land/huh/v2 v2.0.3` and `golang.org/x/term v0.49.0`
- These new deps are **unvetted**: the Sonatype checker is offline (token expired). Note this in each report.

**Build and packaging**
- The image stays distroless static (`CGO_ENABLED=0`): no cgo deps. Do not import `dbos/driver/sqlite`.
- Every task that changes `templates/templ/` or `overlays/` ends with `make pack`, and commits `internal/assets/*.tar.gz`. `make pack-check` must pass.

**Tests**
- No real network, SMTP or keys. Postgres from compose only (port 54329; container `goknox-ref-db-1`, which must never be stopped or removed).
- Use `go test -p 1` for DB packages. No `t.Parallel()` in DB tests.
- Full pipeline before the branch is done: `make pack-check test ref-test e2e` ends with `e2e: PASS`.

**DBOS constants (spec 2c.1)**
- Schema: `dbos`.
- Executor ID: `worker`.
- Application name: `workflows.AppName = "app"`.
  - DBOS wants `^[a-z0-9-_]{3,256}$`, which `APP_NAME` need not match.
  - The worker and every client must use the same value.
- Workflow name: `onboarding`.
- Workflow ID: `onboarding-<userID>`.
- Queue: `workflows`.

**Config (spec)**
- `WORKFLOW_VERSION`: default `"1"`, must be non-empty.
- `ONBOARDING_REMINDER_AFTER`: default `72h`, must be > 0.
- Both go in `.env.example` with comments.

**`goknox new` behaviour**
- A non-TTY run, or a run with `--yes`/`-y`, behaves exactly as today. That includes `goknox new` with no dir: `goknox: target directory required`, exit 1.

## Review Focus

1. **A `UserRegistered` listener job runs twice** (River retry after a crash). Expected: one workflow, one verification mail. The second enqueue returns the existing `onboarding-<id>` workflow. Test in Task 2.
2. **The user is deleted while the workflow sleeps.** Expected: the workflow finishes SUCCESS with no reminder; it does not error or retry forever. Test in Task 2.
3. **`WORKFLOW_VERSION=` (empty) or `ONBOARDING_REMINDER_AFTER=0s`.** Expected: `config.Load` fails with a message naming the variable. Test in Task 1.
4. **`migrate:fresh` on a database that already has DBOS state.** Expected: no old workflows survive, and DBOS is migrated again. Test in Task 1.
5. **Ctrl-C or "no" at the confirm step of `goknox new`.** Expected: exit 1, `goknox: aborted`, and nothing written to the target dir. Test in Task 5.

---

### Task 1: DBOS schema, config and test isolation

**Files:**
- Modify: `templates/templ/go.mod`, `go.sum` (add dbos v1.10.0)
- Modify: `templates/templ/database/migrate.go` (Migrate, Fresh)
- Test: `templates/templ/database/migrate_test.go`
- Modify: `templates/templ/config/config.go`
- Test: `templates/templ/config/config_test.go`
- Modify: `templates/templ/tests/tests.go` (truncateAll), `templates/templ/tests/client.go` (`Config()`)
- Test: `templates/templ/tests/tests_test.go`
- Modify: `templates/templ/.env.example`, `templates/templ/AGENTS.md` (Testing section: the truncation rule now covers `dbos`)

**Interfaces:**
- Produces:
  - `config.Config.WorkflowVersion string` (`env:"WORKFLOW_VERSION" envDefault:"1"`)
  - `config.Config.OnboardingReminderAfter time.Duration` (`env:"ONBOARDING_REMINDER_AFTER" envDefault:"72h"`)
  - `tests.Config()` sets `DatabaseURL: DatabaseURL()`, `WorkflowVersion: "1"` and `OnboardingReminderAfter: 72 * time.Hour`.
  - After `database.Migrate`, schema `dbos` exists, holding DBOS's tables.

- [ ] **Step 1: Write the failing tests**
  - `database`:
    - `TestMigrateCreatesDBOSSchema`: after `tests.DB(t)`, `SELECT count(*) FROM pg_tables WHERE schemaname='dbos' AND tablename='workflow_status'` = 1.
    - `TestFreshDropsDBOSState`:
      1. Insert a row with `INSERT INTO dbos.workflow_status (workflow_uuid, status, name) VALUES ('fresh-probe','SUCCESS','probe')`. Adjust the columns to the table's NOT NULL set.
      2. Run `database.Fresh`. The probe row is gone and `dbos.workflow_status` exists.
      3. Fresh drops `public` too but migrates again, so the test database is left empty and usable; the `tests.DB` cleanup then truncates as usual.
  - `config`: extend the table test `TestLoadRejects…`:
    - `WORKFLOW_VERSION=""` is an error containing `WORKFLOW_VERSION`.
    - `ONBOARDING_REMINDER_AFTER` `0s` and `-1m` are errors containing `ONBOARDING_REMINDER_AFTER`.
    - Defaults: `"1"` and `72h`.
  - `tests`: `TestTruncateClearsDBOS`. Insert the probe row into `dbos.workflow_status`, run the truncation helper, and assert 0 rows. `dbos.dbos_migrations` still has its row.
- [ ] **Step 2: Run and see them fail.** Command: `cd templates/templ && go test -p 1 ./database ./config ./tests`. Expected: FAIL (no `dbos` schema; unknown fields).
- [ ] **Step 3: Implement**
  - **`Migrate`:** after rivermigrate, still under the lock, call:
    ```go
    dbos.Migrate(ctx, pool.Config().ConnString(), dbos.WithMigrateSchema("dbos"), dbos.WithMigrateLogger(slog.New(slog.DiscardHandler)))
    ```
    Wrap the error as `run dbos migrations: %w`. Update the doc comment.
  - **`Fresh`:** use `DROP SCHEMA public CASCADE; DROP SCHEMA IF EXISTS dbos CASCADE; CREATE SCHEMA public`.
  - **Config:** add the two fields. `Load` rejects an empty version and a non-positive delay, with messages in the style of the BROADCAST_* checks.
  - **`truncateAll`:** also truncate every `pg_tables` row with `schemaname='dbos' AND tablename <> 'dbos_migrations'`, in the same `TRUNCATE … RESTART IDENTITY CASCADE` statement.
  - **`.env.example`:** add both vars, each with a one-line comment:
    - the version: "bump when you change the steps of a workflow that has runs in flight";
    - the delay: "how long onboarding waits before the verification reminder".
- [ ] **Step 4: Run and see them pass.** Command: `go test -p 1 ./database ./config ./tests`. Expected: PASS. Then run `go test -p 1 ./...` in `templates/templ`. Expected: PASS.
- [ ] **Step 5: Pack and commit.** Run `make pack`, then commit with the message `feat(templ): dbos schema, workflow config, test truncation`.

### Task 2: `workflows` package and the onboarding workflow

**Files:**
- Create: `templates/templ/workflows/names.go`, `workflows/register.go`, `workflows/onboarding.go`, `workflows/dbos.go`
- Test: `templates/templ/workflows/onboarding_test.go` (package `workflows_test`)
- Modify: `templates/templ/services/services.go` (field only)
- Modify: `templates/templ/jobs/mail.go` (reminder flag)
- Test: `templates/templ/jobs/mail_test.go`
- Modify: `templates/templ/tests/client.go`, `tests/jobs.go` (workflow helpers)

**Interfaces:**
- Consumes: Task 1's config fields and `tests.Config().DatabaseURL`.
- Produces:
  - `services.Services.Workflows dbos.Client`. It is nil when no client was set (route:list).
  - Constants in `workflows/names.go`:
    - `const AppName = "app"`
    - `const Schema = "dbos"`
    - `const ExecutorID = "worker"`
    - `const Queue = "workflows"`
    - `const Onboarding = "onboarding"`
  - `func OnboardingID(userID int64) string`, which returns `"onboarding-<id>"`.
  - `type OnboardingInput struct{ UserID int64 \`json:"user_id"\` }`
  - `type OnboardingResult struct{ Reminded bool \`json:"reminded"\` }`
  - `func Register(ctx dbos.Context, s *services.Services) error`. It does two things:
    - registers the queue `Queue` via `dbos.RegisterQueue(ctx, Queue, dbos.WithWorkerConcurrency(10))`;
    - registers every workflow via `dbos.RegisterWorkflow(ctx, …, dbos.WithWorkflowName(Onboarding))`.
  - `func NewWorker(ctx context.Context, s *services.Services) (dbos.Context, error)`:
    - It calls `dbos.NewContext` with this config:
      - `DatabaseURL: s.Config.DatabaseURL`
      - `AppName: AppName`
      - `DatabaseSchema: Schema`
      - `ExecutorID: ExecutorID`
      - `ApplicationVersion: s.Config.WorkflowVersion`
      - `SkipMigrations: true`
      - `Logger: s.Log`
    - Then it calls `Register`. The context comes back **not launched**.
  - `func NewClient(ctx context.Context, cfg config.Config, log *slog.Logger) (dbos.Client, error)`: `dbos.NewClient` with the same URL, AppName, Schema and Logger. On error, return `workflows client: %w (has migrate run?)`.
  - `func StartOnboarding(c dbos.Client, version string, userID int64) error`. It calls:
    ```go
    dbos.Enqueue[OnboardingResult](c, Queue, Onboarding, OnboardingInput{userID}, dbos.WithEnqueueWorkflowID(OnboardingID(userID)), dbos.WithEnqueueApplicationVersion(version))
    ```
    The default reuse policy returns the existing workflow, so a repeat is a no-op.
  - `jobs.SendVerificationEmailArgs` gains `Reminder bool \`json:"reminder,omitempty"\``. When it is set, the subject is `Reminder: verify your email address`. The body is unchanged.
  - Test helpers:
    - `func (c *Client) StartWorkflows()`: `NewWorker` plus `dbos.Launch` with `c.svc`. It sets `c.svc.Workflows` to the worker context, and registers a `t.Cleanup` that calls `dbos.Shutdown(ctx, 5*time.Second)`.
    - `func WaitWorkflow[R any](t *testing.T, id string) (dbos.WorkflowStatus, R)`: `dbos.RetrieveWorkflow[R](client, id)` on the process-wide client, then polls `GetStatus` every 20 ms until the status is SUCCESS, ERROR or CANCELLED, then returns the status and `GetResult` (zero R on ERROR/CANCELLED). It fails the test after 15 s, naming the last status.
    - `tests.New` sets `s.Workflows` to a process-wide client from `NewClient(ctx, Config(), discard logger)`, created once like the pool (`sync.Once`) and never shut down.

**Workflow body** (spec 2c.1). `Onboarding(s *services.Services) dbos.Workflow[OnboardingInput, OnboardingResult]` runs:
1. A step named `send_verification`, which runs `s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID}, nil)`.
2. `dbos.Sleep(ctx, s.Config.OnboardingReminderAfter)`.
3. A step named `remind_if_unverified`. It loads the user:
   - `models.ErrNotFound` → `Reminded: false`, no error;
   - verified → `false`;
   - otherwise it inserts `SendVerificationEmailArgs{UserID, Reminder: true}` and returns `true`.

Steps run with `dbos.RunAsStep(ctx, fn, dbos.WithStepName(...))`. Step 1 is at-least-once: a crash between the insert and the step's record can repeat the mail. Say so in a comment.

- [ ] **Step 1: Write the failing tests** in `workflows/onboarding_test.go`. Each test builds a client with `tests.New(t, tests.WithServices(func(s){ s.Config.OnboardingReminderAfter = 200 * time.Millisecond }))` and then calls `c.StartWorkflows()`.
  - `TestOnboardingRemindsUnverifiedUser`:
    1. Create an unverified factory user and call `StartOnboarding`.
    2. `tests.WaitWorkflow[workflows.OnboardingResult]` returns SUCCESS and `{Reminded:true}`.
    3. `c.DrainJobs()`.
    4. `c.Mail().Sent()` has 2 messages to the user. The subjects are `Verify your email address` and `Reminder: verify your email address`.
  - `TestOnboardingSkipsVerifiedUser`: same flow with a verified user. The result is `{Reminded:false}`. After the drain, 0 mails are sent (the verification worker skips verified users).
  - `TestOnboardingDeletedUser`:
    1. Use an unverified user with the reminder delay set to 1s.
    2. After `StartOnboarding`, wait until a `send_verification_email` row exists in `river_job`, then `DELETE FROM users WHERE id=$1`.
    3. The workflow ends SUCCESS with `{Reminded:false}`.
  - `TestStartOnboardingIsIdempotent`:
    1. Call `StartOnboarding` twice for one user.
    2. `SELECT count(*) FROM dbos.workflow_status WHERE workflow_uuid = $1` = 1.
    3. After SUCCESS and a drain, exactly 1 verification mail and 1 reminder are sent.
  - `TestOnboardingSurvivesWorkerRestart` (the spec's recovery test):
    1. Delay 2s. Worker A = `workflows.NewWorker` + `dbos.Launch`. Call `StartOnboarding`.
    2. Wait until the `send_verification_email` job row exists, so step 1 is recorded and the workflow is sleeping.
    3. `dbos.Shutdown(A, 5*time.Second)`. The status is still PENDING.
    4. Worker B is a **new** `workflows.NewWorker` on the same services (same `WORKFLOW_VERSION`). `dbos.Launch(B)`, with Shutdown in a cleanup.
    5. `WaitWorkflow` returns SUCCESS with `{Reminded:true}`.
    6. `river_job` has exactly one non-reminder `send_verification_email` row, so step 1 did not run again.
  - `jobs/mail_test.go`: `TestVerificationReminderSubject`. `Reminder: true` sends the subject `Reminder: verify your email address` with the same link format.
- [ ] **Step 2: Run and see them fail.** Command: `cd templates/templ && go test -p 1 ./workflows ./jobs`. Expected: FAIL to compile (package `workflows` missing).
- [ ] **Step 3: Implement** the files and signatures above. `register.go` has a header comment saying it is the one list of workflows, and that names come from `names.go`.
- [ ] **Step 4: Run and see them pass.** Command: `go test -p 1 ./workflows ./jobs`. Expected: PASS. Then `go test -p 1 ./...`. Expected: PASS.
- [ ] **Step 5: Pack and commit.** Run `make pack`, then commit with the message `feat(templ): dbos workflows with onboarding example`.

### Task 3: Wire DBOS into `queue:work` and `serve`; onboarding takes over the verification mail

**Files:**
- Modify: `templates/templ/commands/work.go`
- Test: `templates/templ/commands/work_test.go`
- Modify: `templates/templ/commands/serve.go`, plus wherever `serve` builds its services
- Modify: `templates/templ/events/register.go`
- Test: `templates/templ/tests/feature/register_test.go`
- Modify: `templates/templ/AGENTS.md`, `templates/templ/compose.yaml` (comment on `worker`), `overlays/deploy/hetzner/deploy/README.md`

**Interfaces:**
- Consumes: Task 2's `workflows.NewWorker`, `NewClient`, `StartOnboarding`, `tests.WaitWorkflow[R]`, `(*tests.Client).StartWorkflows`, and `services.Services.Workflows`.
- Produces:
  - The queued listener `start_onboarding` replaces `send_verification_email`. It calls `workflows.StartOnboarding(s.Workflows, s.Config.WorkflowVersion, e.UserID)`.
  - The resend-verification handler still inserts `SendVerificationEmailArgs` directly. Leave it unchanged.

**`queue:work` order:**
1. Boot.
2. Build `w, err := workflows.NewWorker(ctx, s)` and set `s.Workflows = w`.
3. `dbos.Launch(w)`.
4. Build and start River.
5. Wait on `<-ctx.Done()`.
6. River Stop, with the existing fallback.
7. `dbos.Shutdown(w, 10*time.Second)`. Log a warning on error.

Launch must come before River starts, because listener jobs enqueue through `s.Workflows`. A Launch error is returned, wrapped as `start workflows: %w`.

**`serve`:**
- After connecting, set `s.Workflows`, err := `workflows.NewClient(ctx, cfg, log)`. Return the error.
- Defer `dbos.Shutdown(client, 5*time.Second)`.
- `route:list` (no DB) leaves it nil.

- [ ] **Step 1: Write and update the failing tests**
  - `commands/work_test.go`: rework `TestWorkRunsQueuedListenerWithProductionWiring`:
    1. Use the config with `OnboardingReminderAfter: 200*time.Millisecond`, and `DatabaseURL` = `tests.DatabaseURL()`.
    2. Insert a `listener:start_onboarding` job for an unverified factory user.
    3. `tests.WaitWorkflow[workflows.OnboardingResult](t, workflows.OnboardingID(u.ID))` returns SUCCESS.
    4. Both `send_verification_email` jobs (plain and reminder) reach `completed` within 15 s.
    5. Also fix the deferred minor: the poll loop must check whether `Run` already returned, and fail with its error.
  - `commands/work_test.go`: `TestWorkStopsWorkflows`. Cancel the ctx while a workflow sleeps (delay 1h). `Run` returns nil within 20 s, and the workflow status is PENDING (not CANCELLED).
  - `tests/feature/register_test.go`: the register test that asserted the mail after `DrainJobs` now does this:
    1. `c.StartWorkflows()` before registering.
    2. After registering: `c.DrainJobs()`.
    3. Do not wait for the workflow (the 72h sleep is still running). Poll until a `send_verification_email` job exists, then `c.DrainJobs()` again.
    4. Assert the verification mail exactly as before.

    Also add `TestRegisterStartsOnboarding`. Without a worker, after the register POST and `c.DrainJobs()`, `dbos.workflow_status` has a row with `workflow_uuid = onboarding-<id>` and `name = 'onboarding'`.
- [ ] **Step 2: Run and see them fail.** Command: `cd templates/templ && go test -p 1 ./commands ./tests/feature -run 'Work|Register'`. Expected: FAIL (no `listener:start_onboarding` worker; no workflow row).
- [ ] **Step 3: Implement** the wiring above, and switch the listener.
- [ ] **Step 4: Docs**
  - **AGENTS.md:**
    - Layout gains `workflows/`, described as: DBOS workflows; `register.go` is the one list; names in `names.go`.
    - "How to add things" gains **Workflow**: write a `dbos.Workflow[P, R]`, add the name to `names.go`, register it in `register.go`, and start it with `dbos.Enqueue` through `s.Workflows` by name.
    - **River vs DBOS:** River is for single jobs, the schedule, and sending. DBOS is for multi-step flows with waits that must survive crashes.
    - **Versioning rule:** changing the steps of a workflow with runs in flight means bumping `WORKFLOW_VERSION`. Old-version runs are then left behind (listed via DBOS, not resumed).
    - Only one `queue:work` runs DBOS (executor ID `worker`). `DBOS__APPVERSION` and `DBOS__VMID` override the version and executor ID; do not set them.
    - Step 1 of onboarding is at-least-once.
  - **compose.yaml:** a comment on `worker`: keep one replica, because DBOS recovery assumes a single executor `worker` (multi-worker arrives in phase 4).
  - **Hetzner README:** the same one-worker note, plus the `WORKFLOW_VERSION` rule.
- [ ] **Step 5: Run the full pipeline.** Command: `make pack && make pack-check test ref-test e2e`, from the repo root. Expected: ends with `e2e: PASS`.
- [ ] **Step 6: Commit** with the message `feat(templ): run dbos in queue:work; onboarding sends verification mail`.

### Task 4: Per-field option checks and the trailing-`\` app name fix

**Files:**
- Modify: `internal/generate/options.go`, `internal/generate/rewrite.go` (`checkAppName`)
- Test: `internal/generate/options_test.go`

**Interfaces:**
- Produces (used by Task 5's inline validators):
  - `func CheckModule(m string) error`
  - `func CheckAppName(name string) error` (renamed from `checkAppName`)
  - `func CheckUI(v string) error`
  - `func CheckProxy(v string) error`
  - `func CheckDeploy(v string) error`
- Each returns exactly the error text `Validate` returns today for that field, e.g. `ui "inertia" arrives in phase 3` or `invalid module path "My App": …`. `Validate` fills defaults and then calls them in today's order.

- [ ] **Step 1: Write the failing tests**
  - `TestValidate` gains `{name: "name ending in backslash, no quote", in: Options{Dir: "x", AppName: `Foo\`}, wantErr: "invalid app name", contain: true}`.
  - `TestFieldChecks` is a table test:
    - each check accepts the supported value (`templ`, `caddy`, `hetzner`, `example.com/shop`, `My Shop`);
    - each returns the same message as the matching `TestValidate` case for `inertia`, `nginx`, `k8s`, `vue`, `My App` and `Foo\`.
- [ ] **Step 2: Run and see them fail.** Command: `go test ./internal/generate -run 'Validate|FieldChecks'`. Expected: FAIL (`Foo\` accepted; the Check* functions are undefined).
- [ ] **Step 3: Implement.** In `CheckAppName`, reject any name ending in `\` with `ends with \, which .env cannot hold`, and keep the `'` + `"` rule. Extract the switches from `Validate` into the Check* functions.
- [ ] **Step 4: Run and see them pass.** Command: `go test ./...` at the repo root. Expected: PASS.
- [ ] **Step 5: Commit** with the message `fix(generate): reject trailing backslash in app name; export field checks`.

### Task 5: Interactive `goknox new`

**Files:**
- Modify: `go.mod`, `go.sum` (add `charm.land/huh/v2 v2.0.3` and `golang.org/x/term v0.49.0`; check that the licenses are MIT/BSD)
- Modify: `cmd/goknox/main.go`
- Create: `cmd/goknox/prompt.go` (the huh prompter)
- Test: `cmd/goknox/main_test.go`
- Modify: root `README.md` (the `goknox new` section)

**Interfaces:**
- Consumes: Task 4's `generate.Check*`.
- Produces, in `cmd/goknox`:
  - `var errAborted = errors.New("aborted")`
  - `type prompter interface { Prompt(opts *generate.Options, missing []string) error }`
    - `missing` lists, in this order, which of `"dir"`, `"module"`, `"name"`, `"ui"`, `"proxy"` and `"deploy"` were not given on the command line.
    - It edits `opts` in place, then shows the summary confirm.
    - It returns `errAborted` on "no" or on `huh.ErrUserAborted`.
  - `func run(args []string, p prompter, tty bool) int`. `main` calls it with:
    ```go
    run(os.Args[1:], huhPrompter{accessible: os.Getenv("ACCESSIBLE") != ""}, term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())))
    ```
  - `type huhPrompter struct{ accessible bool }`

**Behaviour** (spec 2c.2):
- **Flags:** add `--yes` and `-y` (bool, same variable). The usage line gains ` [-y]`.
- **"Given":** a flag counts as given when it appears in `fs.Visit`; the dir counts when it is a positional argument.
- **When to prompt:** when `tty && !yes && len(missing) > 0`, call `p.Prompt` before `Validate`. If nothing is missing, there are no prompts and no confirm.
- **Pre-fill:** module and name are pre-filled from the dir, the same way `Validate` derives them. The huh impl asks for the dir first in its own form, when it is missing.
- **Select lists:**
  - UI: `templ` and `inertia (phase 3)`.
  - Proxy: `caddy` and `nginx (phase 4)`.
  - Deploy: `hetzner`, `k8s (phase 4)`, `aws (phase 4)` and `cloudflare (phase 4)`.
  - huh has no disabled options, so each select's `.Validate` runs the matching Check* function and shows its error inline.
- **Text inputs:** validated inline with `CheckModule` and `CheckAppName`.
- **Confirm:** `huh.NewConfirm()` with a title like `Create <dir>?` and a description listing module, name, ui, proxy and deploy.
- **Accessible mode:** `ACCESSIBLE` set → `form.WithAccessible(true)`.
- **Errors:**
  - `errAborted` → stderr `goknox: aborted`, exit 1, nothing generated.
  - Any other prompt error → `goknox: %v`, exit 1.
- **After prompting:** the code continues exactly as today (Validate, then Run).

- [ ] **Step 1: Write the failing tests** in `cmd/goknox/main_test.go`. Use `fakePrompter{set func(*generate.Options); err error; called bool; missing []string}`, and a dir under `t.TempDir()`.
  - `TestRunNoTTYUnchanged`:
    - `run([]string{"new"}, fake, false)` returns 1, stderr contains `target directory required`, and the fake is not called.
    - `run([]string{"new", dir}, fake, false)` returns 0 and `dir/go.mod` exists.
  - `TestRunYesSkipsPrompts`: `run([]string{"new", dir, "-y"}, fake, true)` returns 0, and the fake is not called.
  - `TestRunPromptsOnlyMissing`:
    1. `run([]string{"new", dir, "--ui", "templ"}, fake, true)`.
    2. `fake.missing` = `[]string{"module", "name", "proxy", "deploy"}`.
    3. The fake sets `Module: "example.com/shop"`. The exit code is 0, and `dir/go.mod` starts with `module example.com/shop`.
  - `TestRunNothingMissingNoPrompt`: when all six are given with `tty=true`, the fake is not called.
  - `TestRunPromptAborted`: the fake returns `errAborted`. The exit code is 1, stderr is `goknox: aborted\n`, and `dir` does not exist (or is empty).
  - `TestRunPromptedValueValidated`: the fake sets `UI: "inertia"`. The exit code is 1, and stderr contains `ui "inertia" arrives in phase 3`.

  To capture stderr, make `run` write to a package-level `var stderr io.Writer = os.Stderr` that tests swap.
- [ ] **Step 2: Run and see them fail.** Command: `go test ./cmd/goknox`. Expected: FAIL to compile (the `run` signature and `errAborted`).
- [ ] **Step 3: Implement** `main.go` changes and `prompt.go`.
- [ ] **Step 4: Run and see them pass.** Command: `go test ./...` at the repo root. Expected: PASS. Then run a manual smoke test with piped stdin: `go run ./cmd/goknox new /tmp/x </dev/null`. It must not prompt, and it generates.
- [ ] **Step 5: Update the README.** In the root README's `goknox new` section, add one paragraph:
  - On a terminal, `goknox new` asks for any option not given.
  - `-y`/`--yes` or a non-terminal skips the prompts.
  - `ACCESSIBLE=1` selects plain-text prompts.
- [ ] **Step 6: Run the full pipeline and commit.** Run `make pack-check test ref-test e2e`. Expected: `e2e: PASS`. Then commit with the message `feat(cli): prompt for missing options on a terminal`.
