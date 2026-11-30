# S3a — Stripe Payment Element (TKT-419 one-shot)

Navigation: nav menu / Bookings-list Continue to payment link
Bypass markers: none

Browser/MCP entry: chrome-devtools-nomedia (no fake-media flags, --deny-permission-prompts). This is the stage that needed media: s4-join-leave-rejoin only.

Viewport verified via evaluate_script returning {innerWidth:854,innerHeight:480,devicePixelRatio:1}: 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"} (verbatim literal from navigator.permissions.query in this browser)
Protocol expectation recorded separately, not substituted for the observation: Media permission state: {"camera":"prompt","microphone":"prompt"} — observed literal is `denied` under --deny-permission-prompts; no state was inferred.
getUserMedia probe: NotAllowedError (verbatim return from real getUserMedia probe)

Actions (executed once):

1. On /bookings captured before.png / before.snapshot.txt, then clicked the Continue to payment link for booking b3de32da-668d-419b-9256-48ae46b6fc30. Screencast started immediately before the click and stopped 0.3s later (recording.webm: VP9, 0.313s).
2. Checkout page rendered "Complete your payment", a Stripe Payment Element iframe ("Secure payment input frame"), the text "Payment details are handled by Stripe and never touch our servers. Nothing is charged at this step.", and a Save payment method button. after.png / after.snapshot.txt captured there.
3. Setup-intent POSTs returned 201 with a client secret; the payment-context GETs returned 404 with the verbatim Nest error body. No card details were entered and no payment was made.

Result: BLOCKED (record-and-proceed per the standing S3a ruling). The Payment Element loads, but /api/v1/bookings/<id>/payment/context has no GET route (client call at apps/web/src/lib/booking/checkout.ts:283); no payment was completed. The run advances to S3b (dev Simulate Payment) as ruled. No bypass was used.

Identifiers:

- Provider ID: 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc
- Booking ID: b3de32da-668d-419b-9256-48ae46b6fc30 (PENDING at stage start)
- Stripe setup intent client secret prefix: seti_1Uh5ZSHMAa8GfovOfNRNNPCz (full value in setup-intent.response.network-response)

Evidence: full-page PNGs/snapshots, VP9 WebM (transient MP4 deleted), raw setup-intent/404 body files, network.json, console.json (messages emitted in this stage; earlier preserved messages live in S2's console.json), messages.txt. No Socket.IO frame was observed in this stage's network list.
