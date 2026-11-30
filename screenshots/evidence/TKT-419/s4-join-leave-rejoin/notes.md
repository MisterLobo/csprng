# S4 — join, leave, rejoin (TKT-419 one-shot)

Navigation: address bar (/auth/login, /bookings, booking detail) and the booking-detail Join live session link
Bypass markers: none

Browser/MCP entry: chrome-devtools (fake camera/mic flags: --use-fake-device-for-media-stream, --use-fake-ui-for-media-stream, --autoplay-policy=no-user-gesture-required). Media stage: s4-join-leave-rejoin — the only stage needing media. Before S4 the dedicated chrome-devtools-nomedia Chromium was SIGTERM'd because both MCP entries share the same default Chrome profile lock; that was a tooling lane switch only — no venue, service, database, or app state was started/stopped/provisioned, and the booking had already been created and confirmed in S2/S3b.

Viewport verified on both pages via evaluate_script returning {innerWidth:854,innerHeight:480,devicePixelRatio:1}: 854x480 @ DPR1.

Media permission state (fake-media browser, both peers): {"camera":"granted","microphone":"granted"} (verbatim from navigator.permissions.query)
getUserMedia probe (fake-media browser, both peers): GRANTED with live Fake Default Audio Input audio + fake_device_0 video tracks (verbatim return from a real getUserMedia({audio:true,video:true}) probe)

Actions (executed once, in order):

1. Address bar → /auth/login in two isolated contexts (consumer and provider2); both signed in. Consumer user aeda6497-8054-acd4-8c7b-8de5c6cf5ea9 (c.consumer); provider user 8293bd45-f19e-d29b-32d7-bc39eae5b44b (c.independent).
2. Both navigated via address bar to /bookings, clicked booking b3de32da-668d-419b-9256-48ae46b6fc30 (status Confirmed), then clicked Join live session → device preview → Join. Device preview showed fake devices and "Mic level: good".
3. Both pages reached LIVE with "connection_state: connected". evaluate_script on each page returned a local <video aria-label="Local video"> and a remote <video aria-label="Remote participant video">, both readyState=4 with audio+video tracks readyState="live"; remote track labels "remote audio"/"remote video". Persisted markup in dom.html and provider.dom.html.
4. Camera off/on and mute/unmute on each side, with cross-peer echo: consumer camera off removed the consumer local tile and the provider remote tile; camera on restored readyState=4 live tracks on both. Consumer mute set local audio enabled=false and removed the provider's remote audio track with a "Muted" cue; unmute restored. The provider camera/mute off/on produced the symmetric echo on the consumer page.
5. Consumer clicked End call (Leave on the /session surface): consumer page showed "b3de32da-... — Call ended" and the provider page kept LIVE with only its local tile (remote tile gone).
6. Consumer rejoined via address bar /bookings → booking detail → Join live session → device preview Join. Both pages again showed LIVE with You + Remote participant; evaluate_script confirmed restored local and remote live video tracks (consumer remote 640x480, provider remote 480x360, advancing currentTime). after.png / after.snapshot.txt and after-provider.png / after-provider.snapshot.txt captured there.

Result: PASS. Two-peer real fake-camera feeds, symmetric camera/mic off/on echo, leave, and rejoin through the standard /bookings → detail → Join live session path all observed. No /conference direct URL, stub endpoint, DB write, or API call substituted for a UI step.

Recording: two transient screencasts taken during the join/rejoin were longer than the 10s cap (20.6s and 15.0s) and were discarded; the committed recording.webm is a later 0.55s video-only VP9 capture of the decisive camera off/on toggle on the consumer peer. No recording.mp4 exists in the evidence tree.

Identifiers:

- Provider ID: 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc (graph vertex provider_id; Graph v.id is internal and not used as identity)
- Booking ID: b3de32da-668d-419b-9256-48ae46b6fc30 (CONFIRMED)
- Consumer join-ticket sub: aeda6497-8054-acd4-8c7b-8de5c6cf5ea9; provider join-ticket sub: 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc; tenant adc32ffc-236a-4265-a403-32f1fbc3e3b5

Evidence: full-page before/after/live PNGs + snapshots for both peers, dom.html/provider.dom.html outerHTML, VP9 WebM (transient MP4s deleted), join-ticket and Socket.IO polling body files, network.json, console.json, messages.txt. Socket.IO entries record only the Engine.IO packet bytes actually captured (ping '3', pong '6'); window.\_\_evidenceFrames was absent so no emitted frame names are asserted. Runtime server logs were not readable through the MCP; RPC entries are explicitly labelled source-file excerpts.
