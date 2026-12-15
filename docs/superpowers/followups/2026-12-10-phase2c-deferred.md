# Phase 2c — rulings and deferred follow-ups

Recorded at the end of phase 2c (DBOS workflows, interactive `goknox new`, APP_NAME trailing-`\` fix). Plan:
`docs/superpowers/plans/2026-12-09-goknox-phase2c.md`.

## Rulings made during execution (supersede the plan where they differ)

1. `workflows.Register` returns `error`: `dbos.RegisterQueue` returns one, and the spec's signature predates that.
2. `workflows.NewWorker` (and `serve`'s DBOS client) wrap their ctx in `context.WithoutCancel`, and DBOS is stopped only through `dbos.Shutdown`. In DBOS v1.10.0, cancelling the parent ctx durably marks in-flight workflows CANCELLED (`workflow.go:1817`), whereas Shutdown leaves them PENDING for recovery.
3. The workflow function is `OnboardingWorkflow(s)`. The plan named it `Onboarding`, which collides with the name constant.
4. `start_onboarding` replaces the `send_verification_email` listener outright, with no drain shim. Generated apps start with empty queues, and upgrading existing apps is a non-goal.
5. `queue:work` builds River and calls `SetQueue` before `dbos.Launch`, and starts River after it. Recovered workflows insert jobs as soon as Launch runs.
6. The final review found the plan's `WithWorkerConcurrency(10)` starves 72h sleepers: the 11th signup gets no mail. The queue now has no concurrency limit.
7. The final review found that onboarding steps had no retries. Each step now retries 5 times with backoff (1s base, ×2, 16s cap). The workflow's River inserts are unique by args, so a retried step does not send a second mail; plain resend inserts are not deduplicated.
8. Cheap deferred minors were folded into the final fix wave:
   - `stop_grace_period: 30s` on `worker`;
   - test client cleanup order;
   - `WaitWorkflow` logs the workflow's error;
   - prompt test assertion;
   - the `runForm` rename;
   - doc comments.
9. `goknox new` prompts only when stdin, stdout and stderr are all terminals. huh renders to stderr.

## Deferred (minor; triaged OK to defer by the final review)

- T1: a padded `WORKFLOW_VERSION` such as "1 " is accepted untrimmed; the whitespace-only case is untested. **Resolved 2026-12-15:** `config.Load` refuses leading or trailing spaces (`TestLoadRejectsPaddedWorkflowVersion`).
- T1/T2: 2db5520 and 79cfe93 are not bisectable (each is fixed by the next commit), and the fix-wave commits 7e8fab1..0ec50f8 fail `pack-check` until 3946464 repacks. A squash merge resolves all of these.
- T2: DBOS logs an ERROR "Error dequeuing workflows ... context canceled" at shutdown in about 1 of 15 test runs. It is an upstream race and harmless.
- T2: idempotency after SUCCESS is untested. `ReturnExisting` does not depend on status.
- T2: `jobs/mail_test.go` duplicates the link-check block.
- T2: `Register` cannot report a `RegisterWorkflow` panic. That is a programming error and fails loudly at startup.
- T3: in feature tests, `tests.DB(t)` must be called before `StartWorkflows`. This is enforced by convention only (documented in AGENTS.md).
- T3: `TestWorkStopsWorkflows` cannot prove that `dbos.Shutdown` ran.
- T3: the `start_onboarding` listener ignores the River job ctx.
- T3: the feature tests duplicate a poll loop; a `tests.Eventually` helper would remove it.
- T4: the `TestValidate` `Foo\` case checks only the prefix, and `TestFieldChecks` has no exact `Bob's \` case. The rewrite.go comment could say why a trailing `\` fails, and `CheckAppName` lives in rewrite.go rather than options.go.
- T5: on a TTY, flag-given module/name values are trimmed and backfilled; off a TTY they are not.
- T5: `orBase` validates input before trimming it.
- T5: the confirm defaults to Yes, so Ctrl-D means yes in accessible mode.
- T5: Ctrl-C in accessible mode exits without printing `goknox: aborted`.
- T5: the dir prompt accepts an existing non-empty dir, which then fails after the confirm. **Resolved 2026-12-15:** the prompt checks `generate.CheckTarget` (`TestHuhPrompterRejectsNonEmptyDir`).
- T5: the Bubble Tea path has no automated test.
- Fix wave: `AGENTS.md` says "retries a failed insert", but step 3 also retries `FindUser`.
- Fix wave: the retry test's `river_job` trigger survives a hard kill or a `go test` timeout. It is harmless and is dropped on the next run.
- The dependencies `dbos-transact-golang v1.10.0`, `charm.land/huh/v2 v2.0.3` and `golang.org/x/term v0.49.0`, plus about 25 transitive modules, have not been vetted: Sonatype is offline. Licences: dbos MIT, huh MIT, x/term BSD-3.
