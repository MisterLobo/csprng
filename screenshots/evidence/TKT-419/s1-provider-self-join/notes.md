# S1 — provider self-join / provider sign-in (TKT-419 one-shot)

Navigation: address bar
Bypass markers: none

Browser/MCP entry: chrome-devtools-nomedia (no fake-media flags, --deny-permission-prompts). This is the stage that needed media: s4-join-leave-rejoin only.

Viewport verified via evaluate_script returning {innerWidth:854,innerHeight:480,devicePixelRatio:1}: 854x480 @ DPR1.

Media permission state: {"camera":"denied","microphone":"denied"} (verbatim literal from navigator.permissions.query in this browser)
Protocol expectation recorded separately, not substituted for the observation: Media permission state: {"camera":"prompt","microphone":"prompt"} — observed literal is `denied` under --deny-permission-prompts; no state was inferred.
getUserMedia probe: NotAllowedError (verbatim return from real getUserMedia({audio:true,video:true}) probe)

Actions (executed once):

1. Address bar → /auth/login (before.png, before.snapshot.txt).
2. Signed in with the preflight provider2 account provider2.proof.1795937175326@example.com / LiveProof!2026. Screencast started immediately before Sign In and stopped 1.05s later (recording.webm: VP9, 1.137s).
3. Dashboard confirmed user 8293bd45-f19e-d29b-32d7-bc39eae5b44b, role c.independent.
4. Address bar → /provider/profile and /provider/availability: both redirected to /provider/join (no in-memory wizard token after an address-bar login; source apps/web/src/app/provider/profile/page.tsx:11-16 and provider/availability/page.tsx:11-16). No submit was made and no provider was created or modified. Returned to Dashboard via the nav menu; after.png/after.snapshot.txt captured there.

Result: PASS for provider identity + session POST; UI profile/availability pages are redirect-gated and are recorded as such. Provider identity, 7 wide availability blocks, processed outbox, 768-dim embedding and graph vertex were verified in the preflight read-only SQL (see network.json DB entries) before stage execution; no mid-run provisioning occurred.

Identifiers:

- Provider ID: 02a24a0c-d656-4f8b-bec9-4f49e3c52dfc (Proof Provider 2, active, ["consultation"])
- Provider account: provider2.proof.1795937175326@example.com; authenticated user id 8293bd45-f19e-d29b-32d7-bc39eae5b44b
- Availability: 7 active blocks, days 0-6, 00:00-23:00 Europe/London
- Booking ID: not applicable to this stage (created in S2)

Evidence: full-page PNGs/snapshots, VP9 WebM (transient MP4 deleted), raw request body files, network.json (HTTP + DB read-only entries), console.json, messages.txt. No runtime server-log line was fabricated; none was available through the MCP or a log file, so only source-file excerpts are labelled as such.
