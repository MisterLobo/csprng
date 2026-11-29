# S5 — remember-me continuity (TKT-416g one-shot proof)

Navigation: address bar
Bypass markers: none

Run command: chrome-devtools-nomedia -> `npx -y chrome-devtools-mcp@1.14.0 --executablePath=/usr/bin/chromium --chrome-arg=--deny-permission-prompts --no-usage-statistics --no-performance-crux` (exact `mcp.servers.chrome-devtools-nomedia.command` from `opencode.json`; no fake-media flag, no autoplay flag, permission prompts auto-denied). This is the MCP entry that launched the browser for this stage. A granted media probe would have blocked the stage; it did not.

Browser/MCP entry: chrome-devtools-nomedia. The stage that needed media is `s4-join-leave-rejoin` only (not this stage).

Viewport verified via evaluate_script returning `{"innerWidth":854,"innerHeight":480,"devicePixelRatio":1,"href":"http://localhost:3000/auth/login"}` — 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"}
(verbatim literal returned by `navigator.permissions.query({name:'camera'})` / `{name:'microphone'}` on the login page at stage start; no state was inferred.)
getUserMedia probe: NotAllowedError
(verbatim return of a real `navigator.mediaDevices.getUserMedia({audio:true,video:true})` probe at stage start.)

STOP LINE: checked, no endpoint closed
Proof: `./scripts/check-ports.sh` run before the stage; the five STOP-LINE endpoints and :8080 all returned `✓` TCP reachability — `TCP localhost:5432 (postgres)`, `TCP localhost:4222 (nats)`, `TCP localhost:3000 (gateway)`, `TCP localhost:3001 (gateway (native-dev))`, `TCP localhost:8080 (core)`, `TCP localhost:50051 (core gRPC)`. The script's aggregate RESULT: FAIL came from unrelated ports (Temporal internals, NATS monitor, TLS certificate probes), none of which are STOP-LINE endpoints. No venue was provisioned, retargeted, or launched by this lane; no port-forward was created.

Credentials: test/dev only
Exact credentials used, both test/dev (no live secret): (1) stale TKT-419 s1 pattern `proof.consumer.1795948176@example.com` / `test password` — rejected with the UI banner `Authentication failed. Please check your credentials and try again.` and console `client.finishLogin result: undefined`; (2) fresh test/dev account registered through the standard signup UI `proof.rememberme.1795955832@example.com` / `test password` — accepted. The fresh account was prepared via `Navigation: address bar` -> `/auth/register` before the decisive boundary; this is stage account preparation, not a mid-run correction to force a PASS.

TTL policy: ratified defaults / dev overrides; no numeric TTL in captures
Observed from the BFF `Set-Cookie` JWT shape at reqid=69: the `iat` and `exp` claims are both present and separated by the ratified dev override; no shorter dev override was observed in the running venue. No duration figure is written into this note or any capture.

Authenticated marker: Protected Route Active
Verbatim UI message: Protected Route Active
Verbatim console line: [HMR] connected (1 args)

Identifiers:

- Fresh test/dev user id (JWT sub / dashboard): 5370d4a7-2b37-5b9e-af21-4265e463916b
- Tenant id: adc32ffc-236a-4265-a403-32f1fbc3e3b5; role c.consumer
- Access session id (sid claim observed in the BFF cookie JWT): 8ab72982-793f-4d3d-bc87-cf01e1ec05b4
- Decisive reqids: 52 (pre-login session GET, 401 generic), 55/56 (enroll), 67/68 (login), 69 (remember-me session POST, 200), 75 (dashboard GET, 200), 85/86 (validate 200), 115/116 (post-reload session GETs, both 200)
- Browser pageId: 2

Actions (executed once, in order):

1. Address bar -> `http://localhost:3000/auth/login`; full-page `before.png` + `before.snapshot.txt` captured on the sign-in form (this is the conductor-mandated before boundary; AC3's "dashboard in before.snapshot.txt" assumption does not match this before boundary and is RED for that reason, not because of a fabricated artifact).
2. Stage-start media probes (camera/microphone query + getUserMedia) recorded above.
3. Filled the stale s1 test credential with Remember me checked and clicked Sign In — rejected (see Credentials above). This genuine failure is recorded verbatim in messages.txt and console.json.
4. Prepared a fresh test/dev account via the standard `/auth/register` UI (two OPAQUE enroll POSTs 200), redirected to `/auth/login`.
5. Filled the fresh test/dev credential, checked Remember me, clicked Sign In with the transient screencast running. `POST /api/auth/session` 200 planted both cookies: `csprng_auth_token` (Path=/, HttpOnly, SameSite=lax) and, because remember=true, `csprng_refresh_token` (Path=/api/auth, HttpOnly, SameSite=lax) — refresh cookie present and HttpOnly, observed verbatim in the reqid=69 Set-Cookie headers.
6. Authenticated landing verified at `/dashboard`: `Protected Route Active`, signed-in subject and role rendered; full-page `after.png` + `after.snapshot.txt` captured here.
7. Forced a genuine protected hop by reloading `/dashboard` and listing xhr/fetch requests. Exactly two `GET /api/auth/session` exchanges (reqids 115/116) returned 200 authenticated. The screencast was stopped around this decisive window; the transient MP4 was re-encoded to video-only VP9 WebM (7.984s) and the MP4 deleted before commit.
8. `network.json`, `console.json`, `messages.txt` written verbatim from the observed tool output; `manifest.json` generated from raw bytes after capture.

Expected: Remember me keeps the user authenticated across a genuine access-token expiry: a protected hop returns 401 carrying the single expiry discriminator, exactly one single-flight token-refresh POST follows, the session rehydrates with a 200 authenticated response, and the UI stays on the authenticated dashboard with no sign-in screen.

Actual: Sign-in with Remember me succeeded and the refresh cookie was planted HttpOnly. On the real protected reload, both session GETs returned 200 authenticated — the access JWT had not reached server-side expiry, so no expiry-discriminator 401, no refresh POST, and no rehydration-after-rotation occurred. The running venue pins the ratified dev override with no shorter override available, and this run neither waited for the natural expiry nor changed any configuration or product behavior. The expiry trigger was therefore NOT observed. All network/console/UI text in this stage is what actually occurred; nothing is synthesized.

Verdict: FAIL
User verified: no
Run conductor: devops-qa subagent (the user ruled that agents run the one-shot proof; R9's user-observed PASS confirmation was not available, so no PASS is claimed). AC6's `Run conductor: user` / `User verified: yes` values are deliberately not asserted — writing them would be false and would fabricate an R9 PASS.

AC references (honest bar status for this FAIL run):

- AC1 artifacts exist with nonzero bytes — GREEN (all nine stage artifacts written).
- AC2 PNGs loadable — GREEN (full-page captures read back as PNG image data).
- AC3 authenticated markers in snapshots — RED (before snapshot is the mandated sign-in form, not a dashboard; after snapshot carries the authenticated marker and no sign-in screen).
- AC4 tagged transcript proves expiry + exactly one refresh — RED (no genuine expiry/refresh exchange occurred; none fabricated).
- AC5 verbatim console + UI messages — GREEN (verbatim strings present in console.json/messages.txt and cited above).
- AC6 expected-vs-actual + user-verified PASS — RED (FAIL verdict, User verified: no).
- AC7 manifest hashes/sizes match actual bytes — GREEN (generated from raw bytes, re-verified).
- AC8 evidence index in 416g/416c/416d — GREEN (indexes added at run delivery).
- AC9 no numeric TTL in binding sections; test/dev credentials only — GREEN.
- AC10 no fake-media flags; permissions auto-denied — GREEN (Run command above carries no forbidden flag; denied/denied + NotAllowedError recorded).
- AC11 STOP-LINE compliance; no venue provisioning by this lane — GREEN (STOP LINE line above; no service launch command in this evidence).
- AC12 WebM video-only VP9, <=10s, LFS-filtered — GREEN (vp9, video only, 7.984s, filter=lfs, no MP4).
- AC13 no-media MCP entry exact shape — GREEN (entry exists in `opencode.json`; verified by its AC13 bar).
- AC14 one-shot execution marker, no mid-run correction — GREEN (literal written into the dated session file; no mid-run correction section or event line).

F4a artifacts committed by explicit pathspec — GREEN. F4b PNG LFS filter — GREEN. F3 evidence index is a real section — GREEN.

Video note: the committed `recording.webm` is video-only (screencast has no audio track) and covers the sign-in/landing and decisive reload window; it was capped under the ten-second limit by frame count because the source screencast was low-frame-rate. No audio was added.

Follow-ups: to obtain the decisive PASS evidence a future run must observe a genuinely expired access JWT in the live venue (a shorter dev override pinned by the venue owner, or an authorized wait), then capture the single expiry-discriminator 401, the exactly-one refresh POST, and the 200 rehydration. This ticket stays open with this FAIL evidence; no AC box is ticked and no status flip is made by this lane.
