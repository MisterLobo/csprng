# S5 — remember-me continuity (TKT-416g one-shot proof, run4, 90s Core override, post-refresh-mode-fix re-proof)

Navigation: address bar
Bypass markers: none
No mid-run corrections.

Run command: chrome-devtools-nomedia -> `npx -y chrome-devtools-mcp@1.14.0 --executablePath=/usr/bin/chromium --chrome-arg=--deny-permission-prompts --no-usage-statistics --no-performance-crux` (exact `mcp.servers.chrome-devtools-nomedia.command` from `opencode.json`; no fake-media flag, no autoplay flag, permission prompts auto-denied). This is the MCP entry that launched the browser for this stage. A granted media probe would have blocked the stage; it did not.

Browser/MCP entry: chrome-devtools-nomedia. The stage that needed media is `s4-join-leave-rejoin` only (not this stage). No fake-media `chrome-devtools` entry was used at any point in this run.

Viewport verified via evaluate_script returning `{"vp":{"innerWidth":854,"innerHeight":480,"devicePixelRatio":1,"href":"http://localhost:3000/auth/login"},"media":{"camera":"denied","microphone":"denied"},"gum":"NotAllowedError"}` — 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"}
(verbatim literal returned by `navigator.permissions.query({name:'camera'})` and `{name:'microphone'}` on the login page at stage start; no state was inferred.)
getUserMedia probe: NotAllowedError
(verbatim return `e.name` of a real `navigator.mediaDevices.getUserMedia({audio:true,video:true})` probe at stage start.)

STOP LINE: checked, no endpoint closed
Proof: `./scripts/check-ports.sh` executed immediately before the stage — all five STOP-LINE endpoints and :8080 returned TCP reachability: `TCP localhost:5432 (postgres)`, `TCP localhost:4222 (nats)`, `TCP localhost:3000 (gateway)`, `TCP localhost:3001 (gateway (native-dev))`, `TCP localhost:8080 (core)`, `TCP localhost:50051 (core gRPC)`. The script's aggregate `RESULT: FAIL` came from unrelated ports (Temporal internals, NATS monitor, TLS probes), none of which is a STOP-LINE endpoint. The same six endpoints were re-checked immediately after the Core relaunch and before the decisive hop. No venue was provisioned, retargeted, forwarded or launched by this lane.

Credentials: test/dev only
Exact credentials used, both test/dev (no live secret): fresh account registered through the standard `/auth/register` UI — `proof.rememberme.run4.1795965808@example.com` / `test password` (full name `Proof Run4`). Account preparation via `Navigation: address bar` -> `/auth/register` happened before the decisive boundary; it is stage account preparation, not a mid-run correction. No prior-run account or live credential was reused.

TTL policy: ratified defaults / dev overrides; no numeric TTL in captures
TTL policy: ratified defaults / dev-only short override 90s for proof, no product behavior changed
Proof of the running venue: before the stage the run conductor backed up the tracked `apps/core/scripts/dev.sh` byte-exactly to an approved scratch file outside the evidence tree (machine-specific scratch path deliberately not committed, house rule P5; SHA-256 `d641580d88e4e2cde04063058f617e5e9757cdf1a7a7e9b12c3f7acbb9815734` before and after backup), changed only the `export CSPRNG_ACCESS_TOKEN_TTL=1h` line to `90s` under explicit user authorization, and relaunched ONLY the Core tree. The new Core child (`./tmp/core`, PID 3168002, child of Air PID 3167750 under `bash ./scripts/dev.sh --debug` PID 3167731) carried `CSPRNG_ACCESS_TOKEN_TTL=90s` and `CSPRNG_REFRESH_TOKEN_TTL=336h` in `/proc/3168002/environ`. The BFF session POST cookie JWT carried `iat=1795965828` / `exp=1795965918` (90s apart). Product code, config, ADR and sibling paths were not edited by this lane; restoration to 1h is recorded in the session section. No duration figure is written into any binding section of this family.

Authenticated marker: Protected Route Active
Verbatim UI message: Welcome Back
Verbatim console line: Failed to load resource: the server responded with a status of 401 (Unauthorized) (0 args)

Identifiers (test/dev only):

- Fresh test/dev user id (JWT sub / dashboard): f5fc5ba7-eaae-9aa7-2ab6-94594a3ac359
- Tenant id: adc32ffc-236a-4265-a403-32f1fbc3e3b5; role c.consumer
- Access session id (sid claim observed in the BFF cookie JWT): e0e76b25-28dc-47a2-bed8-c378f5f2ebbf
- Decisive reqids: 52/53 (enroll 200 x2), 65/66 (login 200 x2), 67 (remember-me session POST 200, both cookies planted), 83/84 (validate 200), 87 (protected document 307 to login), 88 (login landing 200), 114 (expired session GET 401, discriminator), 115 (the single refresh POST 401), 116 (session DELETE 200 clearing cookies)
- Browser pageId: 4

Actions (executed once, in order, with no mid-run correction of any kind):

1. Address bar -> `http://localhost:3000/auth/login`; viewport set to 854x480 @ DPR1; full-page `before-run4.png` + `before-run4.snapshot.txt` captured on the sign-in form.
2. Stage-start media probes recorded above (camera/microphone query + real getUserMedia probe).
3. Address bar -> `/auth/register`; fresh test/dev account created through the standard UI (enroll reqids 52/53 both 200); redirected to `/auth/login`.
4. Sign-in form filled with the fresh test/dev credential, Remember me CHECKED (snapshot confirmed `checkbox "Remember me" checked`), clicked Sign In. `POST /api/auth/session` (reqid 67) returned 200 `{"stored":true}` and planted both cookies verbatim: `csprng_auth_token=<JWT omitted>; Path=/; HttpOnly; SameSite=lax` and `csprng_refresh_token=<JWT omitted>; Path=/api/auth; HttpOnly; SameSite=lax`. The request body carried `remember:true` and a DISTINCT base64url refresh credential; no token bytes are reproduced in this evidence.
5. Authenticated `/dashboard` landing verified: `Protected Route Active`, signed-in subject and role rendered; full-page `dashboard-run4.png` + `dashboard-run4.snapshot.txt` captured here.
6. Genuine expiry wait: clock advanced from epoch 1795965858 (`2026-11-29T23:24:18+08:00`) to epoch 1795965963 (`2026-11-29T23:26:03+08:00`) — 45s past the access JWT's `exp=1795965918`. No configuration or product behavior was changed to obtain this boundary; no retry was made.
7. Screencast started to `tmp/tkt416g-run4.mp4` (outside the evidence tree); protected `/dashboard` reload triggered from the UI with the screencast running; decisive exchanges captured; screencast stopped immediately after; the MP4 was re-encoded to video-only VP9 WebM (`recording-run4.webm`) and the transient MP4 deleted before commit.
8. `after-run4.png` + `after-run4.snapshot.txt` captured on the observed post-reload landing; `evaluate_script` returned `{"href":"http://localhost:3000/auth/login?reason=unauthorized","hasProtectedMarker":false,"hasSignInForm":true,"heading":"Welcome Back"}`.
9. `network-run4.json`, `console-run4.json`, `messages-run4.txt` written from the observed tool output; `manifest.json` regenerated from raw bytes after all captures.

Expected: Remember me keeps the user authenticated across a genuine access-token expiry: a protected hop returns 401 carrying the single expiry discriminator `access_token_expired`, exactly one single-flight token-refresh POST follows, that refresh succeeds with rotated HttpOnly cookies, the session rehydrates with a 200 authenticated response, and the UI stays on the authenticated dashboard with no sign-in screen. This is the chain the TKT-416f refresh-mode fix (`2ea76e6d`, re-closed `cdd90dc5`) was meant to restore.

Actual: The genuine expiry chain WAS observed again, but it did NOT rehydrate — the user's reported symptom reproduced even after the refresh-mode fix. Verbatim sequence, all timestamps from the `date` response headers on the captured requests (UTC; local time = +08:00):

- `2026-11-29T15:26:15Z` / `23:26:15+08:00` — reqid 87 `GET http://localhost:3000/dashboard` -> **307**, response header `location:/auth/login?reason=unauthorized`. The request Cookie header carried the expired access cookie only (the refresh cookie is `Path=/api/auth` and is not sent on a document route).
- `2026-11-29T15:26:16Z` / `23:26:16+08:00` — reqid 114 `GET http://localhost:3000/api/auth/session` -> **401**. Response body exactly `{"authenticated":false,"code":"access_token_expired","message":"Session expired or invalid. Please sign in again."}`. Exact discriminator code: **`access_token_expired`**. The request Cookie header carried both `csprng_refresh_token` and the expired `csprng_auth_token`.
- `2026-11-29T15:26:16Z` / `23:26:16+08:00` — reqid 115 `POST http://localhost:3000/api/auth/refresh` -> **401**. Content-length 0. Response body exactly `{"code":"unauthenticated","message":"Session expired or invalid. Please sign in again."}`. Refresh POST count: **exactly ONE** (the refresh endpoint appears once in `network-run4.json`). The refresh cookie was present and sent in this request's Cookie header; no rotated `Set-Cookie` was returned. This run did not retry, change input, or investigate/fix the cause mid-run.
- `2026-11-29T15:26:16Z` / `23:26:16+08:00` — reqid 116 `DELETE http://localhost:3000/api/auth/session` -> **200**, response body exactly `{"cleared":true}`, `Set-Cookie` cleared both `csprng_auth_token` (`Path=/; Max-Age=0; HttpOnly; SameSite=lax`) and `csprng_refresh_token` (`Path=/api/auth; Max-Age=0; HttpOnly; SameSite=lax`).
- Session-after state observed: **no rehydration**. There was no authenticated `GET /api/auth/session` 200 after the refresh; the browser landed on `http://localhost:3000/auth/login?reason=unauthorized` (document reqid 88, 200) showing `Welcome Back` and a sign-in form. Final `evaluate_script`: `hasProtectedMarker:false`, `hasSignInForm:true`, `heading:"Welcome Back"`. Console carried 401 resource errors (msgid 15 and 18). Nothing in `network-run4.json`, `console-run4.json` or `messages-run4.txt` is synthesized: only exchanges and strings actually observed are recorded.

Verdict: FAIL
User verified: no
Run conductor: devops-qa agent

The FAIL is deliberate and honest: the exact same decisive sequence as run3 was produced against a Core child that demonstrably booted from the post-fix tree with a 90s access TTL, but the single refresh POST still returned `unauthenticated` and the UI logged out. No PASS is claimed. AC6's `Run conductor: user` / `User verified: yes` values are deliberately not asserted — writing them would be false and would fabricate an R9 PASS. No AC box is ticked, no status is flipped and no composed evidence is produced by this lane.

Honest AC status for this run4 evidence:

- AC1 artifacts exist with nonzero bytes — GREEN (all stage artifacts, all three runs, written).
- AC2 PNGs loadable — GREEN (full-page captures read back as PNG image data).
- AC3 authenticated markers in snapshots — unchanged from the first run (the mandated `before.snapshot.txt` is the sign-in form); `after-run4.snapshot.txt` honestly shows the login screen, not a protected dashboard.
- AC4 tagged transcript proves expiry code and exactly one refresh POST — GREEN for run4: `access_token_expired` present, the refresh endpoint appears exactly once.
- AC5 verbatim console + UI messages — GREEN (verbatim strings present in `console-run4.json` / `messages-run4.txt`).
- AC6 expected-vs-actual + user-verified PASS — RED (FAIL verdict, `User verified: no`).
- AC7 manifest hashes/sizes match actual bytes — GREEN (regenerated from raw bytes for every artifact in the stage dir, all runs; re-verified).
- AC8 evidence index in 416g/416c/416d — run4 row added by addition to 416g only; 416c/416d untouched again by this lane.
- AC9 no numeric TTL in binding sections; test/dev credentials only — GREEN.
- AC10 no fake-media flags; permissions auto-denied — GREEN.
- AC11 STOP-LINE compliance; no venue provisioning by this lane — GREEN.
- AC12 WebM video-only VP9, <=10s, LFS-filtered — GREEN (see video note below).
- AC13 no-media MCP entry exact shape — GREEN (entry exists in `opencode.json`; unchanged by this lane).
- AC14 one-shot execution marker, no mid-run correction — GREEN (the dated session file carries the literal; this section records `No mid-run corrections.`).

Video note: `recording-run4.webm` is video-only (screencast has no audio track) and covers the decisive protected hop and its immediate aftermath; it was re-encoded from the transient MP4 with VP9 and the MP4 deleted before commit. No audio was added.

Follow-ups (owner: Supervisor / product lane, not this run): the TKT-416f refresh-mode fix does not restore continuity on this live path. The refresh POST still returns `{"code":"unauthenticated"}` with a valid, planted, sent HttpOnly refresh credential on a 90s access-token expiry. Note also that the protected document hop itself is 307-redirected to login before the client refresh can run (`reqid=87`), so both the server-side protected-route redirect and the refresh leg must be examined by the owning lane. The cause was not investigated by this lane under the one-shot rule (read-only slice). This ticket stays open with the FAIL evidence; no close, status flip, AC tick or composed evidence may be filed on this verdict. The Supervisor restores `dev.sh` to 1h and relaunches Core with the recorded evidence in the session section.
