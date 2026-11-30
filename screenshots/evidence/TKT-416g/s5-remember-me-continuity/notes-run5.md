# S5 — remember-me continuity (TKT-416g one-shot proof, run5, 90s Core override, post-validator-fix re-proof — VENUE-BLOCKED)

Navigation: address bar
Bypass markers: none
No mid-run corrections.

Run command: chrome-devtools-nomedia -> `npx -y chrome-devtools-mcp@1.14.0 --executablePath=/usr/bin/chromium --chrome-arg=--deny-permission-prompts --no-usage-statistics --no-performance-crux` (exact effective `mcp.servers.chrome-devtools-nomedia.command` from `opencode.json`; no fake-media flag, no autoplay flag, permission prompts auto-denied). This is the MCP entry that launched the browser for this stage. No fake-media `chrome-devtools` entry was used at any point in this run.

Browser/MCP entry: chrome-devtools-nomedia. The stage that needed media is `s4-join-leave-rejoin` only (not this stage). A granted media probe would have blocked the stage; it did not.

Viewport verified via evaluate_script returning `{"vp":{"innerWidth":854,"innerHeight":480,"devicePixelRatio":1,"href":"http://localhost:3000/auth/login"},"media":{"camera":"denied","microphone":"denied"},"gum":"NotAllowedError"}` — 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"}
(verbatim literal returned by `navigator.permissions.query({name:'camera'})` and `{name:'microphone'}` on the login page at stage start; no state was inferred.)
getUserMedia probe: NotAllowedError
(verbatim return `e.name` of a real `navigator.mediaDevices.getUserMedia({audio:true,video:true})` probe at stage start.)

STOP LINE: checked, no endpoint closed
Proof: `./scripts/check-ports.sh` executed immediately before the stage — all five STOP-LINE endpoints plus :8080 returned TCP reachability: `TCP localhost:5432 (postgres)`, `TCP localhost:4222 (nats)`, `TCP localhost:3000 (gateway/web)`, `TCP localhost:3001 (gateway (native-dev))`, `TCP localhost:8080 (core)`, `TCP localhost:50051 (core gRPC)`. The script's aggregate `RESULT: FAIL` came from unrelated ports (Signal, Temporal internals, NATS monitor, TLS probes, AI/ops gRPC), none of which is a STOP-LINE endpoint. The same six endpoints were re-checked immediately after the Core relaunch. No venue was provisioned, retargeted, forwarded or launched by this lane.

BLOCKER (not a STOP-LINE endpoint, but required by this stage): the Signal OpaqueAuth backend is DOWN. `check-ports.sh` reports `TCP localhost:58088 (signal (host)) — connection refused` and `TCP localhost:61666 (signal gRPC (host)) — connection refused`; `ss -tlnp` shows only core (166609, :50051/:8080) and gateway (160311, :55005) listening. `apps/signal/tmp/signal-debug.log` last heartbeat `2026-11-29T16:37:52Z` with none since. Gateway env has no `SIGNAL_GRPC_URL` override, so it defaults to `localhost:61666` (`apps/gateway/dist/auth/backends.js`). `apps/gateway/dist/auth/auth.service.js` routes BOTH `login.start` (`this.signal.startLogin`) and `login.finish` (`this.signal.finishLogin`) through Signal, so no authentication path exists while Signal is down. No service was started, no port-forward created, no retry with different input — per R7, hard rule 5 and one-shot discipline.

Credentials: test/dev only
Exact credential attempted (test/dev only, no live secret): fresh account `proof.rememberme.run5.1796006470@example.com` / `test password` (full name `Proof Run5`) through the standard `/auth/register` UI. Account preparation via `Navigation: address bar` -> `/auth/register` happened before the decisive boundary; it is stage account preparation, not a mid-run correction. No prior-run account or live credential was reused. No credential of any kind was planted, because registration returned 503.

TTL policy: ratified defaults / dev-only short override 90s for proof, no product behavior changed
TTL policy: ratified defaults / dev overrides; no numeric TTL in captures
Proof of the running venue: before the stage the run conductor backed up the tracked `apps/core/scripts/dev.sh` byte-exactly to `/tmp/opencode/dev-sh-final-backup.sh` (machine-specific scratch path, deliberately not committed; SHA-256 `d641580d88e4e2cde04063058f617e5e9757cdf1a7a7e9b12c3f7acbb9815734` for the working-tree file and the backup), changed only its single `export CSPRNG_ACCESS_TOKEN_TTL=1h` line to `90s` under explicit user authorization (post-edit SHA-256 `8802a96c0514e2fd09391caac15b9784dc473638649acc4447bb02874b695ae8`), and killed ONLY the old Core tree (`./tmp/core` 80482 -> air 80197 -> dev.sh 80179). The relaunch (`cd apps/core && nohup bash ./scripts/dev.sh --debug > /tmp/opencode/core-final90.log 2>&1 &`, shell PID 166174) produced tree 166174 -> {166200 air -> 166609 `./tmp/core`; 166201 dev.sh}; `/proc/166609/environ` carried `CSPRNG_ACCESS_TOKEN_TTL=90s` and `CSPRNG_REFRESH_TOKEN_TTL=336h`. Web (160312) and gateway (160311) were never touched. Product code, config, ADR and sibling paths were not edited by this lane. No duration figure is written into any binding section of this family. Restoration to 1h is recorded in the session section.

Fixes in the running binary (stated explicitly): the Core child 166609 was rebuilt from HEAD `9a52678384e95346845a6b4caca7d661610b9c88`, which contains BOTH TKT-416f fixes — `2ea76e6d` (refresh-mode routing: `auth_grpc.go` detects the refresh discriminator before Signal-assertion validation and routes through `authz.ExchangeAssertionRefresh`) and `7b796453` (production refresh-audience validator pin: `server.go:947` now composes `Validate: authz.RefreshExchangeValidate(authSvc.Validate)`, with `TestProductionRefreshConfigPinsRefreshAudience`). HEAD `9a526783` re-closes TKT-416f on that grade-A validator fix. Prior run4 FAILED because production `RefreshExchangeConfig.Validate` was the base validator — that is fixed in this binary. This run could not reach the decisive boundary to test it because Signal is down.

Authenticated marker: Protected Route Active
(The marker literal that would identify an authenticated dashboard. It is ABSENT from `after-run5.snapshot.txt` because the stage was blocked before any sign-in; no dashboard was ever reached. Recorded here as the intended marker, not as an observation.)

Verbatim UI message: Registration failed. Please try again or contact support if the problem persists.
Verbatim console line: Failed to load resource: the server responded with a status of 503 (Service Unavailable) (0 args)

Actions (executed once, in order, with no mid-run correction of any kind):

1. Address bar -> `http://localhost:3000/auth/login`; viewport set to 854x480 @ DPR1; full-page `before-run5.png` + `before-run5.snapshot.txt` captured on the sign-in form.
2. Stage-start media probes recorded above (camera/microphone query + real getUserMedia probe).
3. Address bar -> `/auth/register`; fresh test/dev account form filled through the standard UI and `Create Account` clicked.
4. `POST /api/v1/auth/enroll` (reqid 52) returned 503 `{"code":"upstream_unavailable","message":"Auth backend unreachable","request_id":"10efbafa-f70d-4a85-b4d1-f3e66411269f"}`. No cookies planted, no authenticated session, no redirect to dashboard.
5. Read-only diagnosis (no service action, no retry): gateway log `enroll.start ... outcome=backend_error code=UNAVAILABLE latency_ms=4`; Signal ports :58088/:61666 refused; Signal last heartbeat 2026-11-29T16:37:52Z; gateway enroll and login both require Signal.
6. STOP. `after-run5.png` + `after-run5.snapshot.txt` captured on the blocked `/auth/register` state; `evaluate_script` returned `{"href":"http://localhost:3000/auth/register","heading":"Create Account","hasSignInForm":true,"alertText":"Registration failed. Please try again or contact support if the problem persists."}`.
7. `network-run5.json`, `console-run5.json`, `messages-run5.txt` written from observed tool output; a short screencast of the blocked state was capped to 9s (`recording-run5.webm`, video-only VP9, transient MP4 deleted); root `manifest.json` regenerated from raw bytes after all captures.

Expected: Remember me keeps the user authenticated across a genuine access-token expiry: a protected hop returns 401 carrying the single expiry discriminator `access_token_expired`, exactly one single-flight token-refresh POST follows, that refresh succeeds with rotated HttpOnly cookies, the session rehydrates with a 200 authenticated response, and the UI stays on the authenticated dashboard with no sign-in screen — the chain the TKT-416f fixes (`2ea76e6d`, `7b796453`) were meant to restore.

Actual: The run was BLOCKED before the decisive boundary — no authenticated session could be created because the Signal OpaqueAuth backend is down. Exact observed sequence, all timestamps verbatim (UTC response-header date; local time = +08:00):

- `2026-11-30T10:41:10+08:00` epoch 1796006470 — baseline clock; `./scripts/check-ports.sh` all six STOP-LINE endpoints reachable (aggregate FAIL from unrelated ports only).
- `2026-11-30T10:41:xx+08:00` — login page loaded through the address bar; media probes `{"camera":"denied","microphone":"denied"}`, `getUserMedia: NotAllowedError`, viewport 854x480 @ DPR1; `before-run5.png` / `before-run5.snapshot.txt` captured.
- `2026-11-30T10:4x+08:00` — reqid 49 `GET http://localhost:3000/api/auth/session` -> 401 (anonymous stage-start state).
- `Mon, 30 Nov 2026 02:43:14 GMT` (= `2026-11-30T10:43:14+08:00`) — reqid 52 `POST http://localhost:3001/api/v1/auth/enroll` -> **503** with body exactly `{"code":"upstream_unavailable","message":"Auth backend unreachable","request_id":"10efbafa-f70d-4a85-b4d1-f3e66411269f"}`. No cookies planted. Gateway log: `enroll.start ... outcome=backend_error code=UNAVAILABLE latency_ms=4`.
- `2026-11-30T10:44:32+08:00` epoch 1796006672 — diagnosis confirmed Signal down (`:58088`/`:61666` refused, last heartbeat `2026-11-29T16:37:52Z`), and both enroll and login require Signal. No service started; no retry; no mid-run correction. STOP.
- Session-after state: DOM `{"href":"http://localhost:3000/auth/register","heading":"Create Account","hasSignInForm":true,"alertText":"Registration failed. Please try again or contact support if the problem persists."}`; no `Protected Route Active`; no access-token expiry; **no `GET /api/auth/session` 401 `access_token_expired`**, **no `POST /api/auth/refresh`**, **no rehydration 200**. The decisive expiry/refresh sequence was never reached, so nothing in `network-run5.json` claims it.

Verdict: FAIL
User verified: no
Run conductor: devops-qa agent

This FAIL is a VENUE-BLOCKED run, not a product verdict: the remember-me behavior after the validator fix is UNDETERMINED by this run (the symptom was not reproduced, and PASS is not claimed). No `Verdict: PASS`, no `User verified: yes` and no `Run conductor: user` is asserted — writing any of them would fabricate an R9 PASS. No AC box is ticked, no status flip, no `## Audit` grade and no composed evidence are produced by this lane.

Honest AC status for this run5 evidence:

- AC1 artifacts exist with nonzero bytes — GREEN (all nine `*-run5` stage artifacts written).
- AC2 PNGs loadable — GREEN (`before-run5.png`, `after-run5.png` read back as PNG image data).
- AC3 authenticated markers in snapshots — RED (no dashboard was reached; `after-run5.snapshot.txt` honestly shows the blocked registration page, not a protected dashboard).
- AC4 tagged transcript proves expiry code and exactly one refresh POST — RED (no `access_token_expired` and no refresh POST exist — the decisive boundary was never reached; correctly not fabricated).
- AC5 verbatim console + UI messages — GREEN (verbatim strings present in `console-run5.json` / `messages-run5.txt`).
- AC6 expected-vs-actual + user-verified PASS — RED (FAIL verdict, `User verified: no`).
- AC7 manifest hashes/sizes match actual bytes — GREEN (regenerated from raw bytes for every artifact in the stage dir, all runs; re-verified).
- AC8 evidence index in 416g/416c/416d — run5 row added by addition to 416g only; 416c/416d untouched again by this lane.
- AC9 no numeric TTL in binding sections; test/dev credentials only — GREEN.
- AC10 no fake-media flags; permissions auto-denied — GREEN.
- AC11 STOP-LINE compliance; no venue provisioning by this lane — GREEN (all named endpoints open; Signal down disclosed; no service started).
- AC12 WebM video-only VP9, <=10s, LFS-filtered — GREEN (`recording-run5.webm`: vp9, video only, 9.000s, LFS filter).
- AC13 no-media MCP entry exact shape — GREEN (entry exists in `opencode.json`; unchanged by this lane).
- AC14 one-shot execution marker, no mid-run correction — GREEN (the dated session file carries the literal; this section records `No mid-run corrections.`).

Video note: `recording-run5.webm` is video-only (screencast has no audio track) and documents the venue-blocked state, NOT the decisive refresh window (which never occurred). The transient MCP MP4 was 15.36s due to tool-call overhead; it was capped to 9s with `ffmpeg -t 9` (VP9 re-encode, `-an`) and the MP4 deleted before commit. No audio was added and no decisive event was invented.

Follow-ups (owner: Supervisor / owning lane, not this run): Signal OpaqueAuth must be running for any auth flow — relaunch it (with the user's explicit authorization; this lane is forbidden to start services) and re-run the one-shot proof at the repaired HEAD before any TKT-416g PASS or parent TKT-416 re-close. The TKT-416f fixes are present and built in Core 166609, but this run could not exercise them. Record the Signal outage as the exact blocker: `:58088`/`:61666` connection refused, last heartbeat 2026-11-29T16:37:52Z, gateway `enroll.start` `code=UNAVAILABLE`. This ticket stays open with the FAIL evidence; no close, status flip, AC tick or composed evidence may be filed on this verdict.
