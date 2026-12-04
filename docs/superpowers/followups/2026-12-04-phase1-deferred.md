# Phase 1 — deferred follow-ups

Minor findings from per-task and whole-branch reviews, left for later phases. Source: SDD ledger, 2026-12-04.

- Task 2: complete (commits f49b914..4fcc72b, review clean; minor parked: TestPackExcludes lacks public/hot, .git, tmp, storage/framework/air* cases — fold into Task 11)
- Task 3: complete (commits 4fcc72b..3696f5e, review clean; minors parked for final review: traversal only tested at safeRel level, cleanup-on-error untested, Dir "." puts temp inside target, Chmod error ignored)
- Task 5: complete (commits 74076d0..7bc8b98, review clean; minor parked: per-request warning flood on invalid manifest/unknown entry)
- Task 6: minor (deferred): Migrate lock waiters could exhaust pool MaxConns in-process (deadlock risk; add comment or 1-conn lock pool)
- Task 6: minor (deferred): Fresh DROP SCHEMA outside the advisory lock
- Task 6: minor (deferred): tests cleanup truncates fixed table list; new tables leak state
- Task 6: minor (deferred): migrate_test release() returns conn to pool if unlock fails
- Task 7: minor (deferred): /api routes pass through sessions+CSRF (non-browser API POSTs would 403) — revisit with auth in phase 2
- Task 7: minor (deferred): duplicate Vary: Cookie header; cfg.ViteDevURL unused
- Task 7: minor (deferred): WrapMiddleware never restores c.Response → error handler after scs commit re-commits session (dup Set-Cookie; panic path commits half-written session)
- Task 7: minor (deferred): stateless skipper matches path not method
- Task 7: minor (deferred): no end-to-end test that rendered hx-headers carries the CSRF token
- Task 7: minor (deferred): scs load/commit failure returns plain-text 500 (bypasses JSON ErrorHandler for /api)
- Task 7: minor (deferred): render error on HTML error path dropped unlogged; serve.go uses != instead of errors.Is; no-assets test doesn't assert stylesheet absence
- Task 8: minor (deferred): TestAllRegistersWorkers doesn't detect missing worker; schedule test only len; no Work.Run test
- Task 8: minor (deferred): slowWorker close(started) unguarded; TestAllRegistersWorkers hand-maintained kind list
- Task 9: minor (deferred): htmx direct-eval build warning; keep-gitkeep plugin fires in dev (apply:'build' requested in fix)
- Task 9: minor (deferred): both air instances run templ generate concurrently (transient compile-error race)
- Task 10: minor (deferred): .dockerignore breadth; no BuildKit cache mounts; fixed subnet collision; caddy depends_on no health; 443/udp
- Task 10: minor (deferred): README "drop db" override untested; untrusted test didn't spoof XFF; CF list static snapshot
- Task 11: minor (deferred): e2e grep exit 2 treated as no-match; check manifest ignores order/dups/uid/mtime; no mode-only/type change test; CI no npm cache/timeouts; teardown output silenced
- Final: parked — #10 trailing-backslash APP_NAME — Ruling: real but edge input, no downstream dependency; no second fix wave per process; surfaced to user as a one-line follow-up (reject trailing "\" in checkAppName) — cost if wrong: a user naming an app "Foo\" gets an app that won't boot.
- Final: minor (deferred): in-place fill uses sibling temp → EXDEV on mount-point/cross-fs symlink targets (fails clean); -git stray check ignores dir-level excludes (fails closed); npmName allows "~"
