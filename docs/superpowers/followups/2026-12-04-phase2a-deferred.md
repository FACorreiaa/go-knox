# Phase 2a — deferred follow-ups

Minor findings from the per-task and whole-branch reviews of phase 2a, left for later. Items the final fix wave closed are not listed: prune RunOnStart, hashed throttle key, per-IP cap, email validation, DrainJobs config, the token:prune writer, the db:seed guard, and the doc fixes. Source: SDD ledger, 2026-12-04.

## Rulings made during execution

- Ruling 1: T6 updates any T5 tests that reach /dashboard as an unverified user (mark the user verified, or assert the /verify-email redirect) — plan's T6 adds RequireVerified, spec requires dashboard auth+verified — cost if wrong: a few test edits.
- Ruling 2: mailpit stays a default compose service (dev loop just works); the Hetzner README tells prod to set MAIL_* + COMPOSE_MAIL_HOST and add a compose.override.yaml giving mailpit profiles ["disabled"] so it does not start — cost if wrong: prod runs an idle loopback-only mailpit (harmless).
- Task 1: implementer DONE_WITH_CONCERNS (9a9c7e2). Ruling: Commit error after the handler has written is logged, no cookie, handler status kept — the status line is already decided when the Before hook fires, and scs's own LoadAndSave cannot do better there either; an unsaved login just looks like "not logged in" — cost if wrong: a silent session write failure on a written response.
- Task 3: implementer DONE_WITH_CONCERNS (c23cf0a). Ruling: accept go.mod 'go 1.26.10' — required by go-mail v0.8.2's own go.mod; golang:1.26-alpine is 1.26.11, CI's toolchain auto-download covers it — cost if wrong: CI/Docker build fails on an older 1.26 toolchain (caught by e2e in Task 9).
- Task 5: plan-mandated finding (ruling 7): login throttle keyed IP+email has no overall per-IP cap (password spraying). Ruling: keep the spec's IP+email key now; flag to final review as a candidate for an added looser per-IP cap (e.g. 30/min) — spec doesn't forbid an extra cap — cost if wrong: unbounded spray across emails from one IP until fixed.
- Task 9: Ruling: plan-mandated `docker compose run --rm app key:generate` replaced in docs by `docker compose run --rm --no-deps -e APP_ENV=local app key:generate` (doc fix, no code change) — the plan's form cannot work because config.Load runs before dispatch — cost if wrong: none beyond a longer command line.
- Final: Ruling: session lifetime = sliding for non-remembered logged-in sessions (reviewer option a: LoadUser extends deadline to now+Lifetime when < half remains) — spec 2a.1 calls SESSION_LIFETIME an "idle timeout", spec is binding — cost if wrong: one session write per ~hour per active user.
- Final: Ruling: fold the per-IP login/forgot cap (30/min stacked) and the db:seed production guard into the fix wave rather than follow-ups — both are 2-10 line changes closing real gaps — cost if wrong: small scope creep.

## Deferred minors

- Task 1: minor (deferred): commit-error test can't distinguish retry vs once; no Destroyed/HEAD/RememberMe tests through new middleware (Task 4 logout test covers Destroyed)
- Task 1: minor (deferred): on commit-failure 500 the body is still the handler's (status/cookie/Location fixed)
- Task 2: minor (deferred): mac→hex→mustDecode roundtrip; method GET hardcoded (Verify can't see method); untested non-numeric expires / %2F path / repeated keys; Config.Key printable via %+v; queue:work doesn't warn on DevKey; README/AGENTS lack APP_KEY (Task 9 docs)
- Task 3: minor (deferred): NewSMTP default branch silently NoTLS for unknown encryption; no CRLF/encryption/auth/FromName tests; LogMailer logs full Text (links/tokens) — document dev-only in Task 9; mailpit host ports fixed (collide across apps); FakeMailer can't fail; DrainJobs treats future-scheduled retryable as drained
- Task 4: minor (deferred): no RenewToken test in T4 (T5 TestLoginRenewsSessionToken covers); RememberMe(false) reset untested; MarkEmailVerified COALESCE + mismatch key-removal untested; IntendedKey exported for test only; flex-column <main> convention undocumented in app.templ; RequireAuth plain 303 to htmx (HX-Redirect better)
- Task 4: forward note for Task 7: UpdatePassword bumps session_version only in DB — never auth.Login with a stale *User (reset redirects to /login, so OK as planned)
- Task 5: minor (deferred): throttle key includes unbounded raw email (hash/truncate); email check only contains "@"; no name max length; login_test leftover `_ = u`; TestLogout doesn't assert token change
- Task 6: minor (deferred): createAndQueue rollback path untested; worker link not asserted in jobs tests (HTML link only substring); proxy/scanner-appended query params break signed links (signed pkg design); hash segment compared with != (non-secret); verbose resend test; no resend dedupe (as spec'd)
- Task 7: minor (deferred): prune hard-codes 60 minutes vs auth.ResetTokenLifetime; Go duration string cast to ::interval; worker retry after successful send → 2 mails, first link dead (low MaxAttempts?); bcrypt inside tx holding row lock; weak "wrong email" test; unregistered emails persist in river_job args (plan-mandated); no throttle on POST /reset-password
- Task 8: minor (deferred): daily prune_tokens lacks RunOnStart (may never run if restarted <24h); ~~no request body limit on /api~~ (resolved 2026-12-14: 1 MiB, 413); no test revoke-only-current / second DELETE; TouchToken failure → 500; TokenPrune prints via fmt.Println (no Out); /api/version status not asserted
- Task 9: minor (deferred): AGENTS mail how-to lacks render pointer; profiles ["disabled"] rationale unexplained
- Task 9: minor (deferred): Hetzner README doesn't say later prod commands (down/logs/run) need the same -f flags
- Final re-review: internal/web/errors.go logs URL.Path on panic, so a panic in the /reset-password/:token handler would log the token, because the RequestLogger redaction doesn't cover the Recover path. **Resolved 2026-12-14:** the panic log uses `web.LogPath`, the same redaction as the request log (`TestPanicLogRedactsResetToken`).
- Final re-review: TestForgotPasswordRateLimitedPerIP sends its requests one after another and could flake on a very slow machine, because the 30/min bucket refills one slot every 2 s. **Resolved 2026-12-14:** the throttles read `Services.Now`, which `tests.New` stops; a test moves it with `c.Advance`.
- Dependency vetting: go-mail v0.8.2 is unvetted because the Sonatype checker was offline (expired token).
