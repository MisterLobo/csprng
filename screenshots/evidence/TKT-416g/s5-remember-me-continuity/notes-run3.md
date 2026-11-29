# S5 — remember-me continuity (TKT-416g one-shot proof, run3, 90s Core override)

Navigation: address bar
Bypass markers: none
No mid-run corrections.

Run command: chrome-devtools-nomedia -> `npx -y chrome-devtools-mcp@1.14.0 --executablePath=/usr/bin/chromium --chrome-arg=--deny-permission-prompts --no-usage-statistics --no-performance-crux` (exact `mcp.servers.chrome-devtools-nomedia.command` from `opencode.json`; no fake-media flag, no autoplay flag, permission prompts auto-denied). This is the MCP entry that launched the browser for this stage. A granted media probe would have blocked the stage; it did not.

Browser/MCP entry: chrome-devtools-nomedia. The stage that needed media is `s4-join-leave-rejoin` only (not this stage). No fake-media `chrome-devtools` entry was used at any point in this run.

Viewport verified via evaluate_script returning `{"vp":{"innerWidth":854,"innerHeight":480,"devicePixelRatio":1,"href":"http://localhost:3000/auth/login"},"media":{"camera":"denied","microphone":"denied"},"gum":"NotAllowedError"}` — 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"}
(verbatim literal returned by `navigator.permissions.query({name:'camera'})` and `{name:'microphone'}` on the login page at stage start; no state was inferred.)
getUserMedia probe: NotAllowedError
(verbatim return `e.name` of a real `navigator.mediaDevices.getUserMedia({audio:true,video:true})` probe at stage start; no GRANTED-UNEXPECTED result.)

STOP LINE: checked, no endpoint closed
Proof: `./scripts/check-ports.sh` executed immediately before the stage; the five STOP-LINE endpoints and :8080 all returned TCP reachability — `TCP localhost:5432 (postgres)`, `TCP localhost:4222 (nats)`, `TCP localhost:3000 (gateway)`, `TCP localhost:3001 (gateway (native-dev))`, `TCP localhost:8080 (core)`, `TCP localhost:50051 (core gRPC)`. The script's aggregate `RESULT: FAIL` came from unrelated ports (Temporal internals, NATS monitor, TLS certificate probes), none of which are STOP-LINE endpoints. No venue was provisioned, retargeted, forwarded or launched by this lane; no port-forward was created.

Credentials: test/dev only
Exact credentials used, both test/dev (no live secret): fresh account registered through the standard `/auth/register` UI — `proof.rememberme.run3.1795957733@example.com` / `test password` (full name `Proof Run3`). The account was prepared via `Navigation: address bar` -> `/auth/register` before the decisive boundary; this is stage account preparation, not a mid-run correction to force a PASS. No prior-run account or live credential was reused.

TTL policy: ratified defaults / dev overrides; no numeric TTL in captures
TTL policy: ratified defaults / dev-only short override 90s for proof, no product behavior changed
Proof of the running venue: `/proc/2888424/environ` (Core child, cmdline `./tmp/core`, child of `air -c .air.debug.toml` pid 2888214 under `bash ./scripts/dev.sh --debug`) carried `CSPRNG_ACCESS_TOKEN_TTL=90s` and `CSPRNG_REFRESH_TOKEN_TTL=336h`. The BFF session POST cookie JWT carried `iat=1795957753` and `exp=1795957843` (90s apart). No product code, config, ADR or service byte was changed by this lane; the Supervisor owns restoring `dev.sh` to 1h and relaunching. No duration figure is written into any binding section of this family.

Authenticated marker: Protected Route Active
Verbatim UI message: Welcome Back
Verbatim console line: [HMR] connected (1 args)

Identifiers (test/dev only):

- Fresh test/dev user id (JWT sub / dashboard): d3fde752-3a80-4c63-46ce-5d517d7289eb
- Tenant id: adc32ffc-236a-4265-a403-32f1fbc3e3b5; role c.consumer
- Access session id (sid claim observed in the BFF cookie JWT): 8ef7d0be-ece5-4db2-b92f-805470f79137
- Decisive reqids: 49 (pre-register session GET 401), 52/53 (enroll 200 x2), 65/66 (login 200 x2), 67 (remember-me session POST 200, both cookies planted), 83/84 (validate 200), 88 (post-reload document GET), 114 (expired session GET 401, discriminator), 115 (the single refresh POST 401), 116 (session DELETE 200 clearing cookies)
- Browser pageId: 3

Actions (executed once, in order, with no mid-run correction of any kind):

1. Address bar -> `http://localhost:3000/auth/login`; viewport set to 854x480 @ DPR1; full-page `before-run3.png` + `before-run3.snapshot.txt` captured on the sign-in form.
2. Stage-start media probes recorded above (camera/microphone query + real getUserMedia probe).
3. Address bar -> `/auth/register`; fresh test/dev account created through the standard UI (enroll reqids 52/53 both 200); redirected to `/auth/login`.
4. Sign-in form filled with the fresh test/dev credential, Remember me CHECKED, clicked Sign In. `POST /api/auth/session` (reqid 67) returned 200 `{"stored":true}` and planted both cookies verbatim: `csprng_auth_token=<JWT omitted>; Path=/; HttpOnly; SameSite=lax` and `csprng_refresh_token=<JWT omitted>; Path=/api/auth; HttpOnly; SameSite=lax`. Refresh cookie present and HttpOnly because remember=true; no token bytes are reproduced in this evidence.
5. Authenticated `/dashboard` landing verified: `Protected Route Active`, signed-in subject and role rendered; full-page `dashboard-run3.png` + `dashboard-run3.snapshot.txt` captured here. `evaluate_script` returned `hasLoginForm:false`.
6. Genuine expiry wait: clock advanced from epoch 1795957779 (`2026-11-29T21:09:39+08:00`) to epoch 1795957855 (`2026-11-29T21:10:55+08:00`) — i.e. past the access JWT's `exp=1795957843`. No configuration or product behavior was changed to obtain this boundary; no retry was made.
7. Screencast started to `tmp/tkt416g-run3.mp4` (outside the evidence tree); protected `/dashboard` reload triggered from the UI; decisive exchanges captured; screencast stopped immediately after; the MP4 was re-encoded to video-only VP9 WebM (`recording-run3.webm`, 0.587s) and the transient MP4 deleted before commit.
8. `after-run3.png` + `after-run3.snapshot.txt` captured on the observed post-reload landing; `evaluate_script` returned `{"href":"http://localhost:3000/auth/login?reason=unauthorized","hasProtectedMarker":false,"hasSignInForm":true,...}`.
9. `network-run3.json`, `console-run3.json`, `messages-run3.txt` written from the observed tool output; `manifest.json` regenerated from raw bytes after all captures.

Expected: Remember me keeps the user authenticated across a genuine access-token expiry: a protected hop returns 401 carrying the single expiry discriminator `access_token_expired`, exactly one single-flight token-refresh POST follows, the session rehydrates with a 200 authenticated response, and the UI stays on the authenticated dashboard with no sign-in screen.

Actual: The genuine expiry chain WAS observed, but it did NOT rehydrate — the user's reported symptom reproduced. Verbatim sequence, all timestamps from the `date` response headers on the captured requests (UTC; local time = +08:00):

- `2026-11-29T13:11:02Z` / `21:11:02+08:00` — reqid 114 `GET http://localhost:3000/api/auth/session` -> **401**. Response body exactly `{"authenticated":false,"code":"access_token_expired","message":"Session expired or invalid. Please sign in again."}`. Exact discriminator code: **`access_token_expired`**. The request Cookie header carried both `csprng_refresh_token` and the expired `csprng_auth_token`.
- `2026-11-29T13:11:03Z` / `21:11:03+08:00` — reqid 115 `POST http://localhost:3000/api/auth/refresh` (BFF same-origin) -> **401**. Response body exactly `{"code":"unauthenticated","message":"Session expired or invalid. Please sign in again."}`. Refresh POST count: **exactly ONE** (`/api/auth/refresh` appears once in `network-run3.json`). The refresh cookie was present and sent in this request's Cookie header; the refresh still returned `unauthenticated`. This run did not retry, change input, or investigate/fix the cause.
- `2026-11-29T13:11:03Z` / `21:11:03+08:00` — reqid 116 `DELETE http://localhost:3000/api/auth/session` -> **200**, response body exactly `{"cleared":true}`, `Set-Cookie` cleared both `csprng_auth_token` (`Path=/; Max-Age=0; HttpOnly; SameSite=lax`) and `csprng_refresh_token` (`Path=/api/auth; Max-Age=0; HttpOnly; SameSite=lax`).
- Session-after state observed: **no rehydration**. There was no authenticated `GET /api/auth/session` 200 after the refresh; instead the browser landed on `http://localhost:3000/auth/login?reason=unauthorized` (document reqid 88, 200) showing `Welcome Back` and a sign-in form. Final `evaluate_script`: `hasProtectedMarker:false`, `hasSignInForm:true`. Console carried two 401 resource errors (msgid 11 and 14). Nothing in `network-run3.json`, `console-run3.json` or `messages-run3.txt` is synthesized: only exchanges and strings actually observed are recorded.

Verdict: FAIL
User verified: no
Run conductor: devops-qa agent

The FAIL is deliberate and honest: the single expiry-discriminator 401 and exactly one refresh POST were genuinely produced (which the first run could not do), but the refresh returned 401 and the UI logged out, reproducing the symptom this ticket exists to detect. No PASS is claimed. AC6's `Run conductor: user` / `User verified: yes` values are deliberately not asserted — writing them would be false and would fabricate an R9 PASS. No AC box is ticked, no status is flipped and no composed evidence is produced by this lane.

Honest AC status for this run3 evidence:

- AC1 artifacts exist with nonzero bytes — GREEN (all stage artifacts, both runs, written).
- AC2 PNGs loadable — GREEN (full-page captures read back as PNG image data).
- AC3 authenticated markers in snapshots — unchanged from the first run (original before snapshot is the mandated sign-in form); run3's `after-run3.snapshot.txt` honestly shows the login screen, not a protected dashboard.
- AC4 tagged transcript proves expiry code and exactly one refresh POST — GREEN for run3: `access_token_expired` present, `/api/auth/refresh` appears exactly once.
- AC5 verbatim console + UI messages — GREEN (verbatim strings present in `console-run3.json` / `messages-run3.txt`).
- AC6 expected-vs-actual + user-verified PASS — RED (FAIL verdict, `User verified: no`).
- AC7 manifest hashes/sizes match actual bytes — GREEN (regenerated from raw bytes for every artifact in the stage dir, both runs; re-verified).
- AC8 evidence index in 416g/416c/416d — run3 row added by addition to 416g only; 416c/416d untouched again by this lane.
- AC9 no numeric TTL in binding sections; test/dev credentials only — GREEN.
- AC10 no fake-media flags; permissions auto-denied — GREEN.
- AC11 STOP-LINE compliance; no venue provisioning by this lane — GREEN.
- AC12 WebM video-only VP9, <=10s, LFS-filtered — GREEN (`recording-run3.webm`: vp9, video only, 0.587s, no MP4 left in the tree).
- AC13 no-media MCP entry exact shape — GREEN (entry exists in `opencode.json`; unchanged by this lane).
- AC14 one-shot execution marker, no mid-run correction — GREEN (the dated session file carries the literal; this section records `No mid-run corrections.`).

Video note: `recording-run3.webm` is video-only (screencast has no audio track) and covers the decisive expiry-triggered reload and its immediate aftermath; it was re-encoded from the transient MP4 with VP9 and the MP4 deleted before commit. No audio was added.

Follow-ups (owner: Supervisor / product lane, not this run): the refresh POST returned `{"code":"unauthenticated"}` even though the HttpOnly refresh cookie was planted and sent. The cause was not investigated by this lane (one-shot rule, read-only slice). A future ticket should determine why the BFF refresh rejected a still-valid 336h refresh token on a 90s access-token expiry and fix the continuity path; this ticket stays open with the FAIL evidence.
