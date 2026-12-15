# Phase 3b — deferred follow-ups

Recorded at the end of phase 3b: `--ssr` (Inertia server-side rendering) and `--pwa` (manifest, service worker, offline page), with e2e covering both. The final review's fix wave fixed the blocking items; these were left on purpose.

## Deferred

**Known flake**
- ~~`DrainJobs` flake~~ (seen in e2e under load: `TestDrainJobs*`, `ResetPassword*`, `Register*`). Addressed 2026-12-14:
  - River stamps `scheduled_at` with the inserting process's clock, while River and `DrainJobs` compare it with the database's `now()`. A database clock behind the host left a fresh job `available` but not yet due, and `DrainJobs` reported the queue drained. River also puts a job that errored back to `available` with a future `scheduled_at` when its retry is under 5s away, the same row.
  - `DrainJobs` now counts every `available` and `running` job whatever its `scheduled_at` (test `TestDrainJobsWaitsForAJobNotYetDueByTheDatabaseClock`), and logs every job that recorded an error, since River logs job errors at Info, below the test logger.
  - Not captured live: an e2e run with a clock sampler passed, with the database within -2..+9 ms of the host. If it recurs, the failing test's output now names the job and its error.
  - Still open: a job that errored and waits longer than 5s for its retry (`retryable`) still counts as drained; the log line says so.

**e2e and tooling**
- e2e login and register: assert 303 plus the `Location` header, not only the later component checks.
- `internal/pack`: take the exec bit from the git index (`git ls-files -s`), not the worktree, so non-POSIX filesystems pack correctly.
- Sonatype dependency vetting is still pending (token expired) for the npm and Go deps of phases 3a and 3b.

**SSR**
- SSR client: an optional `RoundTripper` that rejects a 200 without `body`, as a blank-page guard.
- `docs/ssr.md`: a page without `<Head title>` has no `<title>` when server-rendered.
- ~~Phase 4 constraint: Cloudflare Containers has no Node SSR sidecar.~~ Resolved by phase 4: deployment is left open, and `docs/deploy.md` says SSR needs a second container (leave `INERTIA_SSR_URL` unset on hosts without one).

**PWA**
- `sw.js`: scope `caches.match` to the current `CACHE`, so a stale cache of an older version is never read. **Resolved 2026-12-15:** lookups go through `caches.open(CACHE)` (`TestServiceWorkerReadsOnlyItsCache`).
- PWA tests:
  - pin the exact precache set;
  - check the ignored `json.Unmarshal` error (`pwa_test.go:83`);
  - assert the theme-color value;
  - add a generator no-pwa check that `pwa.ts` lacks `/sw.js`.

**Task polish**
- Task 1: materialize wrapper naming, the success-message format, and the weak `TestRunSSRPWAGivenNotPrompted`.
- Task 2: the `TestLoadCallsUIValidate` blind spot, and `title.ts` parameter shadowing.
