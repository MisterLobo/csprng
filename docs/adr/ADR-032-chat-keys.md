# ADR-032: Chat conversation keys — per-conversation epoch-key fan-out; double ratchet rejected for v1

- **Status:** draft
- **Tags:** crypto, security, architecture
- **Date:** 2026-10-06
- **Linked ticket:** `docs/tickets/TKT-224-adr026-l1-gaps-bundle.md` (tracking vehicle for this arc — not an implementation ticket; no implementation is authorised by this draft)
- **Author (DRI):** architect · **Acceptor:** user (pending — the review loop is explicitly not run in this slice: no reviewers summoned, no verdicts)

<!-- ADR STRUCTURE (user directive 2026-10-02, binding on new ADRs):
  - Purpose and Audience below are required and may not be omitted or merged.
  - Review loop: to be submitted to the reviewers the tags name only on explicit
    instruction; no agent sets `accepted`.
  - Decision log is append-only.
-->

## Purpose

Give v1 session chat a single, reviewable home for its conversation-key
decisions. Today those decisions exist only as requirements (R1–R15) and
rejected-construction records inside a design/spec doc
(`docs/architecture/chat-messaging.md` §8), which by its own scope note
(`chat-messaging.md:6`) carries no status and authorises nothing. This draft
proposes that content unchanged — per-conversation epoch-key fan-out, the
double ratchet rejected for v1 with falsifiable flip triggers, the bounded
rekey and fresh-randomness requirements, the MLS gate set, and the two-hierarchy
split with the parentage fork left open — so the review round can accept, amend,
or refuse each item. **Numbering note:** the source doc commissions this
hierarchy as "ADR-027" (`chat-messaging.md:1451`, and `ADR-027 decides` at
`chat-messaging.md:98`); that number is taken by ADR-027 B1 admin surface
separation, which decides no chat key matter. This draft is therefore cut as
ADR-032, and the source doc's stale pointer is a recorded follow-up (see
end of this ADR), fixed nowhere here.

## Audience

- **architect:** owns this ADR's framing and the Deferred items it carries into review.
- **security:** proposed acceptor for the crypto items (requirements R1–R15, the
  Shape A/B fork, R5b, R14, the §8.4 scope ruling) — the source doc names
  `security` as acceptor for the commissioned hierarchy ADR
  (`chat-messaging.md:1451`) and explicitly routes the threat-model scope ruling
  to `security` (`chat-messaging.md:1463`, `:1505`).
- **backend-lead (Go):** owns persistence/authority implications carried by
  reference (R13 atomicity with its negative test, wrap storage).
- **backend-lead (Rust):** owns the `chat` namespace relay posture carried by
  reference (relays, never decides).
- **frontend-dev:** owns client-side encryption under the carried requirements
  and the fail-closed posture (R12) as proposed.
- **database-lead:** owns wrap-table and constraint implications carried by
  reference (per-(member, device) wrap rows).
- **research-lead:** owns the license-registry rows and advisory facts in the
  MLS/ratchet landscape as carried by reference (`chat-messaging.md:1452`).

## Context

The source of every claim below is `docs/architecture/chat-messaging.md`
(lines cited as `chat-messaging.md:<line>`). The section disciplines this
draft inherits: §8 "states what the hierarchy must satisfy. It specifies no
AEAD, no KDF, no nonce generation, no ratchet"
(`chat-messaging.md:683`); construction choice is reserved to an ADR by
`crypto-layers.md:112` (`chat-messaging.md:683`).

- **Provenance of this draft.** A decision analysis folded into the source doc
  answered "no for v1" on adopting the Signal Double Ratchet, adding R11's
  bounded periodic rekey, new R15 (fresh client randomness per epoch), an R5b
  scope correction, a §8.4 threat-model section, a §8.5
  rejected-constructions record, and corrected cost arithmetic
  (`chat-messaging.md:8`). A security review returned the first draft
  **UNSAFE-AS-DRAFTED** — 5 Blocker, 13 High, 12 Medium, 5 Low — and §22 is the
  disposition of every finding (`chat-messaging.md:1598-1602`); twenty items
  were verified correct and not churned (`chat-messaging.md:1602`). This draft
  references that disposition; it does not repaste it.
- **Scale facts carried as stated:** v1 chat fan-out is bounded by the session,
  "≤8 participants" (S8, `chat-messaging.md:48`); per-message keys at the
  design target cost "~2,000 wrap rows/sec" (`chat-messaging.md:694`, quantified
  in §15.2); v1 conversations hold ~10³ messages (`chat-messaging.md:1500`).
- **Hard constraints carried as stated:** R7 — "the server NEVER requests or
  performs unwrap of L1 key material; no server-side unwrap endpoint ever
  exists; wrap happens client-side before storage" (ADR-001:118-120, via
  `chat-messaging.md:698`); R3 — no L2→L1 derivation
  (`chat-messaging.md:693`); session chat is already classified L1 and this is
  not revisitable here (`chat-messaging.md:31`).
- **Stale-pointer fact (reported, not fixed):** the source doc points the
  parentage decision at "ADR-027" in at least five places
  (`chat-messaging.md:98`, `:105`, `:742`, `:1451`, `:1473`). ADR-027 is "B1
  admin web surface separation" and decides no chat key matter. The pointer is
  stale; correcting the source doc is explicitly out of scope for this slice.

## Decision

All sub-decisions are **proposed in draft voice**: they restate what the source
doc requires or records, and none is in force until this ADR is accepted. Open
items are marked OPEN with the owner the source doc names.

### D1 — V1 uses per-conversation epoch keys fanned out per-(member, device) (proposed: R9 + R4)

This draft proposes the source doc's v1 position: "one epoch key fanned out
per-(member, device)" — `O(n)` wraps per epoch — "carrying the
R1/R2/R10/R11/R12/R14/R15 properties" (`chat-messaging.md:779`), with per-message
keys rejected at ~2,000 wrap rows/sec and forward secrecy "bounded and
documented rather than fine-grained" (R4, `chat-messaging.md:694`). The
terminology is proposed pinned as stated: v1 is **fan-out**, not pairwise key
agreement (`n(n−1)/2` keys) — "ADR-028 must not inherit the ambiguity" (L3,
`chat-messaging.md:1655`).

### D2 — Epoch triggers include a bounded periodic rekey (proposed: R11)

This draft proposes R11 as stated: membership mutation (add/remove member, add
device) is an epoch event **with a stated mutation authority**, **and** "a
bounded periodic rekey is also a trigger, independent of membership change,
and a maximum vulnerable message set — equivalently a maximum exposure
window — is a stated requirement" (`chat-messaging.md:702`). The stated basis
is carried: membership-only triggers leave the vulnerable set "unbounded in
time" in the normal stable-session case, and the in-repo precedent is
`webrtc-group.md:447-455` with its "Limits exposure window" justification
(`chat-messaging.md:702`; `webrtc-group.md:825`). The **interval**, the
**maximum**, and the **mechanism** are UNPINNED — proposed as inputs to this
ADR's review alongside the message-rate assumption R8 requires
(`chat-messaging.md:1472`, `:1698`). R12's fail-closed client posture and R13's
atomicity-with-negative-test are proposed carried alongside
(`chat-messaging.md:703-704`).

### D3 — Each epoch advance mixes fresh client randomness (proposed as a property: R15)

This draft proposes R15 as stated — "a property, not the construction": on every
epoch advance the new key must incorporate fresh client-generated randomness so
the advance is unpredictable to an attacker holding prior-epoch material, with
the four stated bounds, including that it is bounded break-in recovery (passive
observer only, per Double Ratchet spec §8.2) and gives no crypto-erasure of
redacted messages (`chat-messaging.md:706`). Whether the epoch-key provenance
chosen under the §8.2 fork already satisfies R15 is recorded as `verify` —
"the highest-leverage thing to specify" per the security slice, to be decided
with the fork, not after (`chat-messaging.md:1695`). So: property proposed,
satisfaction path OPEN.

### D4 — The Signal Double Ratchet is rejected for v1, with falsifiable flip triggers (proposed: §8.5 + §19 item 25)

This draft proposes the rejection as recorded in the source doc's
rejected-constructions table (`chat-messaging.md:810`): the ratchet's unique
property (break-in recovery) answers a device-compromise threat the carried
threat model places outside the confidentiality model (§8.4); the property is
available without the protocol via R15; and two deciding costs attach —
**7× ciphertext amplification on `messages`** at n=8 (a two-party construction
deployed per device-pair, on the hot durable table) and **collision with
§5.2's `after=` catch-up** (a `MAX_SKIP`-bounded protocol cannot deliver the
primitive that makes "the realtime plane is an optimization, not a dependency"
true), with corrected costing in §15.2.1 (`chat-messaging.md:1326-1349`). The
flip triggers are carried **by reference** (`chat-messaging.md:1496-1504`):
consider on (1) v2 persistent messaging shipping or (2) a substantiated
endpoint-compromise incident plus `security`'s explicit withdrawal of the
§8.4 exclusion; adopt only on (3) a licence-clean audited implementation that
also satisfies bounded catch-up re-establishment; otherwise (4) recorded waiver
plus explicit `security` sign-off. Cost alone is explicitly not a trigger
(`chat-messaging.md:1505`).

### D5 — MLS is the named v2 target with a consider/adopt gate set; not in v1 (proposed: §8.3)

This draft proposes the source doc's position: "v1 chat does not use MLS and
adopts no MLS library" (`chat-messaging.md:764`), because the
`webrtc-group.md:554` trigger (group size >50 peers) "describes a problem v1
does not have" at n≤8 (`chat-messaging.md:766`). The gate structure is carried
**by reference** (`chat-messaging.md:768-777`): *consider* on >50 active
members (condition 1) or measured rekey-cost breach (condition 3); *adopt*
only on condition 2 (published third-party audit **and** GREEN license
**and** verifiable provenance **and** registry row, plus a row per peer
dependency) — whose status is proposed carried as **NOT MET**
(`chat-messaging.md:777`); condition 4 requires a recorded waiver plus
explicit `security` sign-off. A Double Ratchet is explicitly not an
independent MLS fallback — "one blocker with two victims"
(`chat-messaging.md:781`).

### D6 — Session and persistent chat use two hierarchies; the session-key parentage fork is OPEN (proposed: §3.2 + §8.2)

This draft proposes the split as stated: shared storage model, delivery path,
and retention machinery, but **separate key hierarchies** — session keys
ephemeral and non-escrowed, persistent keys long-lived with client-wrapped
escrow — because sharing would widen the at-rest surface for no product gain
(`chat-messaging.md:113-120`); both-scopes-in-v1 is proposed rejected since v1
would then depend on a `draft` ADR (`chat-messaging.md:122-130). The session
conversation key's parentage is **OPEN**: Shape A (child of the client's L1
identity path — §3.1's row-3 hypothesis holds) versus Shape B (fresh
client-side secret enrolled via the membership authority — the hypothesis
fails and v1 gains a new construction), with different R2 bounds — Shape A
inherits the identity path's revocation story (itself tied to the open
ADR-026 §2 / TKT-181 identity-leg question), Shape B is bounded solely by
epoch advance (`chat-messaging.md:708-746`). R2 is proposed as unimplementable
until the shape is chosen (`chat-messaging.md:742`). Related OPEN items with
source-named owners: R5b single-member device-loss outcome — recommendation
stated (set `left_at`, a membership termination), decision owned by `security`
(`chat-messaging.md:696`, `:1480`); R14 sender-identity binding adoption, "the
highest-leverage item", owned by the hierarchy ADR with fallback consequences
stated (`chat-messaging.md:1451`, `:1479`); R5a total-loss unrecoverability
stance carried as proposed (`chat-messaging.md:695`).

### D7 — Threat model and review disposition carried by reference (proposed: §8.4 + §22)

This draft proposes carrying the adversaries table as stated: malicious
server **in** (R2's named threat, holding no keys per R7); malicious member
**in**; compromised endpoint **OUT of the confidentiality model, IN the
integrity/authorization model**; passive observer and B1 operator **in for
metadata**; unauthenticated outsider narrowly in (`chat-messaging.md:789-798`).
The challenge to the endpoint-compromise exclusion (plausibly likelier than a
malicious server in HIPAA-regulated telehealth) is carried as an OPEN scope
ruling owned by **`security`** — explicitly not a reason to adopt any
construction (`chat-messaging.md:800-802`, `:1505`). The UNSAFE-AS-DRAFTED
disposition (5 Blocker / 13 High / 12 Medium / 5 Low, every finding
dispositioned at `chat-messaging.md:1604-1681`, four partial acceptances with
disagreements recorded at `:1659-1668`) is carried **by reference, not by
paste**, as the instruction for this slice requires.

## Alternatives rejected

All rows restate the source doc's rejected-constructions and scope records; the
full reasoning lives at the cited lines.

| Rejected option | Why rejected (as the source doc states it) |
| --------------- | ------------------------------------------ |
| Signal Double Ratchet for v1 | §8.5 row 1: property available via R15 without the protocol; threat out of model; 7× `messages` cost; `after=` catch-up collision; no credible implementation at any tier (`chat-messaging.md:810`) |
| MLS in v1 | §8.3 in full: trigger describes a problem v1 lacks at n≤8; condition 2 NOT MET (`chat-messaging.md:764-777`) |
| Membership-only epoch triggers (no tick) | Withdrawn in-revision: stable-session vulnerable set unbounded in time — the common case (`chat-messaging.md:812`) |
| Naming a construction in the requirements (e.g. "Double Ratchet" in R15) | Would pre-empt this ADR and repeat the SEC2-2 class (`chat-messaging.md:813`) |
| Copying the media ratchet as a construction precedent | Property transfers, construction does not: `webrtc-group.md:463` has Temporal derive-and-**hold** `K_room_new` — a server-held key R7 forbids; chat advances are client-side with the server holding wrapped blobs only (`chat-messaging.md:814`) |
| One shared key hierarchy for session + persistent | Session chat would inherit an at-rest escrow surface for zero benefit (`chat-messaging.md:128`) |
| Both scopes in v1 | Persistent needs a long-lived hierarchy whose construction class is still failing review; v1 would ship on a `draft` ADR (`chat-messaging.md:126`) |

## Consequences

- If accepted as proposed, v1 session chat would carry per-conversation epoch
  keys with documented (bounded) forward secrecy, a mandatory rekey tick whose
  interval this review must pin, and a stated fresh-randomness property whose
  satisfaction path is verified against the chosen Shape.
- The media-ratchet construction would be fenced off from chat reuse by the R7
  distinction above — a future reader copying `webrtc-group.md` §6.5 for chat
  would violate this ADR, not honour a precedent.
- The Double Ratchet and MLS questions would be closed for v1 with named,
  falsifiable reopen conditions — no re-argument without new facts.
- Nothing here authorises implementation: the commissioned follow-ons (delivery
  plane, moderation/disclosure, search, L2-escrow, retention lifecycle) are
  routed by the source doc to their own ADRs/tickets
  (`chat-messaging.md:1451-1464`) and are unaffected by this draft's status.

## Deferred

| Item | Owner (source-named) | What it blocks | Trigger to revisit |
| ---- | -------------------- | -------------- | ------------------ |
| Shape A vs Shape B + R2 bound | `security` (acceptor); `architect` (framing) (`chat-messaging.md:1451`) | Any v1 chat key implementation; R2 stated unimplementable until chosen | This ADR's review round |
| Rekey interval + maximum vulnerable message set | This ADR's review (`security`), with R8's message-rate assumption as input (`chat-messaging.md:1472`) | Bounded-forward-secrecy claim | Review pins values; UNPINNED until then |
| R15 provenance (`verify` whether the chosen shape already mixes fresh randomness) | `security` via this ADR (`chat-messaging.md:1695`) | Whether R15 constrains or merely describes the construction | Shape decision |
| R5b single-member total device loss: remove vs leave active | `security` (`chat-messaging.md:696`) | Fan-out/wrap-target semantics | This ADR's review round |
| R14 client-authenticated sender identity: adopt or take the fallback | This ADR (`chat-messaging.md:1451`); fallback consequences for §13.1 stated | False-author path closure | This ADR's review round |
| §8.4 scope ruling (endpoint compromise in or out) | `security` (`chat-messaging.md:1463`, `:1505`) | Strength of R15's claim; nothing else (R7, §7 L1 ruling, §11.3 non-recall unaffected) | Explicit `security` ruling |
| MLS adopt-gates incl. peer-dep registry rows + S35 advisory | `security` (acceptor); `research-lead` (license rows) (`chat-messaging.md:1452`) | Any MLS adoption | Conditions 1–4 (`chat-messaging.md:1498-1503`) |
| R11 membership-mutation authority: who may add/remove | `security` + this ADR (`chat-messaging.md:702`, `:1478`) | Client-verifiable membership being a guarantee rather than a check | This ADR's review round |

## References

- `docs/architecture/chat-messaging.md` §8 (`:681-815`) — requirements, fork, MLS answer, threat model, rejections; §3 (`:86-130`) scope split; §15.2.1 (`:1326-1349`) corrected cost comparison; §18 (`:1445-1464`) commissioned artifacts and owners; §19 items 2–3, 9, 25–26 (`:1472-1505`) open items and ratchet flip triggers; §20 (`:1509-1567`) dependency/licensing landscape; §22 (`:1598-1699`) security-review disposition, carried by reference
- `docs/architecture/webrtc-group.md:554` — the >50-peer MLS trigger restated by §8.3; `:463`/`:296` — the Temporal-hold position distinguished in D6's rejected row
- `docs/adr/ADR-022-webrtc-sfu-signaling.md:157` — chat-shaped traffic loss acceptance underlying the delivery posture
- `docs/adr/ADR-001-e2ee-key-hierarchy.md:118-120` — the no-unwrap-endpoint rule behind R7

## Review record

No review rounds have run. The review loop is pending explicit instruction —
no reviewers summoned, no verdicts appended.

## Follow-up recorded for the review round (not fixed here)

The source doc's `ADR-027 decides` pointer (`chat-messaging.md:98`, also
`:105`, `:742`, `:1451`, `:1473`) is stale: ADR-027 is B1 admin surface
separation. Correcting `docs/architecture/chat-messaging.md` is explicitly out
of scope for this slice; the review round owns the fix.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Cut this ADR as a draft carrying `chat-messaging.md` §8/§3/§15.2.1/§19-item-25/§22-by-reference faithfully, numbered ADR-032, with Shape A/B, interval, R15 provenance, R5b, R14, and the §8.4 scope ruling recorded OPEN | Source doc is design/spec with no status; only an ADR can authorise the key decisions, and the stale ADR-027 pointer means the commissioned number is unusable — renumber, record, do not retcon the source (Refs: TKT-224) | Numbering this ADR-027 (collides with the accepted B1 ADR); pasting §22 findings inline (instruction: by reference); deciding the fork inline (would pre-empt `security` and repeat the SEC2-2 class) |
