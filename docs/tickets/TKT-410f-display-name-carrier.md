<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410f — Display-name carrier for live-session tiles, prefilled from the signed-in user's own name; persistent mic/camera prefs in preview and room UI

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, backend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead (owns the display-name carrier lane; draft pre-flight and dispatch remain later user rulings)
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (web prefill + join/render carrier, pending); backend-dev (Signal `room:peers` payload builder, pending); frontend-testing (testing, pending); backend-testing (testing, pending); frontend-lead (QA and closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Child of:** [TKT-410](TKT-410-live-session-peer-discovery.md) — this is a **LETTERED SIBLING** (`f` is the next free slot after 410a–410e; verified with `scripts/gate-ticket-uniqueness.mjs`, which excludes lettered children by design). TKT-410 is `done`.
- **Sibling note:** [TKT-410a](TKT-410a-real-media-negotiation.md) (`done`, real media), [TKT-410b](TKT-410b-disconnect-presence.md) (abrupt-disconnect presence), [TKT-410c](TKT-410c-signal-join-key-hardening.md) (join-key hardening), [TKT-410d](TKT-410d-socket-connect-error-ux.md) (`connect_error` UX) and [TKT-410e](TKT-410e-consumer-participant-carrier.md) (authoritative ConsumerID carrier) are **unrelated siblings** with separate close bars. This ticket consumes 410a's landed real-media path byte-identically and does not close, reopen or flip any sibling.
- **Contract amendment:** by addition, this ticket supersedes TKT-410 R3's closed `room:peers` payload. The parent is `done`; **no parent byte is rewritten or reordered** — the amendment lives in this sibling's Decision log and Requirements.

## Goal

Participants in a live session carry the display name entered on the preview page, so a remote tile shows that human-readable name instead of a random UUID. The preview page's **Display name** input is **prefilled from the signed-in user's own display name** (the Provider's `ProviderProfile.display_name` reached through `getProviderProfile()`), remains user-editable, and the **edited** value is what goes on the wire. On the wire the name rides in a **separate, validated `display_name` field** on the `join` event and on each `room:peers` peer entry; the existing opaque `alias` is unchanged and stays the identity/replay key. Both the session and conference pages are wired end-to-end so Provider and Consumer tiles show the entered name, while the alias remains a UUID from which the name is not derivable. Absent or invalid sources fail closed (an empty, user-required field or a clearly labeled generic fallback — never a random UUID shown as a name, never a name fabricated from the alias). The name is display-only: never logged, never sent to Core/NATS/JetStream, never added to a presence carrier. **Co-located preview concern (same ticket, same close bar):** the preview page's mic and camera toggles persist their boolean state in `sessionStorage` under one namespaced key (`csprng_rtc_media_prefs`), validated on read with fail-closed defaults, written on every toggle, and are **loaded again in the in-call room UI on every (re)join/reconnect** — applied to the real send tracks (`track.enabled`) and the local tile, with in-room toggles writing back so preview and room stay consistent in both directions. Both the session and conference pages share the key and semantics; no fabricated camera-on state exists when no track is present (the tile's avatar fallback renders instead). Every bar is hermetic; no live venue, pod, port-forward or credential is used.

## Requirements

- **R1 — The alias stays opaque and unchanged.** `alias` remains a fresh `crypto.randomUUID()` tile/identity/replay key; no display name is embedded in it, derived from it, or derived into it, and it is never reinterpreted as a principal, role, tenant or name. `display_name` is a distinct field carried beside it. Supersedes: none.
- **R2 — Closed peer payload amended by addition.** The `room:peers` payload becomes exactly `{ room_id, peers: [{ alias, display_name }] }`; every peer entry has both fields, no serde tag, no id, role, tenant, principal, timestamp or other field. Supersedes: [TKT-410](TKT-410-live-session-peer-discovery.md) R3 at `docs/tickets/TKT-410-live-session-peer-discovery.md:25` (payload pinned as exactly `{ room_id: string, peers: [{ alias: string }] }`), via this ticket's dated 2026-11-27 by-addition Decision-log row. The parent is `done` and its bytes are not rewritten.
- **R3 — Bounded, validated, display-only name.** The wire value is the user-entered preview input: non-empty after trim, at most **64 Unicode code points**, no C0/C1 control characters, and no `<`/`>` markup characters. It is rendered only as a React text child (never `innerHTML`/`dangerouslySetInnerHTML`). An absent or invalid value is refused or replaced by a fail-closed fallback at the client. The name is never logged and never sent to Core, NATS, JetStream or any presence carrier. Supersedes: none.
- **R4 — Both room pages wired, byte identity preserved.** Session and conference pages each emit `join` with `{ alias, display_name }` before `get-router-caps`, register the same closed `room:peers` listener, and render the remote `display_name` on the remote tile. TKT-410's join-emit/listener ordering and TKT-410a's real-media path stay byte-identical; the Consumer's fail-closed admission decision (TKT-410 AC24, pending TKT-410e) is unchanged — this ticket carries a name, never an operand or admission decision. Supersedes: none.
- **R5 — Security surface and landed media path byte-identical.** The 401 envelope, `grpcAuthDenied`, join-ticket signing (algorithm/key/claims), the tenant key, the five hash-locked security files from TKT-410a AC14, TKT-410's join-before-caps/`room:peers` listener ordering, TKT-410a's real-media modules (`media-negotiation.ts`, `device.ts`, `transport.ts`) at their landing blob, and any Signal/Core production code beyond the `room:peers` payload builder are unchanged. Supersedes: none (the two additions below widen no parent byte).
- **R6 — Prefill from the signed-in user's own display name, editable.** Both preview pages prefill the Display name input from `ProviderProfile.display_name` (`apps/web/src/lib/provider-journey/api.ts:145-146`) fetched by `getProviderProfile()` → `providerApi.getProfile()` (`api.ts:223-228`, `GET /provider/profile`, same-origin bearer at `api.ts:1-9,57-60`, re-export at `api.ts:442`). The user can still edit the field before joining; the edited value, not the prefill, is the wire value. No new field or endpoint is introduced. Supersedes: none.
- **R7 — Fail-closed prefill fallback.** If the pinned source is absent, unverified, empty or invalid, the field starts empty (user input required) or uses a clearly labeled generic fallback; it is never a random UUID shown as a name, and no name is derived from the opaque alias. Supersedes: none.
- **R8 — Hermetic proof and clean toolchain.** Every bar runs in-process (fake socket, fake profile read, fake emit, fake `sessionStorage`); Jest bars use `FORCE_COLOR=0`, capture-then-grep, `Test Suites: 1 passed, 1 total`, `Tests:.*1 passed`, zero uppercase `FAIL`, and exactly one whitespace-indented fixture-emitted marker whose literal contains no `FAIL` substring. No live venue. Scoped TypeScript toolchain, doc-integrity `--quiet`, uniqueness, index-order, required-sections, scope-clarity, session-stamp and ADR-review gates are clean. Supersedes: none.
- **R9 — Mic/camera prefs persist in one namespaced `sessionStorage` key.** The only persisted shape is `{ muted: boolean, cameraOff: boolean }` under `csprng_rtc_media_prefs`; reads validate the exact boolean shape and absent/corrupt/malformed values fail closed to `muted=false, cameraOff=false`; every toggle writes the full shape back. `localStorage` is never used, and no token, identity, display name or device id is ever stored in this key. Supersedes: none.
- **R10 — Prefs are truthful, not cosmetic, on both preview pages.** The persisted prefs are re-read from storage on mount **before the first `getUserMedia` permission request**, applied to the preview constraints and to the local tile's `muted`/`videoOff` state, and the session and conference pages share the same key and semantics. Supersedes: none.
- **R11 — The same prefs are loaded in the in-call room UI on every (re)join/reconnect.** At join and at each rejoin/reconnect both pages re-read `csprng_rtc_media_prefs` and apply it to the real send track(s) via `track.enabled` and to the local tile's rendered state **before/at join**, not merely to the preview stream; toggling inside the room writes back to the same key and updates the track; a later preview change or rejoin is therefore reflected in the room. Absent/corrupt storage fails closed in the room too, and no camera-on state is fabricated when no track exists — the tile's existing avatar fallback renders instead. Supersedes: none.

## Background / context

All `file:line` pins below were read-only verified by bytes on 2026-11-27 at cut HEAD `0a0ae98d2d23b636ee406f42a1b779f0c002ebb8` in the supplied session `ses_de2705d61ffeNbFLiEWI3ZBv4E`.

**The defect (verified).**

- `apps/web/src/app/session/[roomId]/page.tsx:1067-1075` renders a `Display name` input whose value is the hard-coded read-only string `Guest (from invite)`; `apps/web/src/app/conference/[roomId]/page.tsx:1171-1178` renders the same control bound to `displayName`.
- `apps/web/src/app/conference/[roomId]/page.tsx:362-371` initializes that value with a random per-mount `useState(() => …)` (`Guest-` + two random bytes); the session page has the same per-mount shape. Neither value is a user-entered name and neither is carried on the wire.
- `newRoomAlias()` (`session/[roomId]/page.tsx:285-291`) mints a fresh `crypto.randomUUID()`; `socket.emit('join', { alias })` is at `session/[roomId]/page.tsx:774`. Remote tiles are built from the alias (`participant.name` placeholder at `session:765-769`, `session:1281`, `conference:467`).
- [TKT-410](TKT-410-live-session-peer-discovery.md) R3 pins `room:peers` as CLOSED with exactly `{ room_id, peers: [{ alias }] }` (`TKT-410:25`); the parser at `session/[roomId]/page.tsx:294-314` and the Rust builder at `apps/signal/src/rtc/signaling/peer_discovery.rs:50-66,143-152` implement that closed shape. [TKT-410a](TKT-410a-real-media-negotiation.md) (`done`) landed real media and consumed that parser; its join/room:peers listener blob is byte-locked at `18ef7b074721180787bdf4927160946d4b12f1af`. Both parent tickets are `done`, so this change is a by-addition amendment in a sibling, not a parent rewrite.

**Authoritative display-name source — verified by bytes (no invented field or endpoint).**

- `apps/web/src/app/api/auth/session/route.ts:166-175` returns only `authenticated`, `subject` and `roles`; there is **no display name** in the signed-in session response, and `apps/web/src/lib/auth/api.ts` has no `display_name`/`displayName` field. The session route therefore cannot prefill a name.
- `apps/web/src/lib/booking/api.ts:373-413` defines `ProviderPublicView.displayName` from `GET /api/v1/providers/{id}/public`, keyed by an explicit provider id — that is a **public profile lookup**, and for the Consumer caller the booking's provider is the **counterparty**, not the caller's own identity.
- `apps/web/src/lib/booking/list-bookings.ts:24-31,210-223` exposes `BookingListEntry.providerDisplayName`, but `:218` assigns `row.provider_id`, i.e. an id, not a human display name, and again a counterparty for the Consumer.
- `apps/web/src/lib/provider-journey/api.ts:145-153` defines `ProviderProfile.display_name`, fetched by `providerApi.getProfile()` at `:223-228` from `GET /provider/profile` through the same-origin `/api/provider-journey` proxy that attaches the signed-in user's bearer (`:1-9,57-60`), re-exported as `getProviderProfile` at `:442`. `apps/web/src/app/provider/profile/profile-form.tsx:80-81,114,241-243` uses that same profile field for the Provider's own editable name. **This is the pinned source**: it is the signed-in Provider's own profile, not a counterparty's, and it is already reachable from the browser without a new endpoint. No Consumer-side own display-name field exists in `apps/web/src` or `apps/gateway/src` at HEAD, so the Consumer role takes R7's fail-closed fallback (empty, user-required) — the Consumer remains fail-closed on admission anyway until [TKT-410e](TKT-410e-consumer-participant-carrier.md) lands.

**Why a separate field:** the alias is TKT-410's identity/replay key and must stay byte-stable; embedding a user-chosen, editable string in it would change identity semantics, allow replay-key collisions and leak a display value into a key. The published R3 contract is closed, so the extension is recorded as a dated by-addition supersession in this sibling's Decision log with the parent left untouched.

**Mic/camera persistence seam — verified by bytes at the same cut HEAD.**

- Session preview already owns `const [muted, setMuted] = useState(false)` and `const [cameraOff, setCameraOff] = useState(false)` (`session/[roomId]/page.tsx:469-470`), toggles them at `:960-961` (the keyboard `toggleMute` / `toggleCamera` handlers declared at `:940-945`), and always requests both tracks with `media.getUserMedia({ audio: true, video: true })` at `:546`. Both states reset to `false` on every mount — no persistence exists today.
- Conference preview has the same pair (`conference/[roomId]/page.tsx:377-378`), passes `muted` and `videoOff: cameraOff` into the local tile (`:454-461`), toggles at `:1086-1087`, and requests both tracks at `:586`. Same reset-on-mount defect.
- `sessionStorage` is already used elsewhere in the app with a namespaced key and validated parse: `apps/web/src/lib/provisional/api.ts:44-70` (`csprng_provisional_session`, `JSON.parse` plus shape/expiry checks, `catch → null`). This is the pattern to follow, not a new storage abstraction.
- The in-call room UI reads its state from component state at render; persisting only in the preview would leave the room untruthful. The pin therefore re-reads the same key at join and at each (re)join/reconnect and applies it to the real send tracks and the local tile.

## Scope

- In scope:
  - Web: prefill both preview inputs from the pinned `ProviderProfile.display_name` via `getProviderProfile()`; keep the field editable; validate the edited value; emit `{ alias, display_name }` on `join`; consume `display_name` from closed `room:peers`; render it as the remote tile name on both pages.
  - Signal: extend the `room:peers` payload builder and its closed parser contract with a separate `display_name` field; validate/refuse malformed names fail-closed. The `join` handler accepts the paired field without changing alias handling.
  - Preview mic/camera toggle persistence: a small shared `sessionStorage` helper with the namespaced key, exact boolean shape, validated read with fail-closed defaults and a write-on-toggle seam, wired into both preview pages before the first permission request.
  - In-call room UI prefs: re-read the same key at join and every (re)join/reconnect, apply to real send tracks and the local tile, allow in-room toggles to write back, and render the existing avatar fallback when no camera track exists.
  - Hermetic fixtures named in `## Implementation details` with one distinctive marker each, plus this ticket's Decision log, index row and by-addition contract amendment.
- Out of scope / non-goals:
  - Alias minting semantics, identity/replay keys, join-ticket signing, the 401 envelope, `grpcAuthDenied`, the tenant key, the five hash-locked security files from TKT-410a AC14, and any Signal/Core production code beyond the `room:peers` payload builder — all byte-identical.
  - Any Core/NATS/JetStream/presence carrier, any log line containing the display name, and any display-name-derived claim, mint predicate or admission decision.
  - Consumer admission: TKT-410's Consumer fail-closed refusal (AC24) and TKT-410e's authoritative `consumer_id` carrier are untouched; this ticket does not unblock the Consumer join.
  - `room:state` from [TKT-207af](TKT-207af-signal-room-presence-event.md), seeded tiles, mock names, hard-coded `Provider`/`Consumer` labels, and any new field or endpoint on the auth/session or booking read paths.
  - `localStorage`, any second storage key, and any stored token, identity, display name, device id or other PII; prefs are two booleans only. No new storage dependency or new permission flow is introduced.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, and any test requiring a running gateway, Core or Signal pod.
  - The other lettered siblings' close bars; no dispatch, promotion, status flip, AC tick or push is authorized by this cut.
- Interface boundaries (which half is whose):
  - `room:peers` event (`apps/signal/src/rtc/signaling/peer_discovery.rs:50-66,143-152`) — **this ticket's half** is the added `display_name` field on each peer entry and the paired client parser; the room-name derivation `(tenant_id, room_id)` at `:69-76` and the `PeerAliasRegistry` identity key at `:98-134` are read-only consumed and unchanged.
  - `JoinAlias` (`apps/signal/src/rtc/signaling/endpoint.rs:157-165`) — **this ticket's half** is the optional paired `display_name` field; alias handling and the server-minted fallback UUID stay as-is.
  - Web `join` emit and `room:peers` listener (`session/[roomId]/page.tsx:762-774`, conference equivalent) — **this ticket's half** is the paired `display_name` and the remote tile name; the emit-before-caps ordering and the TKT-410a real-media transport path are byte-locked and unchanged.
  - `getProviderProfile()` / `ProviderProfile.display_name` (`provider-journey/api.ts:145-146,223-228,442`) — **read-only consumed**: the field and route already exist; no new field, endpoint or server-side derivation is authored here.
  - Auth session route (`api/auth/session/route.ts:166-175`) — **read-only consumed and explicitly not a source** (carries `subject`/`roles` only).
  - Core presence verifier (`live_session_trigger.go:584-596`) — **read-only consumed, byte-identical**; no display name crosses into it.
  - `sessionStorage` prefs seam (`apps/web/src/lib/provisional/api.ts:44-70`) — **pattern only, read-only consumed**: the namespaced key + validated-parse + `catch → null` shape is reused; the provisional token and its key are untouched and never mixed with media prefs.
  - Preview/room media paths (`getUserMedia` at `session:546` / `conference:586`, local tile at `conference:454-461`, real tracks in `media-negotiation.ts`) — **this ticket's half** is only the `track.enabled` application of the two stored booleans; transport creation, device acquisition and the TKT-410a real-media path stay byte-identical.

## Implementation details

- **Join carrier (pinned).** Both room pages emit `socket.emit('join', { alias, display_name })`; `alias` is still `newRoomAlias()`'s `crypto.randomUUID()`. `display_name` is the validated, user-editable preview value; the emit stays before `get-router-caps` exactly as in TKT-410.
- **Peer payload (pinned, by-addition amendment).** Signal's `RoomPeers` becomes `{ room_id, peers: [{ alias, display_name }] }`: `room_id` is the verified room id; each peer entry carries the opaque `alias` plus a validated `display_name`. No serde tag, id, role, tenant, principal, timestamp or extra field. A malformed/absent display name is replaced by a short labeled generic fallback server-side (never the alias); the alias registry key is unchanged.
- **Client parser (pinned).** `parseRoomPeers` and its conference twin keep their closed-shape refusal (wrong room, non-array, malformed entry) and local-alias filter, and additionally require `display_name` to be a string satisfying R3; a bad value refuses the event or substitutes the labeled fallback. The remote tile's `name` is the peer's `display_name` rendered as a React text child.
- **Validation contract (pinned).** `trim()`-non-empty; `≤64` code points (`[...value].length`); no `[\u0000-\u001f\u007f-\u009f]`; reject `<` and `>` so markup-looking values never reach a tile. Fail closed on any violation: the client keeps the field user-editable and emits the labeled generic fallback only after an explicit, recorded choice; it never emits a raw invalid value and never logs the rejected input.
- **Prefill seam (pinned).** On mount, the session and conference preview pages call `getProviderProfile()` through an injected fake-capable seam; on success the trimmed `display_name` initializes the editable input, and the user may overwrite it. On failure/empty/invalid, the input starts empty with a visible "enter your display name" hint. For the Consumer role (no own field exists at HEAD) the same empty fail-closed prefill applies; admission remains TKT-410's separate fail-closed decision.
- **Hermetic fixtures (pinned).** `apps/web/src/app/session/display-name-carrier.spec.tsx` — top-level `it(...)` names exactly `session join carries the entered display name and renders the remote name`, `alias stays a uuid and the name is not derivable from it`, `invalid display names are refused fail closed`, `display name never reaches logs core nats or presence`, `session preview prefills the signed in users own display name`, `edited display name overrides the prefill on the wire`, `absent profile name fails closed without a random uuid name`. Markers: `AC410F_SESSION_NAME_TILE_OK`, `AC410F_ALIAS_OPAQUE_OK`, `AC410F_INVALID_REFUSED_OK`, `AC410F_NO_LEAK_OK`, `AC410F_SESSION_PREFILL_OK`, `AC410F_EDIT_OVERRIDE_OK`, `AC410F_PREFILL_FALLBACK_OK`. `apps/web/src/app/conference/display-name-carrier.spec.tsx` — top-level names exactly `conference join carries the entered display name and renders the remote name` and `conference preview prefills the signed in users own display name`; markers `AC410F_CONFERENCE_NAME_TILE_OK` and `AC410F_CONFERENCE_PREFILL_OK`. `apps/signal/tests/rtc_peer_discovery.rs` — one top-level test named exactly `rtc_display_name_carrier_in_closed_peer_payload`, asserting the closed two-field payload with a validated `display_name` per peer. Media-prefs fixtures: `apps/web/src/lib/rtc/media-prefs.spec.ts` — top-level names exactly `both room pages use the same storage key` and `storage carries only media booleans`, markers `AC410F_PREFS_KEY_PARITY_OK` and `AC410F_PREFS_NO_PII_OK`. `apps/web/src/app/session/media-prefs.spec.tsx` — top-level names exactly `preview toggle persists the exact boolean shape`, `preview rehydrates stored prefs on mount`, `absent or corrupt prefs fall back closed`, and `preview constraints reflect stored prefs`, markers `AC410F_PREFS_WRITE_OK`, `AC410F_PREFS_REHYDRATE_OK`, `AC410F_PREFS_FALLBACK_OK`, `AC410F_PREFS_CONSTRAINTS_OK`. `apps/web/src/app/session/room-media-prefs.spec.tsx` — top-level names exactly `room ui loads stored prefs at join`, `room toggle writes storage and updates track`, `rejoin reloads latest stored prefs`, `local tile matches applied track state`, and `absent track renders avatar fallback`, markers `AC410F_ROOM_REHYDRATE_OK`, `AC410F_ROOM_TOGGLE_OK`, `AC410F_REJOIN_RELOAD_OK`, `AC410F_TILE_TRACK_MATCH_OK`, `AC410F_AVATAR_FALLBACK_OK`. All use fake socket, fake profile read, fake emit, fake `getUserMedia`, fake tracks and a fake `sessionStorage`; no DB, port, credential or venue.
- **Media-prefs storage seam (pinned).** One exported constant `MEDIA_PREFS_KEY = 'csprng_rtc_media_prefs'` and one helper module `apps/web/src/lib/rtc/media-prefs.ts` exposing `readMediaPrefs()` / `writeMediaPrefs()` / `applyMediaPrefsToStream()`. The stored value is exactly `JSON.stringify({ muted: boolean, cameraOff: boolean })`; read validates that both keys are present and are strict booleans, with no extra keys, and any absent/corrupt/malformed value returns the fail-closed defaults `{ muted: false, cameraOff: false }`. The parse is wrapped in `try/catch` exactly like `provisional/api.ts:46-61`; SSR-safe (`typeof window === 'undefined'` → defaults). Nothing else is ever written to this key.
- **Preview application (pinned).** Both pages call `readMediaPrefs()` on mount before `requestPreview()`'s first `getUserMedia` call (`session:546`, `conference:586`), initialize `muted`/`cameraOff` from it, and set `track.enabled` on the returned preview stream's audio/video tracks accordingly. The local tile uses the same values (`conference:459-460`). Every toggle in either preview writes the full boolean shape via `writeMediaPrefs()`.
- **Room application (pinned).** On entering the room and at every (re)join/reconnect, both pages re-read `csprng_rtc_media_prefs` (not a stale mount-time component state) and apply the booleans to the **real send tracks** via `track.enabled` before/at join, and to the local tile's `muted`/`videoOff`. In-room toggles write back to the same key and update `track.enabled` immediately, so preview → room and room → preview stay consistent. Absent/corrupt storage in the room yields the same fail-closed defaults. When a camera send track is absent or disabled, the tile renders its **existing avatar fallback** — no camera-on state is fabricated and no placeholder video is invented.
- **Shell form (pinned).** Every Jest bar captures its whole output with `FORCE_COLOR=0 ... 2>&1`, fails closed on a nonzero command exit (`|| { printf '%s\n' "$out"; exit 1; }`), then `&&`-chains one decisive guard: `Test Suites: 1 passed, 1 total`, a `Tests:.*1 passed` regex, zero uppercase `FAIL` (`grep -cF`), and exactly one whitespace-indented fixture-emitted marker (`grep -cE '^[[:space:]]+<MARKER>$' = 1`) selected by a whitespace-free `--testNamePattern`. No `--verbose`-dependent `✓`, no bare `go test | grep`, no history scan, no skipped-only green. Rust bars capture `cargo test -p signal --test rtc_peer_discovery <name> -- --exact` output and grep the literal `test <name> ... ok`.

## Prerequisites

- **No live infrastructure.** All bars run in-process; no DSN, port 15432, pod, Tilt context, credential or service start is authorized.
- **Read-only consumed contracts.** TKT-410 and TKT-410a are `done`; their join/emit ordering, real-media path and five security blobs are byte-locked (AC7). No ADR is authored or flipped here; the `adr-review` gate is run read-only.
- **Not a dispatch authorization.** Status stays `draft`; all ACs stay unticked at cut. Draft pre-flight and dispatch remain later decisions.

## Plan

1. Implementer lands the web prefill + join/render slice and the Signal payload-builder slice in separate logical commits under `Refs: TKT-410f` with explicit pathspecs; no commit before its gates are green. The by-addition contract amendment is already recorded in this ticket at cut; no parent file is edited.
2. Implementer creates the three named fixtures and runs AC1–AC12 locally, pasting outputs into `## Verification`; testing agents re-run the scoped web and Signal suites with coverage.
3. QA gate (owner: testing + QA agents + team lead): run the scoped suites with coverage, scoped `npx tsc --noEmit` and `npx eslint` over the touched paths, then have `frontend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs --quiet` as the FINAL read-only gate.
4. Lead close-out (owner: `frontend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410f`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs, and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as lettered sibling `TKT-410f` (feature, P2) of the `done` TKT-410; `f` verified as the next free slot after 410a–410e; 410b/c/d/e recorded as unrelated siblings | The user wants a human-readable remote tile name, not a UUID, and a prefilled editable input — a distinct lane with its own close bar. P2 matches a user-visible correctness gap with no money or security consequence. Numeric 412/413/414 are free but the user explicitly wants a lettered sibling of 410. | Folding into TKT-410 rejected: it is `done` and its R3 payload is a landed closed contract; rewriting parent bytes would break traceability. Using numeric 412/413/414 rejected: the user wants a lettered sibling. Merging with 410a's media or 410e's Consumer carrier rejected: different lanes and close bars. |
| 2026-11-27 | **By-addition amendment of TKT-410 R3:** extend the closed `room:peers` payload from `{ room_id, peers: [{ alias }] }` to `{ room_id, peers: [{ alias, display_name }] }`; no parent byte rewritten | A remote tile needs the name on the wire; the alias is an opaque key and cannot safely carry it. TKT-410 is `done`, so the change must be an amendment recorded in this sibling's Requirements and Decision log, with a dated row naming the superseded pin (`TKT-410:25`). | Embedding the name in `alias` rejected: it would change identity/replay semantics and let a user-chosen value collide with a UUID key. A new `room:name` event rejected: a second event would duplicate membership ordering and risk drift. Adding names to TKT-207af's `room:state` rejected: that display-only count contract deliberately forbids peer identity data. Editing TKT-410's file rejected: append-only, parent is done. |
| 2026-11-27 | `alias` stays opaque, UUID-shaped and unchanged; `display_name` is a separate, bounded, validated, display-only field | The alias is TKT-410's identity/replay key and the local-alias filter depends on its byte stability. A separate field keeps identity independent of editable display text and makes a "name not derivable from alias" bar expressible. | Deriving a name from the alias rejected: it would show a UUID and couple identity to display. Reusing the alias as the tile label rejected: that is the defect. Sending the full profile object rejected: over-broad, and it would leak PII beyond the one display string. |
| 2026-11-27 | **Prefill from the signed-in user's own display name via pinned `ProviderProfile.display_name` / `getProviderProfile()`; field stays editable and the edited value wins** | Byte census: the auth session route returns only `subject`/`roles` (`api/auth/session/route.ts:166-175`); `fetchProviderPublic` is a provider-id-keyed public lookup and is the counterparty for a Consumer (`booking/api.ts:373-413`); `BookingListEntry.providerDisplayName` is assigned `row.provider_id` (`list-bookings.ts:218`), an id, not a name. The only field tied to the caller's own identity and already reachable in the browser is `ProviderProfile.display_name` (`provider-journey/api.ts:145-146`) via `providerApi.getProfile()` → `GET /provider/profile` (`:223-228`) through the same-origin bearer proxy (`:1-9,57-60`), re-exported at `:442` and used by the provider's own profile form (`profile-form.tsx:80-81,114,241-243`). No new field or endpoint is needed. | Random per-mount prefill rejected: it is the observed defect (`conference:362-371`). Hard-coded `Provider`/`Consumer` labels rejected: they are roles, not the signed-in user's name. Deriving from the opaque alias rejected: UUID, not a name. Sending the profile value without allowing edit rejected: the user ruling says "prefill", so the user's edited value is authoritative on the wire. Auth-session response rejected: no display-name field. Public provider-by-id lookup rejected: counterparty for Consumer, not own identity. Booking-list `providerDisplayName` rejected: it is an id. |
| 2026-11-27 | Fail-closed validation (`trim`-non-empty, ≤64 code points, no control chars, no `<`/`>`) and fail-closed prefill fallback (empty user-required field or clearly labeled generic fallback) | A bounded, validated string prevents oversized, control-character and markup-bearing values from reaching a tile; rendering as a React text child adds escaping. No own Consumer display-name field exists at HEAD, and a profile read can fail, so the empty/fallback path must be explicit and must never display a UUID as a name. | Accepting arbitrary strings rejected: injection/overflow surface. Silently substituting a UUID rejected: recreates the defect. Sending the raw profile value on read failure rejected: fabrication. |
| 2026-11-27 | Both room pages wired end-to-end; TKT-410 join/listener ordering and TKT-410a real-media path byte-locked; Consumer admission untouched | A name on only one page leaves half the participants labeled with a UUID. The parent's emit-before-caps ordering and the landed media path are byte-locked by review; this ticket adds fields, not sequencing. Consumer admission is a separate TKT-410/410e concern. | Single-page wiring rejected: incomplete user-visible fix. Reordering join/caps rejected: breaks a landed byte-locked contract. Un-blocking Consumer join here rejected: that would create an admission decision this ticket does not own. |
| 2026-11-27 | Display name never logged and never sent to Core/NATS/JetStream or a presence carrier; security surface hash-locked to the five TKT-410a AC14 files | The name is display-only PII-adjacent text; widening its reach adds an unnecessary data path. The five-file hash guard is the established byte-identity bar and is green at cut. | Sending it with presence for "convenience" rejected: new carrier and a Core contract change. Logging it on validation failure rejected: PII in logs. Touching any of the five security files rejected: byte-identity bar fails. |
| 2026-11-27 | All ACs hermetic with the pinned `FORCE_COLOR=0` capture-then-grep web bar hygiene and no live venue | The behavior is observable with fake socket, fake profile read and fake emit; a live venue would add flakiness without proving a new property. Marker literals contain no uppercase `FAIL` so the zero-`FAIL` guard is satisfiable. | Live Playwright loop rejected: venue gate and no additional property proven. `✓`-count bars rejected: the web toolchain cannot emit them, as TKT-410/410a pre-flight established. Bare `go test | grep` rejected: ungreenable and not decisive. |
| 2026-11-27 | **Mic/camera prefs persist in one namespaced `sessionStorage` key and are applied to preview constraints/tracks, truthfully rather than cosmetically** | Byte census: session preview owns `muted`/`cameraOff` state (`session:469-470`), toggles at `:960-961`, and requests `{ audio: true, video: true }` at `:546`; conference mirrors at `:377-378,1086-1087,586` and renders `muted`/`videoOff` on the local tile (`:454-461`). All reset to false each mount. `apps/web/src/lib/provisional/api.ts:44-70` already establishes the namespaced-key + validated-parse + `catch → null` pattern; reusing it avoids a new storage abstraction. One shared key with two strict booleans keeps the persistence surface minimal and prevents PII or identity from leaking into long-lived browser storage. | Component-local state only rejected: it is the observed reset defect. `localStorage` rejected: survives tab close, broader and riskier than the tab-scoped preference. Deriving prefs from the device list rejected: enumeration says nothing about user intent and would fabricate a state. Persisting display name/identity/tokens/device ids in the same key rejected: unnecessary PII and a token-theft surface. A separate key per page rejected: preview and room would drift. |
| 2026-11-27 | **Sharpening: the same prefs are loaded in the in-call room UI on every (re)join/reconnect, and in-room toggles write back** | The user ruled "then load the state in the room ui". A preview-only fix would leave the room untruthful: the real send tracks and the tile would keep mount defaults while storage says otherwise. Re-reading the key at join and at each reconnect, applying `track.enabled`, and writing back on in-room toggles makes the two directions consistent and survives a later preview change. Fail-closed defaults apply in the room too, and a missing track renders the existing avatar fallback instead of inventing a camera-on state. | Relying on component state captured at mount rejected: a later preview change or rejoin would be invisible. Preview-only `getUserMedia` constraints rejected: they do not touch real send tracks. Fabricating a camera-on tile when no track exists rejected: false UI state. Reading storage once at login rejected: misses mid-session changes. |

## Acceptance criteria

- [ ] **AC1 — Session room: the entered display name reaches the remote tile through `join` and `room:peers` (R1, R3, R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='session.*entered.*remote' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_SESSION_NAME_TILE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the session page's end-to-end name carrier.
- [ ] **AC2 — Conference room: the entered display name reaches the remote tile through `join` and `room:peers` (R1, R3, R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/display-name-carrier.spec.tsx' --testNamePattern='conference.*entered.*remote' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_CONFERENCE_NAME_TILE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: conference-page parity.
- [ ] **AC3 — Signal's closed `room:peers` payload carries `display_name` on every peer (R2).** Pass bar:
  ```
  out=$(cargo test -p signal --test rtc_peer_discovery rtc_display_name_carrier_in_closed_peer_payload -- --exact 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test rtc_display_name_carrier_in_closed_peer_payload ... ok' && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the amended closed payload builder; no venue.
- [ ] **AC4 — The alias stays a UUID and the display name is not derivable from it (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='alias.*not.*derivable' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_ALIAS_OPAQUE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: alias opacity.
- [ ] **AC5 — An invalid, overlong or control-character display name is refused fail-closed (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='invalid.*refused' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_INVALID_REFUSED_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the validation refusal; no raw invalid value on the wire.
- [ ] **AC6 — The display name reaches no log, Core, NATS/JetStream or presence carrier (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='never.*presence' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_NO_LEAK_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: display-only confinement.
- [ ] **AC7 — The five hash-locked security files are byte-identical to the parent close commit (R5).** Pass bar:
  ```
  for f in apps/web/src/app/api/rtc/join-ticket/route.ts apps/gateway/src/auth/auth.service.ts apps/core/internal/server/auth_grpc.go apps/core/internal/server/auth_grpc_join_ticket.go apps/signal/src/rtc/room_map.rs; do test "$(git hash-object "$f")" = "$(git rev-parse "78ec4f7d42de2b65d9c656a4090932e1b46d8ec5:$f")" || exit 1; done && echo OK
  ```
  → exit 0, output `OK`. Single outcome: 401 envelope, generic 401, `grpcAuthDenied`, signing secret name and tenant-room key untouched.
- [ ] **AC8 — The read-only doc-integrity gate reports no regression (R8).** Pass bar:
  ```
  out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REGRESSION=0' && echo OK
  ```
  → exit 0, output `OK`. Single outcome: documentation integrity.
- [ ] **AC9 — Session preview prefills the signed-in user's own display name from the pinned source (R6).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='session.*prefills.*own' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_SESSION_PREFILL_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: session prefill equals `ProviderProfile.display_name`.
- [ ] **AC10 — Conference preview prefills the signed-in user's own display name from the pinned source (R6).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/display-name-carrier.spec.tsx' --testNamePattern='conference.*prefills.*own' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_CONFERENCE_PREFILL_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: conference prefill parity.
- [ ] **AC11 — A user edit overrides the prefill and the edited value is the one carried on the wire (R6, R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='edited.*overrides.*prefill' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_EDIT_OVERRIDE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: edited-wins semantics.
- [ ] **AC12 — An absent or empty profile name fails closed and never shows a random UUID as a name (R7, R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/display-name-carrier.spec.tsx' --testNamePattern='absent.*fails.*random' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFILL_FALLBACK_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the fail-closed fallback.
- [ ] **AC13 — A preview toggle writes the exact boolean shape to `sessionStorage` (R9).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/media-prefs.spec.tsx' --testNamePattern='toggle.*exact.*boolean' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFS_WRITE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the persisted `{"muted":…,"cameraOff":…}` shape after one toggle.
- [ ] **AC14 — Stored prefs rehydrate on mount and override the default (R10).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/media-prefs.spec.tsx' --testNamePattern='rehydrates.*mount' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFS_REHYDRATE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: mount-time rehydration before the first permission request.
- [ ] **AC15 — Absent or corrupt storage falls back fail-closed (R9, R11).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/media-prefs.spec.tsx' --testNamePattern='absent.*corrupt' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFS_FALLBACK_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: `muted=false, cameraOff=false` on bad input.
- [ ] **AC16 — Preview constraints and tracks reflect the stored prefs (R10).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/media-prefs.spec.tsx' --testNamePattern='constraints.*stored' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFS_CONSTRAINTS_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: `track.enabled` matches the persisted booleans.
- [ ] **AC17 — Both room pages use the same namespaced storage key (R10).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='lib/rtc/media-prefs.spec.ts' --testNamePattern='both.*same.*key' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFS_KEY_PARITY_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: one shared key constant on both pages.
- [ ] **AC18 — The storage key carries only media booleans, no token or PII (R9).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='lib/rtc/media-prefs.spec.ts' --testNamePattern='only.*media.*booleans' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_PREFS_NO_PII_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: no token, identity, display name or device id in the stored value.
- [ ] **AC19 — TKT-410a's real-media modules stay byte-identical to their landing blob (R5).** Pass bar:
  ```
  for f in apps/web/src/lib/rtc/media-negotiation.ts apps/web/src/lib/rtc/device.ts apps/web/src/lib/rtc/transport.ts; do test "$(git hash-object "$f")" = "$(git rev-parse "8cbed06db73755f74152b932ae8f4d588f02e076:$f")" || exit 1; done && echo OK
  ```
  → exit 0, output `OK`. Single outcome: no drift in the landed media path; join/`room:peers` ordering is separately asserted by AC1/AC2's end-to-end fixtures.
- [ ] **AC20 — The room UI rehydrates prefs from `sessionStorage` at join (R11).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-media-prefs.spec.tsx' --testNamePattern='room.*loads.*at.*join' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_ROOM_REHYDRATE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: real send tracks receive the stored booleans before/at join.
- [ ] **AC21 — Toggling inside the room writes storage and updates the track (R11).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-media-prefs.spec.tsx' --testNamePattern='room.*writes.*updates.*track' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_ROOM_TOGGLE_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: room → storage → track consistency.
- [ ] **AC22 — A rejoin reloads the latest stored state (R11).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-media-prefs.spec.tsx' --testNamePattern='rejoin.*latest' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_REJOIN_RELOAD_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: a mid-session change is picked up on (re)join.
- [ ] **AC23 — The local tile's rendered state matches the applied track state (R11).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-media-prefs.spec.tsx' --testNamePattern='tile.*applied.*track' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_TILE_TRACK_MATCH_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: no cosmetic-only toggle.
- [ ] **AC24 — An absent or disabled camera track renders the existing avatar fallback (R11).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-media-prefs.spec.tsx' --testNamePattern='absent.*avatar.*fallback' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410F_AVATAR_FALLBACK_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: no fabricated camera-on state.

## Verification

Cut-time evidence (PM, 2026-11-27): every non-fixture bar below was executed verbatim from the repo root via `bash -c`; exits are exact. Implementer pastes post-implementation outputs at close.

```
AC1–AC6, AC9–AC18, AC20–AC24 → exit 1 each — absent named fixtures at cut by design (fail-closed anchor)
AC3 → exit 1 — named Rust test absent at cut by design
AC7 → exit 0, output OK — all five blob hashes equal their values at parent close 78ec4f7d4
AC19 → exit 0, output OK — the three real-media modules hash-match TKT-410a landing 8cbed06db
AC8 → exit 0, output OK — REGRESSION=0
Gate: node scripts/gate-ticket-uniqueness.mjs → PASS, 0 duplicates (lettered children excluded)
Gate: node scripts/gate-ticket-index-order.mjs → VIOLATIONS=0
Gate: node scripts/gate-ticket-required-sections.mjs → REGRESSION=0
Gate: node scripts/gate-ticket-scope-clarity.mjs --staged --quiet → PASS
Gate: node scripts/gate-session-stamp-order.mjs / --future.mjs → PASS
Gate: node scripts/gate-adr-review-integrity.mjs → PASS
```

The six fixture files are absent at cut, so AC1–AC6, AC9–AC18, AC20–AC24 and AC3 are necessarily RED — that is the fail-closed anchor, not a vacuous green. AC7 and AC19 are GREEN at cut because the pinned blobs are unchanged; both are byte-identity bars, not behavior bars. No bar greps git history for behavior, no bar relies on a `✓` line, and no bar uses a bare `go test | grep`. No AC is ticked at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Jest + Rust suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: scoped `tsc --noEmit` + `eslint` + `cargo clippy` | <exit 0, no findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410f)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410f-display-name-carrier.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |
| apps/web/src/app/session/[roomId]/page.tsx | pending | pending — prefill + join carrier + remote tile name |
| apps/web/src/app/conference/[roomId]/page.tsx | pending | pending — same wiring, byte-identical media path |
| apps/web/src/app/session/display-name-carrier.spec.tsx | pending | pending — session hermetic fixture (new) |
| apps/web/src/app/conference/display-name-carrier.spec.tsx | pending | pending — conference hermetic fixture (new) |
| apps/signal/src/rtc/signaling/peer_discovery.rs | pending | pending — `room:peers` payload builder only |
| apps/signal/src/rtc/signaling/endpoint.rs | pending | pending — paired `display_name` on `join`, alias handling unchanged |
| apps/signal/tests/rtc_peer_discovery.rs | pending | pending — closed-payload hermetic test (new case) |
| apps/web/src/lib/rtc/media-prefs.ts | pending | pending — shared namespaced key + validated read/write + track application (new) |
| apps/web/src/lib/rtc/media-prefs.spec.ts | pending | pending — key parity and no-PII fixtures (new) |
| apps/web/src/app/session/media-prefs.spec.tsx | pending | pending — preview persistence/rehydration fixtures (new) |
| apps/web/src/app/session/room-media-prefs.spec.tsx | pending | pending — room UI rehydrate/toggle/rejoin/fallback fixtures (new) |

## Risks / open questions

- **Closed-contract amendment:** TKT-410 R3 is landed and `done`; this ticket changes the payload by addition in a sibling. If a reviewer requires the amendment in the parent instead, stop and escalate — do not rewrite the parent's bytes.
- **Consumer display-name source absent:** no own-field exists for the Consumer at HEAD; R7's empty fail-closed prefill is intentional, and Consumer admission remains TKT-410/410e's separate decision. No mocked `consumer_id` or role label may be used to tick a prefill box.
- **Foreign worktree:** unrelated paths are dirty at cut; only this ticket file and its README row are staged by explicit pathspec, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, status flip, AC tick, or push is authorized by this cut.
