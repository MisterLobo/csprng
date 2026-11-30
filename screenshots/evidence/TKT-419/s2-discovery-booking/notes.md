# S2 — discovery and booking (TKT-419 one-shot)

Navigation: address bar and nav menu (Home / Bookings links)
Bypass markers: none

Browser/MCP entry: chrome-devtools-nomedia (no fake-media flags, --deny-permission-prompts). This is the stage that needed media: s4-join-leave-rejoin only.

Viewport verified via evaluate_script returning {innerWidth:854,innerHeight:480,devicePixelRatio:1}: 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"} (verbatim literal from navigator.permissions.query in this browser)
Protocol expectation recorded separately, not substituted for the observation: Media permission state: {"camera":"prompt","microphone":"prompt"} — observed literal is `denied` under --deny-permission-prompts; no state was inferred.
getUserMedia probe: NotAllowedError (verbatim return from real getUserMedia probe)

Actions (one stage, executed in order; no provisioning changed):

1. Address bar → /auth/login; signed in as the tenant-matched consumer alice.live.1795933153604@example.com (password LiveProof!2026) after the freshly created S1 consumer's tenant-scoped search returned empty.
2. Nav Home → homepage; before.png / before.snapshot.txt captured on the search form.
3. Typed `consultation today 16:00` and clicked Search providers. Three UI searches were made: attempts 1 and 2 returned `{"providers":[]}` and the literal empty-state message (no Stage-8 audit row was written); attempt 3 returned cards. Nothing was provisioned or written to the venue between attempts.
4. results.png / results.snapshot.txt show card "Proof Provider 2", next availability 7:00 PM, and Book URL with provider_id=02a24a0c-d656-4f8b-bec9-4f49e3c52dfc — matched to the preflight provider ID, not inferred.
5. Clicked Book for that card; selected the future slot 7:00 PM (2026-11-29T11:00:00Z–12:00:00Z). Screencast started immediately before Confirm booking and stopped 0.4s later (recording.webm: VP9, 0.406s).
6. POST /api/booking/bookings → 201, booking_id b3de32da-668d-419b-9256-48ae46b6fc30, status PENDING; after.png / after.snapshot.txt show "Hold in progress". Address bar → /bookings; bookings.png / bookings.snapshot.txt show the PENDING row and its provider_id.

Result: PASS. Booking created once via the UI from the matched discovery card; status PENDING at stage end.

Identifiers:

- Provider ID: 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc (Proof Provider 2)
- Booking ID: b3de32da-668d-419b-9256-48ae46b6fc30 (PENDING, expires 2026-11-29T10:54:58Z)
- Consumer used for booking: alice.live.1795933153604@example.com, user aeda6497-8054-acd4-8c7b-8de5c6cf5ea9, tenant adc32ffc-236a-4265-a403-32f1fbc3e3b5 (slug ggwp)
- Fresh S1 consumer: proof.consumer.1795948176@example.com, user bdb955be-f646-960f-a155-a276e0187817

Evidence: full-page before/after plus results.png and bookings.png (all hashed), matching snapshots, VP9 WebM (transient MP4 deleted), raw request/response body files, network.json (HTTP + labelled source log excerpts), console.json, messages.txt. No Socket.IO frame was observed in this stage's network list; no runtime server log file was readable, so log entries are explicitly labelled source-file excerpts.
