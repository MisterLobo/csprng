# S3b — dev Simulate Payment (TKT-419 one-shot)

Navigation: nav menu (Bookings)
Bypass markers: none

Browser/MCP entry: chrome-devtools-nomedia (no fake-media flags, --deny-permission-prompts). This is the stage that needed media: s4-join-leave-rejoin only.

Viewport verified via evaluate_script returning {innerWidth:854,innerHeight:480,devicePixelRatio:1}: 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"} (verbatim literal from navigator.permissions.query in this browser)
Protocol expectation recorded separately, not substituted for the observation: Media permission state: {"camera":"prompt","microphone":"prompt"} — observed literal is `denied` under --deny-permission-prompts; no state was inferred.
getUserMedia probe: NotAllowedError (verbatim return from real getUserMedia probe)

Actions (executed once):

1. Nav Bookings → /bookings; before.png / before.snapshot.txt show the new booking Pending.
2. Screencast started immediately before clicking Simulate Payment for booking b3de32da-668d-419b-9256-48ae46b6fc30 and stopped 0.45s later (recording.webm: VP9, 0.458s).
3. POST /api/booking/bookings/<id>/payment/simulate → 201 with confirmedAt 2026-11-29T10:45:18Z. after.png / after.snapshot.txt show the row status Confirmed.

Result: PASS. Booking status moved PENDING → CONFIRMED on the new booking created in S2. This is the dev-only Simulate Payment button on /bookings, not a direct API call or DB write.

Identifiers:

- Provider ID: 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc
- Booking ID: b3de32da-668d-419b-9256-48ae46b6fc30 (CONFIRMED at 2026-11-29T10:45:18Z)

Evidence: full-page before/after PNG + snapshots, VP9 WebM (transient MP4 deleted), raw simulate response body file, network.json, console.json, messages.txt. No Socket.IO frame or runtime server log was available in this stage; the RPC entry is an explicitly labelled source excerpt.
