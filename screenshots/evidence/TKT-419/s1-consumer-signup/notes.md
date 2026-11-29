# S1 — consumer signup (TKT-419 one-shot)

Navigation: address bar
Bypass markers: none

Browser/MCP entry: chrome-devtools-nomedia (no fake-media flags, --deny-permission-prompts). This is the stage that needed media: s4-join-leave-rejoin only.

Viewport verified via evaluate_script returning {innerWidth:854,innerHeight:480,devicePixelRatio:1}: 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"} (verbatim literal from navigator.permissions.query in this browser)
Protocol expectation recorded separately, not substituted for the observation: Media permission state: {"camera":"prompt","microphone":"prompt"} — the observed literal is `denied` because Chromium auto-denies under --deny-permission-prompts; no state was inferred.
getUserMedia probe: NotAllowedError (verbatim return from real navigator.mediaDevices.getUserMedia({audio:true,video:true}) probe)

Actions (executed once, in order):

1. Address bar → http://localhost:3000/auth/register (before.png, before.snapshot.txt).
2. Filled Full name = Proof Consumer, Email = proof.consumer.1795948176@example.com, Password = test password, agreed to Terms; clicked Create Account.
3. Redirected to /auth/login; OPAQUE enroll POSTs 200 (two rounds).
4. On /auth/login filled the fresh consumer email and password, checked Remember me.
5. Screencast started immediately before clicking Sign In; stopped 1.1s later after the success banner (recording.webm: video-only VP9, 1.179s).
6. after.png + after.snapshot.txt captured on /dashboard.

Result: PASS. Fresh consumer created; sign-in with Remember me posted /api/auth/session (reqid=41) and the server returned {"stored":true}; dashboard snapshot reads "Protected Route Active" and the authenticated subject.

Identifiers:

- Fresh consumer email: proof.consumer.1795948176@example.com
- Authenticated user id (JWT sub / dashboard): bdb955be-f646-960f-a155-a276e0187817
- Tenant id: adc32ffc-236a-4265-a403-32f1fbc3e3b5; role c.consumer
- Provider ID and booking ID: not applicable to this stage (preflight provider 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc is used in S2–S4)

Evidence: full-page before/after PNG + matching snapshots, transient MP4 re-encoded to recording.webm (transient deleted), raw request/response body files, network.json, console.json, messages.txt. Socket.IO frames were not observed in this stage's network list; no socket traffic is claimed here. Source log excerpt is labelled as a source-file excerpt, not a captured runtime log line.
