<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207l — ADR-022b draft: join-ticket mint authority decision (confirm ADR-022 Core-mints vs move to signal)

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, security
- **Status:** open
- **Responsible agent:** architect (ADR author + review routing)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-20); architect (implementer/author, pending); security (reviewer, per ADR review loop); backend-lead (reviewer, structural); user (final acceptance — agent-gated: only the user sets `accepted`); backend-auth (consulted, pending — Core authz surface + the `G-SIGNAL-AUTH-PROVENANCE` bound; NOT a verdict giver); testing (n/a — design artifact); QA (pending); closer (pending)
- **Created:** 2026-10-20 (lettered into the TKT-207 family per user direction; grew out of the same-day-freed precursor family's re-cut direction — see the [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`)
- **Linked sessions:** `docs/sessions/2026-10-20.md`; `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022](../adr/ADR-022-webrtc-sfu-signaling.md) — `accepted` 2026-09-25 (`ADR-022:3`) — is the **governing authority** this ADR amends: ADR-022b supersedes the `ADR-022:145-151` auth block **by reference**, so nothing may be decided here that contradicts the accepted ADR-022 text without naming the supersession. **No OPEN ticket gates this ticket** — it is design-only, and the dev-flow fix (207i/j/k) deliberately runs under the recorded MVP/test-vector posture rather than behind this ADR. The parent [TKT-207](TKT-207-live-session-connect.md) is a roll-up, not a gate.

## Goal

An [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) — the file name is fixed by the lettered-sibling rule (`docs/adr/README.md:3`), NOT by "the next free number" — is drafted to a `reviewed` state that **decides** the join-ticket mint authority — the one true open dispute in the ticket plane — and records the consumption posture that follows from the outcome:

- **Candidate A — confirm ADR-022's accepted posture** (`ADR-022:145-151`: Core mints, signal verifies locally): production issuance gets its designed implementation (an `IssueSessionTicket`-class RPC + a gateway route that verifies the caller's Core JWT), and signal's dev `/mint` stays what it already is — the dev/test venue substrate only. **The gateway half of Candidate A is a BUILD THAT DOES NOT EXIST:** there is no core-JWT verification middleware anywhere under `apps/gateway/src` (evidence in the Background), so Candidate A carries an unowned build, not a re-use of an existing one.
- **Candidate B — move mint authority to the signal runtime**, mirroring [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D2's move for TURN minting, with mint-time caller authorization designed in the ADR.

The accepted posture on paper (Candidate A) and the implementation reality (only signal's dev JOIN-ticket mint exists) have drifted apart; the ADR resolves the drift with ONE decided answer plus the dev/prod posture split ([TKT-170]'s provenance split extended), so production join traffic has a design owner and the dev flow's status is explicit either way.

## Background / context

Exactly one question in the ticket plane is genuinely undecided, and the ADR must own it with evidence. The accepted posture on paper — ADR-022:145-151 ("authorize at mint", Core signing, signal verifying locally) — stands while contradicting implementation reality: no Core/gateway mint path exists (`rg 'JoinTicket|IssueTicket|join_ticket' apps/core apps/gateway` → zero at HEAD), the only **JOIN-ticket** minter is signal's dev-gated on-demand `GET /mint` (`apps/signal/src/initializers/initialize_socketio.rs:8-59`, route registered at `:122`, `CSPRNG_DEV_ISSUER=1`), and the user's reported bug ran through exactly that substrate. ("The only minter" as such would be FALSE of the tree: signal ALSO mints TURN credentials in-process — `apps/signal/src/rtc/signaling/turn_mint.rs` `TurnMinter`, wired at `apps/signal/src/rtc/signaling/endpoint.rs:57,75,908` — which is ADR-022a D2's own pattern.) Meanwhile [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D2 already moved TURN minting in-process to the signal runtime, and [TKT-170]'s provenance decision (MVP ships auth shape with test-vector contents; contents gate prod) gives the MVP/prod split precedent this ADR extends, not re-decides. The design question, then: **confirm the Core-mints posture (build its issuance slice) or move mint authority to signal** — with the dev/prod posture split recorded so the dev fix (207i/j/k) never masquerades as a production claim.

**The gateway has NO core-JWT verification middleware, and no phrasing here may imply otherwise.** `apps/gateway/src/tenant-journey/jwt-hook.ts:6-9` says verbatim that "no gateway auth pattern exists yet — there is no JWT middleware, guard, or session reader anywhere under `apps/gateway/src`"; `:40-42` says "the token is only forwarded, never trusted for authorization"; `rg -n 'jsonwebtoken|jose|jwt-decode' apps/gateway/src apps/gateway/package.json` exits 1 (no JWT library is even a dependency). The three middlewares the gateway DOES have are `SubdomainMiddleware`, `TenantContextMiddleware` and `OracleDeprecationMiddleware` — none verifies a JWT. The gateway's **error envelope DOES exist** (`apps/gateway/src/discovery/dto.ts`, `toEnvelope`); its **auth middlewares DO NOT**. Any candidate that routes a join-ticket mint through the gateway therefore depends on a NEW verification middleware that no ticket owns today.

Open items the ADR MUST pin (do not invent silently — measured 2026-10-22: `rg -in 'jwks' apps/gateway/src apps/core` exits 1, so **no HTTP JWKS route and no JWKS-serving endpoint exist in the gateway or in Core**; signal's `jwks` hits are an in-process cache, not a server — `apps/signal/src/rtc/signaling/auth.rs:101` (`jwks_cache: Mutex<Vec<(String, u64, String)>>`) and `:385` (`seed_test_jwks`, a test seam); Core's `mint.go` is HS256 `phase1-hs256` with kid/Keys dispatch; and **no introspect/authorize-class RPC exists for another service to call** — `proto/csprng/auth/v1/auth.proto:42` `AuthService` exposes exactly `ExchangeAssertion`, `RevokeToken`, `MintBootstrapCredential`, `FetchWrappedKeys`, `StoreWrappedKeys`, `ReadCallerIdentity`, none of which is an introspection or an authorization RPC): **(1) who signs the join ticket; (2) what authorizes the caller at mint time.** Note also that Core DOES already validate a presented Core JWT on `FetchWrappedKeys` / `StoreWrappedKeys` — **each RPC cited at its own location**: `FetchWrappedKeys` at `apps/core/internal/server/auth_grpc.go:395` (the bearer is validated by `authz.ValidateClaims` at `:406`, and the tenant is read from the JWT's claims at `:417`, never from the request), and `StoreWrappedKeys` at `apps/core/internal/server/auth_grpc.go:649` (its Core-JWT claim validation at `:697`, the same validation shape inside the store surface's two-leg credential discrimination) — so B1's "new narrow Core authz surface" is a new **surface**, not a new **capability**. The candidate space, with user-proposed refinements recorded:

- **Candidate A — Core mints (confirm ADR-022's posture `ADR-022:145-151`):** the client presents its Core JWT to a gateway route behind a **NEW** core-JWT verification middleware (none exists at HEAD — the gateway's auth middlewares are absent, per the paragraph above; that build is a child ticket cut after acceptance, NOT this ticket's work); a Core `IssueSessionTicket`-class RPC mints with a Core key; signal verifies locally. *Key-transport consequence: signal must learn Core's ticket key (symmetric shared secret, or an asymmetric key + JWKS endpoint that does not exist at HEAD).*
- **Candidate B — signal mints (move the authority, mirroring ADR-022a's D2 pattern signal already follows for room lifecycle + TURN minting). The caller-authorization half splits into the sub-variants below:**
  - **B1 (user proposal 2026-10-20: "signal could still be the ticket-mint authority, just asks core for authz before proceeding"):** the client presents its Core JWT on the mint request; signal forwards it to Core as opaque authz evidence (validate session / tenant standing → yes/no + validated principal); on acceptance signal signs the ticket with its OWN in-process key — no shared ticket key, no ticket route on Core. *Design teeth: authz freshness per mint vs session-cached/TTL-window (revocation must fit the recorded `G-SIGNAL-AUTH-PROVENANCE` bound); one round-trip added to the re-auth path (latency budget inside reconnect); a new narrow Core authz surface — a new SURFACE on a capability Core already has, per the paragraph above; the JWT transits signal transiently and is never logged/persisted (D2).*
  - **B2 — proof-token at issuance (gateway-as-KDC shape, no live hop at mint):** the gateway validates a Core JWT (which today it cannot — the verification middleware is a build, not a re-use) and issues a purpose-bound, seconds-TTL, single-mint proof token that signal verifies offline with the proof key; authz freshness = the proof TTL, revocation aligned to the recorded bound.
- **(d) dev-only-forever posture** (prod deferred explicitly) — recorded as the fallback if no candidate survives evidence review.

## Scope

- In scope:
  - Draft [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) — **the file name is PINNED by this ticket** and is fixed by the **lettered-sibling rule** (`docs/adr/README.md:3`: "Verdict-level amendments to an accepted ADR take a lettered suffix under the parent number — `ADR-NNNa-<short-topic>.md`, then `b`, `c` in chronological order"). ADR-022 is `accepted` (`ADR-022:3`) and ADR-022a exists, so this amendment is `ADR-022b`; precedent ADR-018a/ADR-018b and ADR-022a. **It is NOT "the next free ADR number"** — that phrase is FALSE of the tree (the next free numeric slot is ADR-039: 037 is claimed by the `draft` ticket [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md) and 038 exists), and taking a fresh number is not the rule that applies to a verdict-level amendment of an accepted ADR. `ADR-022b` is free at the current tree (`ls docs/adr/ADR-022b*` → no such file). Contents: the lines of supersession (ADR-022:145-151 Core-mints → the decided authority), the dev-MVP posture (signal's on-demand dev mint = the TKT-170 test-vector contents class; identity-free `dev-peer` claims accepted; production traffic never claimed until this ADR's prod shape exists), the prod key-material direction, and the mint-time caller authorization decision.
  - Review loop per house rules: the **reviewer set is `security` + `backend-lead`** — both NON-AUTHOR. The author is `architect` (the ticket's `Responsible agent` and the ADR's `Author`), and `docs/tickets/README.md:11` requires a "non-author acceptor for every normative value/pin/claim (**author is never acceptor**)" while `docs/adr/README.md:9` says "The authoring agent may not be the sole reviewer of its own ADR". Precedent `docs/adr/ADR-038-vertical-policy-subject.md:9` resolves exactly this case (the author IS the architect): the architect issues **no verdict**, and that side is carried by `backend-lead`'s structural review plus the user's acceptance; precedent `docs/adr/ADR-022a-rtc-control-plane.md:10` names "**Reviewers:** backend-lead, security", with the architect's row in `## Review record` being a **submission** row (`:116`), not a verdict. So: address every requested change immediately and resubmit until BOTH `security` and `backend-lead` return ACCEPT; record both dated verdicts; promote the ADR to `reviewed`. `backend-auth` is **consulted** on the Core authz surface and the `G-SIGNAL-AUTH-PROVENANCE` bound — consulted is NOT a verdict, and `backend-auth` gives no ACCEPT row.
- Out of scope / non-goals:
  - Implementation code (207i/j/k carry the dev-flow fix and run regardless; this ADR gates PRODUCTION posture claims, not the dev fix — explicit decision below).
  - Setting the ADR to `accepted` (user-gated; the ticket closes at `reviewed` + recorded verdicts, then the user decides).
  - The TKT-170 provenance values themselves (consume rows, don't re-record).
  - **Every BUILD the decided outcome implies** — the Core `IssueSessionTicket`-class RPC, the gateway core-JWT verification middleware, the Core authz surface, the prod key-material delivery, and the `G-SIGNAL-AUTH-PROVENANCE` numeric bounds. This ticket decides the mechanism and the posture for each; the build of each is a **child ticket cut AFTER the user accepts ADR-022b** (named as the handoff in `## Risks`).
- Boundary statements — **for every interface this ticket CONSUMES, which half is this ticket's work (house rule `docs/house-rules.md:26`; the driver must be owned, or the interface goes unbuilt under green ACs — the TKT-207c media-plane failure)**:
  - **The Core `IssueSessionTicket`-class RPC (Candidate A's issuance path):** THIS TICKET drives the DECISION only — whether the RPC exists, what it mints, and its claim shape. The BUILD (the proto, the Core handler, its client and the route that calls it) belongs to a child ticket cut after acceptance; this ticket writes no proto, no Go and no Rust.
  - **The gateway's core-JWT verification middleware:** THIS TICKET drives the DECISION only — the ADR records that the middleware DOES NOT EXIST at HEAD (no JWT middleware, guard or session reader under `apps/gateway/src`; the gateway's error envelope exists, its auth middlewares do not) and states whether the chosen candidate requires it. The BUILD is an **unowned build** and a child ticket cut after acceptance; this ticket neither adds it nor claims it exists.
  - **The Core authz surface under Candidate B1:** THIS TICKET drives the DECISION only — whether a mint-time authz hop to Core exists and what it asks for. The BUILD (a new RPC, its server implementation, signal's client) is a child ticket cut after acceptance. The ADR records that this would be a new **surface**, not a new **capability** — Core already validates a presented Core JWT on `FetchWrappedKeys` / `StoreWrappedKeys`.
  - **The `G-SIGNAL-AUTH-PROVENANCE` bound:** THIS TICKET drives the DECISION only — the ADR states how the chosen candidate's freshness and revocation posture sits against the bound. The BOUND'S NUMERIC VALUES are owned by `backend-auth` (consulted on this ticket, NOT a verdict giver) and are set on that gate; this ticket sets and changes no numeric bound.
  - **The prod key-material direction:** THIS TICKET drives the DECISION only — the ADR decides the custody and the transport of the ticket-signing key. The BUILD (key issuance, distribution, rotation, and — if the ADR picks asymmetric + JWKS — the JWKS endpoint, which does not exist at HEAD) is a child ticket cut after acceptance.
  - **This ticket's own file boundary:** this ticket edits only `docs/adr/ADR-022b-join-ticket-mint-authority.md` (new file) + its own ticket file; the ADR index row is a project-manager handoff (ADR-022a Deferred row 5 precedent); it does NOT edit ADR-022/ADR-022a text (append-and-supersede discipline lives in the new ADR).

## Implementation details

- **ADR file name (pinned):** `docs/adr/ADR-022b-join-ticket-mint-authority.md`. The name is fixed by the **lettered-sibling rule** (`docs/adr/README.md:3`) because ADR-022 is `accepted` (`ADR-022:3`) and ADR-022a already exists — `b` follows `a` chronologically. Precedent: ADR-018a / ADR-018b and ADR-022a. It is **NOT** "the next free ADR number": the next free numeric slot is ADR-039 (037 is claimed by the `draft` ticket [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md); 038 exists), and taking a fresh number is not the rule that governs a verdict-level amendment of an accepted ADR. `ADR-022b` is free at the current tree.
- **Structure (pinned):** the **`docs/adr/TEMPLATE.md` spine**, NOT ADR-022's shape. The sections are `## Purpose`, `## Audience`, `## Context`, `## Decision`, `## Alternatives rejected`, `## Consequences`, `## Deferred`, `## References`, `## Review record`, `## Decision log (append-only)` (`docs/adr/TEMPLATE.md:25-73`). ADR-022's own headings (`Acceptance record` / `Audience` / `Purpose` / `Decisions (with reasoning)` / `Tools, Libraries, and SDKs` / `Alternatives Rejected (summary)` / `Consequences` / `Deferred` / `References`) are **not** the spine: ADR-022 has no `## Context`, no `## Review record` and no `## Decision log`, and its acceptance table (`ADR-022:14`) carries the columns `Reviewer | Verdict | Basis` with **no Date column** — so the dated verdict rows AC4 and AC5 count cannot exist in that shape. The sibling precedent is ADR-022a, which follows the TEMPLATE spine exactly (`docs/adr/ADR-022a-rtc-control-plane.md:12-123`).
- **Status-line shape (pinned):** the ADR's `Status` header line is exactly `- **Status:** <state>` with `<state>` ∈ {`draft`, `reviewed`} — **no backticks and no parenthetical** (the `docs/adr/TEMPLATE.md:3` shape, and ADR-022a's own shape at `:3`). The promotion date and the verdict summary live in `## Review record`, never in the status line. Pinned so AC2 / AC9 / AC10's bars are mechanical and cannot be satisfied by a decorated status line.
- **Review-record shape (pinned):** `## Review record` carries the TEMPLATE's four columns — `Date | Reviewer | Verdict | Items raised / disposition` — and one row per review round. The author's row is `| YYYY-MM-DD | architect (author) | Draft cut submitted | … |` — a **submission** row, never a verdict (`docs/adr/README.md:9`; ADR-022a's row at `:116`). The two verdict rows are `| YYYY-MM-DD | security | ACCEPT | … |` and `| YYYY-MM-DD | backend-lead | ACCEPT | … |` — both non-author, **exactly two** ACCEPT rows. **The three rows AC4, AC5 and AC6 count are read out of the `## Review record` SECTION** (an `awk` section extract, the same shape AC11's bar already uses), so an `ACCEPT` row written in the ADR's `## Decision log` cannot satisfy any of them.
- **Supersession citation format (pinned):** the ADR's supersession statements cite the superseded lines by **exact line number** — the literal token `ADR-022:145` and/or `ADR-022:147` (ADR-022's normative auth block: `:145` the ticket's binding, `:147` "Verify locally, authorize at mint.", `:151` the credential-provenance bullet) — never a paraphrase, never "the Core-mints line".
- **Numbered sub-decision shape (pinned):** `**D1 — …**` (ADR-022a's shape, `docs/adr/ADR-022a-rtc-control-plane.md:52-60`) or `### D1 — …` (ADR-022's shape) — either is accepted, and AC11's bar accepts both. The mint-authority decision is one numbered sub-decision; the key-material direction is its OWN numbered sub-decision, never a clause buried inside another one.
- **Prod key-material direction (pinned):** decided as its own numbered sub-decision **inside the ADR's `## Decision` section**, and that sub-decision's own line MUST contain the token `key` — the token is pinned by this ticket so AC11's bar is mechanical and the decision is findable by a reader. The sub-decision states: who holds the ticket-signing key, how it reaches the verifying side (symmetric shared secret / asymmetric key + a JWKS endpoint / the signal runtime's own in-process key), and — if the direction is asymmetric — that the JWKS endpoint does not exist at HEAD and must be built. **What AC11's bar verifies, and what it does not:** the bar counts the numbered sub-decision lines **inside `## Decision`** that NAME the key (`key` / `keys` / `JWKS` as a standalone token, case-insensitive) and requires at least one — it is a **findability** bar, not a content bar. The CONTENT contract above (custody + transport stated) is the review lanes' check on the ADR's text, not a grep's; the bar and the contract are both pinned here so the AC and the details agree.
- **Open-question resolution discipline (pinned):** the caller-authorization shape is DECIDED in the ADR with alternatives+reasoning recorded per candidate above; if evidence is insufficient, the ADR records `verify` items with sources, and `charged` posture stays: production join traffic requires this ADR accepted, and 207i-207k's work stays venue/dev/test posture until then.
- **Dev/prod split (pinned):** explicitly adopt TKT-170's MVP/prov split for the ticket plane: MVP/dev venues may run the signal dev mint (test-vector class, `CSPRNG_DEV_ISSUER`-gated); any prod composition requires this amendment `accepted` plus the auth-at-mint shape implemented — the trigger tracks provenance, not time. **Where the two sentences live (pinned, so AC7 and AC8 are mechanical):** BOTH are stated in the ADR's `## Decision` section — not in `## Context`, `## Purpose`, `## Consequences` or `## Deferred`. The **posture sentence** names, in ONE line, (i) the dev/test-vector **subject** — the tokens `dev`, `test-vector` / `test vector`, or `venue`; (ii) the **prod class** — `prod` OR `production` (**both** vocabularies count: the sibling precedent ADR-022a writes `prod`, this ticket writes `production`); and (iii) a **gate marker** — one of `never`, `not`, `no`, `separate`, `until`, `require` / `requires`, `only`, `gated`, `accepted`, `pending`, `blocked`. The bare substring `production` alone does **not** satisfy it (a dev/test subject and a gate marker are both required on the same line), and `reproduction` does not match the prod class at all. The **trigger sentence** names `accepted` together with `auth` or `mint` on the same line.
- **Consumed-interface boundaries (pinned):** the five boundary statements in `## Scope` are BINDING on the ADR's content. The ADR decides the **mechanism/posture** for each consumed interface and must not claim that any of them is built.
- **Gate class (pinned):** this is a **docs-only** slice — it changes no Go package and no Rust crate, so `go test ./…` and `go vet ./…` are **not** this ticket's bars and no coverage target applies. The gate that applies is the doc-integrity gate (`node scripts/gate-doc-integrity.mjs --quiet` → exit 0 with `REGRESSION=0`), owned by `devops-qa` as the **FINAL** gate; the corpus gates that must also exit 0 are `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-ticket-scope-clarity.mjs`, `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs`. (Precedent: TKT-285's Plan step 7, the same docs/ADR class.)

## Plan

1. **Fix the name and read the sources.** The ADR's file name is `docs/adr/ADR-022b-join-ticket-mint-authority.md` by the **lettered-sibling rule** (`docs/adr/README.md:3`) — NOT "the next free number". Read ADR-022:143-151 (the normative auth block: `:145` the ticket's binding, `:147` "Verify locally, authorize at mint.", `:151` the credential-provenance bullet), ADR-022a's spine (`:12-123`) and its review record (`:112-121`), the `docs/adr/TEMPLATE.md` spine, and TKT-170's provenance rows.
2. **Draft ADR-022b** at the pinned path, on the TEMPLATE spine, with the pinned status-line shape, the pinned review-record shape, the exact supersession citations, the five consumed-interface boundary statements, the own numbered key-material sub-decision, and the dev/prod split — with the posture sentence and the `accepted` + auth-at-mint trigger sentence both stated in the ADR's `## Decision` section (the pinned home that makes AC7 and AC8 mechanical).
3. **Review loop** — submit to `security` + `backend-lead` (both non-author; the author may not be the sole reviewer). The `architect` row in `## Review record` is the **submission** row. Address every requested change immediately and resubmit until **both** return ACCEPT; each verdict row is dated and names its items and their disposition.
4. **Promote the ADR to `reviewed`** with the two dated ACCEPT rows recorded, and record the post-acceptance build handoff named in `## Risks` — the child tickets are cut **after** the user's `accepted` decision, not by this ticket. Prompt the user for `accepted`; no agent sets it (`docs/adr/README.md:13`). The ADR index row for `ADR-022b` is a project-manager handoff (ADR-022a Deferred row 5 precedent) and is **not** this ticket's edit.
5. QA gate (owner: testing + QA agents): this is a **docs-only** slice — it changes no Go package and no Rust crate, so there is no test suite and no static-analysis target; `go test ./…` / `go vet ./…` are **not** this ticket's bars and no coverage target applies. The gate that applies is the **doc-integrity gate**: `node scripts/gate-doc-integrity.mjs --quiet` must exit `0` with `REGRESSION=0`; it is the **final** gate and its owner is `devops-qa` (it is run by that lane, not by this slice — see `## Audit`). The corpus gates that must also exit `0` are `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-ticket-scope-clarity.mjs`, `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs`. The QA lane ALSO re-runs every AC pass bar in `## Acceptance criteria` verbatim on the post-change tree and grades the implementation details on the A+…F scale with **B− as the floor**, recording the grade with its per-criterion evidence in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Cut as TKT-207l (design-only): ADR-022b DECIDES join-ticket mint authority — confirm ADR-022's Core-mints posture `:145-151` (production issuance slice then cut under that outcome) vs move mint authority to the signal runtime (mirroring ADR-022a D2). The dev-flow fix (i/j/k) is intentionally NOT gated behind this ADR** | The accepted posture and the built reality have drifted (no Core mint path exists; signal's dev mint is the venue's load-bearing substrate), and only an `accepted` ADR change can authorize a different production posture (house rules: implementation tickets unlock on accepted ADRs). The dev fix runs under the recorded MVP/test-vector posture (TKT-170 split) and fixes the reported user-facing bug without deciding anything. _Provenance note: this ticket first grew out of a precursor family whose closure was mis-attributed to a user "ruling" — the user clarified they described the current impl, not the target architecture; the ticket was reshaped (before any commit) into the neutral decision above._ | Assume the accepted ADR and cut a Core-mint implementation child now (rejected: the posture's own drift unexamined is exactly how unowned dev-only surfaces keep growing; decide first for one ADR/nth cycle's cost) / Amend ADR-022 in place (rejected: accepted ADR texts are not silently edited; supersession via a new ADR is the established pattern, cf. ADR-022a superseding D6/D7) / Gate the dev fix behind this ADR (rejected: blocks a P1 user-reported bug behind a design review for no security gain — the dev posture is already the recorded MVP state) |
| 2026-10-20 | **Candidate space finalized for the ADR review: A (Core mints, signal verifies — ADR-022's posture, key-transport consequence named), B1 (signal mints + live Core authz per mint — the user's 2026-10-20 refinement, JWT as opaque evidence to Core), B2 (signal mints + gateway-issued offline-verifiable proof token), fallback (dev-only-forever).** The user's flow-end discussion produced B1 explicitly: signal stays the signing authority with its own in-process key (mint and consumption in one process, the ADR-022a D2 pattern), while Core remains the identity/authorization authority consulted at mint — resolving A's shared-key/JWKS problem without dropping Core's authority over who may mint. | Recorded as the ADR review's candidate set so the deciding lanes (security/architect/backend-lead) weigh the real space instead of rediscovering variants mid-review. B1's teeth (freshness-vs-revocation bound, reconnect latency budget, new Core surface, JWT-transit hygiene) are stated so the ADR's evidence work targets them directly. | Recording only A and B without the authorization sub-variants (rejected: B's defining question IS the authz mechanism; collapsing it hides the decision the ADR exists to make) |
| 2026-10-22 | **Pre-flight pass 1 returned HOLD on BOTH read-only lanes; the implementation-detail grade was C+ (below the B− floor). Ten numbered blockers (R1–R10) were returned; the fix set recorded in the rows below is the WHOLE of the response, and the promotion `draft` → `open` rides in the same commit as the fixes.** | A structurally complete ticket can still be un-dispatchable: the grade, not the presence of the section, is the floor (`docs/house-rules.md` → "Ticket clarity on impl details and scope"). C+ is below B−, so no implementer lane could be dispatched against this draft. Every blocker was re-verified by the Supervisor with an executed command before being settled, so the rulings are applied as stated and are not re-litigated here. | Dispatching the implementer against the draft anyway (rejected: the pre-flight is a gate, and a lane that starts on a ticket whose bars are vacuous produces exactly the unowned-driver failure the scope rule exists to prevent) / Fixing the blockers in a separate commit after the promotion (rejected: the promotion procedure requires the fix set and the promotion to land TOGETHER — a promoted-but-unfixed ticket is dispatchable and wrong) |
| 2026-10-22 | **R1 — Candidate A's premise is FALSE of the tree and is restated: the issuance path requires a NEW gateway core-JWT verification middleware (an unowned build), NOT "the existing core-JWT middleware". The Risks line is corrected too: the gateway's ERROR ENVELOPE exists (`apps/gateway/src/discovery/dto.ts`, `toEnvelope`); its AUTH MIDDLEWARES do not.** | `apps/gateway/src/tenant-journey/jwt-hook.ts:6-9` says verbatim that "no gateway auth pattern exists yet — there is no JWT middleware, guard, or session reader anywhere under `apps/gateway/src`"; `:40-42` says "the token is only forwarded, never trusted for authorization"; `rg -n 'jsonwebtoken\|jose\|jwt-decode' apps/gateway/src apps/gateway/package.json` exits 1. The three middlewares that DO exist — `SubdomainMiddleware`, `TenantContextMiddleware`, `OracleDeprecationMiddleware` — verify no JWT. A candidate that rests on a middleware which does not exist sends the implementer looking for one. | Leaving the premise as written (rejected: it is false, and the false half is the half that decides Candidate A's cost) / Dropping Candidate A (rejected: ADR-022's accepted posture is on paper and this ADR's job is to decide, not to pre-decide by omission) / Folding the middleware build into this ticket's Scope (rejected: this ticket is docs-only — the build is a child ticket cut after acceptance, named as the handoff in `## Risks`) |
| 2026-10-22 | **R2 — The review loop's reviewer set is `security` + `backend-lead`, BOTH non-author. The `architect` row in the ADR's `## Review record` is the SUBMISSION row, never a verdict. `backend-auth` is added to `Agents (lifecycle)` as a CONSULTED party (owner of the Core authz surface and of the `G-SIGNAL-AUTH-PROVENANCE` bound) and gives NO verdict.** | The ADR's author is `architect` — the ticket's `Responsible agent` and the ADR's `Author`. `docs/tickets/README.md:11` requires a "non-author acceptor for every normative value/pin/claim (author is never acceptor)"; `docs/adr/README.md:9` says the authoring agent may not be the sole reviewer of its own ADR. Precedent `docs/adr/ADR-038-vertical-policy-subject.md:9` resolves exactly this case (the author IS the architect): the architect issues no verdict and that side is carried by `backend-lead`'s structural review plus the user's acceptance; precedent `docs/adr/ADR-022a-rtc-control-plane.md:10` names "Reviewers: backend-lead, security", with the architect's row at `:116` a submission row. No ADR under `docs/adr/` lists architect as a reviewer of an architect-authored ADR. | Keeping architect in the reviewer set (rejected: the author cannot accept its own normative content) / Making `backend-auth` a third verdict giver (rejected: consulted means consulted — a verdict row it cannot own would dilute the two-acceptor bar) / Dropping `backend-auth` from the ticket entirely (rejected: it owns two of the five consumed interfaces and must be consulted before the ADR decides them) |
| 2026-10-22 | **R3 — AC4's two close states are disambiguated: the ADR reaches `reviewed` with recorded verdicts, and THIS TICKET reaches `done`. The ticket-level bar is written in the shape the parent's roll-up actually reads.** | `reviewed` is the ADR's status (`docs/adr/README.md:3`) and is NOT in the ticket-status vocabulary (`scripts/gate-doc-integrity.mjs:149-156`, `STATUS_VOCABULARY` = draft, open, in-progress, qa, done, closed). The parent's roll-up reads the TICKET file: `docs/tickets/TKT-207-live-session-connect.md:264`, AC54's bar is `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-207l-mint-authority-adr.md`. An AC that named only the ADR's `reviewed` state would leave the parent's bar unsatisfiable and this ticket unclosable. | Leaving the two states merged in one AC (rejected: two different files, two different status vocabularies, and one outcome per AC per `docs/tickets/TEMPLATE.md` AC STANDARD rule 1) / Having this ticket close at `reviewed` (rejected: `reviewed` is not a ticket status at all — it would be an out-of-vocabulary value the doc-integrity gate reports) |
| 2026-10-22 | **R4 — The Plan ends with the two mandated steps (QA gate, then Lead close-out), and the gate class for this slice is DOCS-ONLY: no `go test` / `go vet` bars, because the slice changes no Go package. The gate that applies is `node scripts/gate-doc-integrity.mjs --quiet` exiting 0 with `REGRESSION=0`, owned by `devops-qa` as the FINAL gate, plus the four corpus gates.** | `docs/tickets/TEMPLATE.md` (binding) requires the Plan to end with "3. QA gate (owner: testing + QA agents) … 4. Lead close-out (owner: team lead) … flip `Status` in the same commit", with no work after them. The docs/ADR precedent is TKT-285's steps 7–8 (`docs/tickets/TKT-285-adr034-client-state-architecture.md:85-86`) and TKT-289's steps 6–7 (`docs/tickets/TKT-289-asymmetric-jwt-signing-transit.md:76-77`). The promotion review's gate-class rule says a docs/process ticket carrying `go test` / `go vet` bars has the WRONG gate class; a bar on packages this ticket never touched is vacuous by construction. | Keeping `go test ./…` / `go vet ./…` for form's sake (rejected: a bar on packages this ticket never touched measures nothing) / Running the doc-integrity gate before the QA gate (rejected: the pipeline order is load-bearing — dev → test → QA → doc integrity → close — because the doc-integrity gate audits what the earlier steps produced) |
| 2026-10-22 | **R5 — Every AC's pass bar is an exact, fail-closed, non-vacuous command whose PRINTED COUNT is the bar (the TKT-284 / TKT-285 style), and the ACs are renumbered so that each names exactly ONE checkable outcome.** | The old AC1 bar (`rg -n -i 'core' docs/adr/ADR-022b-*.md` exits 0) is vacuous: a probe file whose only content is "The core issue is unclear" matches it while carrying no supersession reference. The old AC3 bar (`rg -n 'production'`) lacks `-i` and also matches "reproduction" and "non-production". The old AC2 bar carried NO COMMAND at all. `docs/tickets/TEMPLATE.md` AC STANDARD rule 1 requires one checkable outcome per AC and rule 2 a runnable bar per AC. Nothing outside this ticket cites its AC numbers (`rg -n 'TKT-207l.*AC[0-9]' docs/` finds only the parent's own AC54), so the renumbering is free. | Keeping the three original bars (rejected: two are vacuous and one is absent — a green bar that measures nothing is worse than no bar) / One umbrella AC carrying all of the ADR's content (rejected: it would be a compound condition under AC STANDARD rule 1, and it would go green on a partial ADR) |
| 2026-10-22 | **R6 — The ADR's name is `ADR-022b`, and the reason is the LETTERED-SIBLING RULE, not "the next free number". The file name `docs/adr/ADR-022b-join-ticket-mint-authority.md` is pinned in the Scope and in AC1's bar.** | `docs/adr/README.md:3` — "Verdict-level amendments to an accepted ADR take a lettered suffix under the parent number — `ADR-NNNa-<short-topic>.md`, then `b`, `c` in chronological order". ADR-022 is `accepted` (`ADR-022:3`), ADR-022a exists and ADR-022b does not, so `b` is free. The "next free number" phrasing was FALSE of the tree: the next free numeric slot is ADR-039 (037 is claimed by the open ticket TKT-289; 038 exists), and a fresh number is not the rule that governs a verdict-level amendment of an accepted ADR. | Naming the ADR `ADR-039` (rejected: it is not a verdict-level amendment under the parent number — the lettered-sibling rule governs, and ADR-018a/018b and ADR-022a are the precedent) / Keeping the instruction to "confirm `docs/adr/README.md` before naming" (rejected: that table carries no ADR-022a row at all, so the instruction points at a table that cannot confirm the sibling — the rule replaces it) |
| 2026-10-22 | **R7 — The pinned ADR structure is the `docs/adr/TEMPLATE.md` spine, NOT ADR-022's shape. ADR-022a is cited as the sibling precedent and `## Review record` is named explicitly in AC4's bar.** | ADR-022's headings are `Acceptance record` / `Audience` / `Purpose` / `Decisions (with reasoning)` / `Tools, Libraries, and SDKs` / `Alternatives Rejected (summary)` / `Consequences` / `Deferred` / `References` — no `## Context`, no `## Review record`, no `## Decision log` — and its acceptance table (`ADR-022:14`) carries the columns `Reviewer \| Verdict \| Basis` with NO Date column, so the dated verdict rows AC4 counts cannot exist in that shape. The conformant shape is the TEMPLATE's spine, which ADR-022a follows exactly (`docs/adr/ADR-022a-rtc-control-plane.md:12-123`). | Keeping ADR-022's shape (rejected: its acceptance table has no Date column, so the dated ACCEPT rows the AC requires are impossible in that shape) / A hybrid shape (rejected: a hybrid is neither the TEMPLATE's spine nor a precedent — a reviewer cannot check a shape that has no canonical form) |
| 2026-10-22 | **R8 — Each consumed interface now carries an explicit boundary statement, and the prod key-material direction keeps its OWN Implementation-details bullet AND its own AC (AC8). For each interface this ticket drives the MECHANISM / POSTURE; the BUILD is a child ticket cut after acceptance, named as the handoff in `## Risks` — never inside an AC box.** | `docs/house-rules.md:26` — "Naming a dependency is not enough … without saying which primitives this ticket drives leaves the driver unowned — that is how the media plane went unbuilt under 16 green ACs (TKT-207c)". The old Scope named five consumed interfaces and drove NONE of them, and the prod key-material direction was in Scope but in no Implementation-details bullet and in no AC, so an ADR could drop it with every AC green. Keeping the direction in Scope and giving it its own bullet and its own AC was chosen over moving it out of Scope. | Moving the prod key-material direction out of Scope (rejected: it is the question ADR-022:147's "Verify locally, authorize at mint." turns on, and dropping it from the ticket's scope would let the ADR drop it silently) / Naming the child build tickets inside an AC box (rejected: `docs/tickets/TEMPLATE.md` AC STANDARD rule 3 — an AC must never be satisfiable only by opening another ticket; cross-ticket coordination is a named handoff with an owner, in Scope / Plan / Risks) |
| 2026-10-22 | **R9 — The priority is re-levelled P2 → P3: the header line now reads P3 and the index cell mirrors it in the same commit. The OLD level was P2.** | `docs/tickets/README.md:39` defines P2 as "Data-integrity risk in landed code"; this ticket lands NO code and carries no data-integrity risk. `README.md:40` defines P3 as "Enabling work on an accepted decision — the repo has decided (accepted ADR, user directive, ratified product number) and this ticket builds it while other work waits, but nothing is currently broken" — which is exactly this ticket: ADR-022 is `accepted` and nothing is currently broken. The non-defect 207 children are all P3 (207g, 207h, 207p), the parent is P3, and the closest docs-ADR precedents TKT-284 and TKT-285 are P3. `README.md:51` requires a dated decision-log row naming the old level, with the header line following in the same commit — never a silent retype. | Keeping P2 (rejected: P2's band is about landed code, and no code lands here — a level that misdescribes the work is worse than a lower one) / Re-levelling to P4 (rejected: P4 is "Live security/crypto hardening with no current exposure"; this ticket is not hardening an existing control, it is deciding an open question on top of an already-accepted ADR) |
| 2026-10-22 | **R10 (facts) — The prose precision pass applied: the Background qualifies the minter claim to JOIN-ticket; the dev-mint citation moves to the HEAD spans; the JWKS claim is restated with a probe that supports it; the auth-RPC claim is made precise; and Core's EXISTING JWT validation is recorded.** | Each correction was verified by an executed command at HEAD: signal also mints TURN credentials in-process (`apps/signal/src/rtc/signaling/turn_mint.rs` `TurnMinter`, wired at `apps/signal/src/rtc/signaling/endpoint.rs:57,75,908`), so "the ONLY minter" was false; `mint_dev_ticket` spans `apps/signal/src/initializers/initialize_socketio.rs:8-59` with the route registered at `:122`, NOT `:11-48`; the old JWKS probe returned 79 hits in `apps/signal` and did NOT produce the result it was cited for, while `rg -in 'jwks' apps/gateway/src apps/core` exits 1 and supports the real claim; `proto/csprng/auth/v1/auth.proto:42` `AuthService` exposes exactly six RPCs, none introspective or authorizational, and Core DOES validate a presented Core JWT on `FetchWrappedKeys` / `StoreWrappedKeys` (`apps/core/internal/server/auth_grpc.go:395-435`), so B1 is a new SURFACE and not a new CAPABILITY. | Keeping the old prose and correcting only the citations (rejected: the CLAIMS were false, not merely their citations) / Dropping the JWKS sentence because the old probe was wrong (rejected: the CLAIM is true — there is no JWKS route — so the sentence stays and the probe is fixed to support it) |
| 2026-10-22 | **R10 (structure) — `## Files touched` names the two landed commits and the ADR deliverable and moves after `## Audit`; the empty `## AC waivers` heading is removed; `Agents (lifecycle)` gains `testing (n/a — design artifact)`, `QA (pending)` and `closer (pending)`; `## Linked sessions` gains `docs/sessions/2026-10-22.md`.** | The cut landed twice — `fd3e643d` (the cut) and `7613fc73` (the candidate-space row) — so the `TBD` in the SHA cell was false. `docs/tickets/TEMPLATE.md:21-27` defines the five lifecycle roles and `AGENTS.md` says the team lead owns the close, so `testing`, `QA` and `closer` were missing from the roster; the roster is append-only, so the new entries are appended rather than inserted. The family's 2026-10-22 status read carries this ticket at `docs/sessions/2026-10-22.md:1089` and `:1104` under the section at `:1068`, and the family precedent (TKT-207j:12) lists two session files. `docs/tickets/TEMPLATE.md:315` requires `## Files touched` to sit after the Audit section — 207b/f/i/j/m/o all place it after, and 207l and 207k were the only two 207-family children that inverted it. | Leaving the SHA cell as `TBD` (rejected: the two SHAs are known and the template requires them) / Reordering the roster to put the new roles in lifecycle position (rejected: the roster is append-only left-to-right — never reorder or delete an entry that already happened) / Rewriting the two commits' `Refs:` footers (rejected: they are committed history; the footer discrepancy is RECORDED as a fact, not rewritten) |
| 2026-10-22 | **R11 (pass-2) — The pre-flight pass 2 returned HOLD on BOTH read-only lanes with 10 blockers (B1–B10); this row records the fix set as a whole. The two bars that were UNSATISFIABLE BY CONSTRUCTION are corrected (the as-landed AC4's and AC8's ERE alternation), the two compound ACs are split per AC STANDARD rule 1, the `## Verification` false witness is withdrawn and replaced by a MEASURED conforming-probe run, the false `git log` count is restated, and the `## Files touched` SHA cell is extended with the three commits it omitted. The ACs are renumbered AC1–AC12.** | The pass-1 `## Verification` block asserted a conforming-probe result for the as-landed AC4 and the as-landed AC8 ("AC4 → prints 2 … AC8 → prints 1"). **That measurement could not have happened.** `grep -cE` is POSIX **ERE**, in which `\|` is a LITERAL pipe character, not an alternation: `(security\|backend-lead)` demanded the literal text `security\|backend-lead`, and `^(\*\*\|### )` demanded the literal text `\*\*\|### `. Measured on the very sibling precedent the ticket pins ([ADR-022a](ADR-022a-rtc-control-plane.md)), the as-written bars print **0** and **0** while the corrected bars print **2** and **1** — so a bar that no conforming file can satisfy is not a bar, and a witness claiming a measurement that never happened is worse than no witness. The order of the fix is therefore: correct the bars FIRST, then MEASURE them. Every AC bar is now RED at the tree, GREEN on a conforming probe built under `<scratch>/` (**never** under `docs/adr/`), and RED on a probe that is the conforming file minus that one outcome; the probe's bytes are pasted so a reader can reproduce the run. **CORRECTION TO R5, recorded here as a NEW row and NOT as an edit of R5:** R5 claimed the ACs were "renumbered so that each names exactly ONE checkable outcome" — that was **not** true of the file as landed: the as-landed AC4 carried THREE outcomes (a `security` ACCEPT row, a `backend-lead` ACCEPT row, and the architect submission row) and the as-landed AC6 carried TWO (the dev/prod posture and the `accepted` + auth-at-mint trigger), so AC STANDARD rule 1 was not met by two of the nine. The ACs are renumbered again — AC1–AC12, each naming exactly one outcome. **The AC numbers cited in the EARLIER rows (R3, R5, R6, R7, R8) are the AS-LANDED numbering and are NOT rewritten — they are superseded by this row and by R12.** | Re-asserting the pass-1 probe claim (rejected: it is arithmetically impossible — the as-written bars print 0 on the pinned precedent; re-asserting it would put a second false witness in the record) / Escaping the alternation the other way — putting the alternation's own pipe unescaped INSIDE the group while the pipe before the reviewer cell stays escaped (rejected: that is exactly the corpus-precedent form at [TKT-284](TKT-284-adr036-tenant-directory.md):113 — the pipe before the reviewer cell is a literal pipe in the markdown table and stays escaped — and it is the form the sibling [ADR-022a](ADR-022a-rtc-control-plane.md) already satisfies) / Dropping the review-record ACs because the ADR review loop keeps its own record (rejected: this ticket is the close bar, the parent's roll-up reads this ticket's status, and the verdict rows are the evidence the ticket closes on) / Splitting AC4 and AC6 without re-measuring every bar (rejected: an unmeasured bar is exactly the defect this pass exists to remove) |
| 2026-10-22 | **R12 (pass-2) — The as-landed AC4 is split into AC4 (a dated `security` ACCEPT row), AC5 (a dated `backend-lead` ACCEPT row) and AC6 (the author's `architect (author)` SUBMISSION row, never a verdict); the as-landed AC6 is split into AC7 (the dev/test-vector posture) and AC8 (the `accepted` + auth-at-mint trigger). The three review-record bars are SCOPED to the ADR's `## Review record` section with an `awk` section extract. The nine ACs become twelve.** | `docs/tickets/TEMPLATE.md` AC STANDARD rule 1 requires each AC to name ONE checkable outcome and says "If an AC needs 'and', split it." The as-landed AC4 asserted a joint count of two ACCEPT rows without checking WHICH reviewer returned each — two `security` rows and zero `backend-lead` rows would have satisfied it — and it never checked the author's row at all. The as-landed AC6 asserted "the posture, AND the trigger" while its bar was `grep -ci 'production'`, which checks NEITHER half: a file whose only content is "**D1 — Core mints.** The production tier is separate." prints 1 and goes green with no posture claim and no trigger, and the bare word "reproduction" prints 1 as well. Worse, the pinned sibling precedent [ADR-022a](ADR-022a-rtc-control-plane.md) writes "prod-hardening" four times and never "production" — so an implementer mirroring the sibling's vocabulary, which this ticket's own Implementation-details bullet prescribed, would have FAILED the as-landed AC6 with every requirement met. The review-record bars are scoped with the `awk` section extract the key-material bar already used, so an `ACCEPT` row written in the ADR's `## Decision log` cannot satisfy them, and the two posture sentences are pinned to the `## Decision` section so the same class of false green cannot arise from a `## Purpose` or `## Consequences` line. | Keeping one compound AC with a conjunction of commands (rejected: rule 1 says split, and a conjunction's green does not say WHICH half failed) / Keeping the bare `grep -ci 'production'` posture bar and widening its vocabulary (rejected: it cannot tell a posture statement from the word "production" in passing — the false green IS the defect) / Accepting both vocabularies by matching `prod` without a word boundary (rejected: as a bare substring it matches "reproduction" and "non-production" in any context, including in a line that says the opposite of the posture) / Leaving the review-record bars unscoped (rejected: an ACCEPT row in the `## Decision log` would satisfy them, and the Decision log is where an agent records its own reasoning) / Pinning the posture to a single literal phrase (rejected: it would fail an implementer who uses the OTHER pinned vocabulary — the ticket's own two vocabularies must both pass) |
| 2026-10-22 | **R13 (pass-2) — The two ADR reviewers are recorded as NOT YET RUN: `security` and `backend-lead` have returned no verdict on this ticket, because no ADR exists to review. The pending state is recorded HERE rather than by editing the roster's two existing entries in place.** | `docs/tickets/TEMPLATE.md:19-20` requires that "an agent that has not run yet is written `(pending)`", and the roster's own rule is APPEND-ONLY: "Never reorder or delete an entry that already happened; supersede it by appending a new dated one." The two reviewer entries were written at the cut as the review SET — `security (reviewer, per ADR review loop)` and `backend-lead (reviewer, structural)` — they name who WILL review rather than a sign-off that already happened, and editing their text in place would break the append-only rule. Both alternatives were worse: appending duplicate `security` and `backend-lead` entries at the END of the lifecycle-ordered field would put the two reviewers who act FIRST in the review loop at the END of the order that field exists to record, and would duplicate two names the field already carries. | Editing the two roster entries in place to add `(pending)` (rejected: the roster is append-only, and an in-place edit is exactly what the rule forbids) / Appending duplicate `(pending)` entries for the two reviewers at the end of the field (rejected: it duplicates two names and breaks the lifecycle ordering the field is a record of) / Leaving the pending state unrecorded (rejected: a reader of the roster would read the two reviewers as already signed off, which is false — no ADR exists) |
| 2026-10-22 | **R14 (pass-2) — The `Depends:` line now names the governing authority — [ADR-022](ADR-022-webrtc-sfu-signaling.md), `accepted` 2026-09-25 (`ADR-022:3`) — and states plainly that no OPEN ticket gates this ticket.** | The old line read "none (design-only; unblocks itself)". The first half is TRUE — nothing external gates the ticket — but "unblocks itself" is a tautology that carries no information, and the line omitted the one authority that actually binds the work: ADR-022b is a VERDICT-LEVEL AMENDMENT of an ACCEPTED ADR under the lettered-sibling rule (`docs/adr/README.md:3`), so it supersedes ADR-022's `ADR-022:145-151` auth block BY REFERENCE and may not contradict the accepted text without naming the supersession. The header field is a header field: the append-only rule governs the Decision log and the Audit table, not this line. | Leaving the line as "none (design-only; unblocks itself)" (rejected: a tautology that omits the governing authority reads as "this ticket is unconstrained", which is false — it is constrained by the ADR it amends) / Listing the parent TKT-207 as a dependency (rejected: the parent is a roll-up, not a gate; 207l is one of its children and the parent does not gate its children) / Listing the dev-flow tickets 207i/j/k as dependants inside the Depends line (rejected: the Depends line names what THIS ticket waits on, and the dev flow deliberately runs under the recorded MVP/test-vector posture rather than behind this ADR) |
| 2026-10-22 | **R15 (pass-2, facts) — Three factual corrections: Core's existing JWT validation is now cited per RPC (`FetchWrappedKeys` at `apps/core/internal/server/auth_grpc.go:395`, its claim validation at `:406` and its tenant read at `:417`; `StoreWrappedKeys` at `:649`, its claim validation at `:697`) instead of the range `:395-435`, which covered `FetchWrappedKeys` only; TKT-289 is described as the `draft` ticket it is (its header and its index row both read `draft`, P4) and not as "open"; and the pass-1 `## Verification` paste of `rg -n 'authz.ValidateClaims'` is restored in full — it showed four of the eight hits and omitted exactly the two the citation rests on.** | Measured 2026-10-22: `rg -n 'func \(a \*AuthGRPCServer\) (FetchWrappedKeys\|StoreWrappedKeys)' apps/core/internal/server/auth_grpc.go` prints `:395` and `:649`, and `sed -n '406p;417p;697p'` prints the two `authz.ValidateClaims` call sites and the tenant read from the claims. The old `:395-435` range covered `FetchWrappedKeys` ALONE, so the sentence offered a locator for `StoreWrappedKeys` that its range did not contain. TKT-289's header reads `- **Status:** draft` and its index row at `docs/tickets/README.md:458` reads `draft`; the pass-1 text called it "the open ticket TKT-289", which was false of the corpus. The truncated `rg` paste is the same class of defect as the false probe witness: a paste that does not reproduce. | Leaving the `:395-435` range and adding a second range beside it (rejected: one locator per claim, and the existing range already reads as covering both RPCs) / Citing the two RPCs by symbol name only (rejected: the file is 1041 lines long and a symbol name does not locate the validation) / Leaving TKT-289 described as "open" (rejected: it is `draft` in both places the corpus records it — its own header and the index row) |
| 2026-10-22 | **R16 — THE USER'S RULING (2026-10-22) RE-CUTS THE ADR'S DECISION: the join-ticket mint authority is CORE and signal verifies the join ticket locally; the KEY MATERIAL is sequenced in TWO WAVES (wave 1 symmetric and join-ticket-plane-only; wave 2 asymmetric Transit signing plus a JWKS endpoint, owned by `TKT-289` → `ADR-037`); and the production trigger is the PARENT's own `ADR-022:151` "Core-minted ticket contents" provenance trigger, RESTORED. This row supersedes the candidate-space framing recorded in the 2026-10-20 rows (Candidate A vs B1 vs B2) and supersedes the draft's decision of Candidate B1 (signal signs with its own in-process key).** | The ruling is authoritative on the shape, and the shape it fixes is the one `ADR-022:145-151` already specifies: "Core's authorization decision is embedded at mint" (`ADR-022:147`), "Core-minted ticket contents then replace test vectors before production traffic. The trigger tracks credential provenance—Core-minted credentials exist" (`ADR-022:151`). The draft's Candidate B1 made `ADR-022:151`'s trigger **unfireable** — under a signal minter the provenance the parent names never comes into existence — so the draft broke the parent's own production gate; that is the measured reason the re-cut is a correction, not a preference. The key material is missing because a NAMED, OWNED build has not landed (`TKT-289`, Status `draft`, P4 → `ADR-037`), which makes it a WAVE, not a rejection: an unlanded, owned build is not a rejected design. | Candidate A as the draft framed it (a Core mint behind a NEW gateway core-JWT verification middleware) — the gateway is not on the client→signal path, so that framing's gateway half is void. / Candidate B1 as the draft decided it (signal signs) — makes the parent's provenance trigger unfireable. / Candidate B2 (gateway-issued proof token) — the same missing gateway build plus a second shared key. / A time-based production trigger — rejected by `ADR-022:151` already. / Gating the dev fix behind the ADR (rejected before, unchanged by the ruling). |
| 2026-10-22 | **R17 (clarifying — the facts stand, their USE is superseded) — the ticket's own sentences that used "no HTTP JWKS route exists" as a REASON to reject the asymmetric path are superseded.** | The Background and Scope correctly state that no HTTP JWKS route exists (`rg -in 'jwks' apps/gateway/src apps/core` → exit 1) and that signal's `jwks_cache` (`apps/signal/src/rtc/signaling/auth.rs:101`) is an in-process cache and a test seam, not a server. Those statements are TRUE of the tree and are not corrected here. What is corrected is their USE: the draft's D2 read the missing endpoint as grounds to reject asymmetric signing ("Asymmetric signing plus a JWKS endpoint is NOT chosen: no HTTP JWKS route exists at HEAD"). Under the ruling that inference is void — `TKT-289` owns the asymmetric Transit-signing decision (`ADR-037`, not yet cut) and names "A JWKS endpoint and verifier-client provisioning (N, R, future Keycloak federation) — **child ticket**" as its build, so the absent endpoint is a NAMED WAVE-2 DEPENDENCY. The same correction applies to the `## Risks` bullet that framed the absent JWKS route as an open risk to the ADR's decision: the decision is made, and the absent route is wave 2's build with its own trigger (ADR-037 `accepted` + the asymmetric mint build + the JWKS endpoint + signal's asymmetric algorithm path). | Rewriting the Background's JWKS sentence (rejected: the sentence is TRUE of the tree; a false correction is worse than an ambiguous one). / Leaving the sentence's USE uncorrected (rejected: the next reader would re-derive the withdrawn "asymmetric is NOT chosen" rejection from a true fact and a wrong inference). / Treating the absent JWKS route as a blocker on the ADR (rejected: it is an owned, scoped, deferred build — the same class as every other child build named in `## Risks`). |
| 2026-10-22 | **R18 (clarifying) — the gateway objection is VOID for the ruled shape, and one of the draft's supporting measurements is FALSE of the tree.** | The Background records that the gateway has no core-JWT verification middleware (`apps/gateway/src/tenant-journey/jwt-hook.ts:6-9`) and forwards bearers opaquely (`:40-42`); those facts stand. What changes is their consequence: the client→signal path is **direct** — the web app's socket.io client (`apps/web/src/lib/rtc/transport.ts`, `socket.io-client`) connects to `NEXT_PUBLIC_SIGNAL_URL`, a signal-runtime URL — and the gateway has **no WS/socket.io proxy route** (`rg -in 'websocket' apps/gateway/src` → exit 1; `rg -in 'socket' apps/gateway/src` → exit 1), so **no gateway verification build is required by the ruled shape**. The draft's Candidate-A rejection also leaned on the absence of a browser WS transport; that sub-claim is FALSE of the tree (`apps/web/src/lib/rtc/transport.ts` exists) and is withdrawn. Signal's own exposure remains `TKT-207k`'s subject. | Keeping the gateway build in the post-acceptance handoff list (rejected: it is an unowned build for a hop that is not on the path — an unowned build nobody needs is the defect class `docs/house-rules.md:26` warns about). / Asserting the client→signal path is gateway-mediated (rejected: measured false — the gateway has no WS/socket.io proxy route). / Rewriting the Background's gateway facts (rejected: they are TRUE; only their consequence is void). |
| 2026-10-22 | **R19 (clarifying) — the participation check is a STANDING check (the live roster stays signal's), and the post-acceptance build set is FOUR builds, not one.** | The ADR's D1 pins Core's check as a STANDING check on the principal's tenant and roles against the session's tenant, conveyed by signal at mint, run with the claim-validation shape Core already runs (`apps/core/internal/server/auth_grpc.go:406`, `:697`, tenant read from the claims at `:417`, never from the request body). Measured reason: Core owns no live-room participant roster (`sessionparticipant` / `room_member` / `roommember` → exit 1 in `apps/core`; the one `session_participant` hit is a recording-artifacts **index name**, `apps/core/internal/models/recording_consent.go:122`); Core's `sessions` table is the **booking-domain** session with no room id and no participant set (`apps/core/migrations/000001_init.up.sql:115`); and the signaling `peer` id is a per-connection handle, not the principal (`apps/signal/src/rtc/signaling/auth.rs:21-22`). The `## Risks` handoff list is therefore superseded in its build set: the Core `IssueSessionTicket`-class RPC, signal's client for it, the prod mint route, and the signal key provisioning are the builds; the gateway-middleware build is void; and the "Core authz surface for the mint-time check" is now the mint surface itself. | Core gaining a session-membership store (rejected: duplicates signal's room lifecycle, contradicts ADR-022a D1, and needs a schema, a migration and a new domain-ownership decision). / Signal deciding the principal's standing alone (rejected: the media plane must not be the authorization authority for its own admissions — the confused-deputy shape the principal-binding invariant exists to prevent). / A booking-session-based check against Core's `sessions` table (rejected: that table names a provider and a consumer, not the room's peers, and there is no room-id → booking-session linkage in the tree). |

## Acceptance criteria

- [ ] **AC1 — the ADR deliverable exists at the pinned path `docs/adr/ADR-022b-join-ticket-mint-authority.md`.** Pass bar: `test -f docs/adr/ADR-022b-join-ticket-mint-authority.md` exits **0**.
- [ ] **AC2 — the ADR's `Status` header line reads exactly `draft` or `reviewed`** (the pinned cut-time shape; the file carries exactly one such line). Pass bar: `grep -c '^- \*\*Status:\*\* \(draft\|reviewed\)$' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints **1**.
- [ ] **AC3 — the ADR cites the superseded ADR-022 lines by exact line number** (`ADR-022:145` and/or `ADR-022:147`), never a paraphrase. Pass bar: `grep -c 'ADR-022:14[57]' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints **≥ 1**.
- [ ] **AC4 — the ADR's `## Review record` section carries a dated ACCEPT row from `security`** (the first non-author reviewer). Pass bar: `awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT'` prints **≥ 1**.
- [ ] **AC5 — the ADR's `## Review record` section carries a dated ACCEPT row from `backend-lead`** (the second non-author reviewer). Pass bar: `awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| backend-lead \| ACCEPT'` prints **≥ 1**.
- [ ] **AC6 — the ADR's `## Review record` section carries the author's `architect (author)` row as the SUBMISSION row, never a verdict.** Pass bar: `awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| architect \(author\) \| Draft cut submitted'` prints **1**.
- [ ] **AC7 — the ADR states the dev/test-vector posture: the dev-venue / test-vector mint claims NO production traffic** (the posture sentence lives in the ADR's `## Decision` section and names, on ONE line, the dev/test-vector subject, the prod class — `prod` OR `production` — and a gate marker; the bare substring `production` alone does not satisfy it). Pass bar: `awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /(^|[^a-z0-9])prod(uction)?([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(dev|test[- ]vector|venue)([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(never|not|no|separate|until|requires?|only|gated|accepted|pending|blocked)([^a-z0-9]|$)/) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints **≥ 1**.
- [ ] **AC8 — the ADR names the `accepted` + auth-at-mint trigger** — the token `accepted` together with `auth` or `mint` on ONE line inside the ADR's `## Decision` section (the trigger sentence's pinned home). Pass bar: `awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /accepted/ && (l ~ /auth/ || l ~ /mint/)) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints **≥ 1**.
- [ ] **AC9 — the ADR's `Status` reads exactly `reviewed`** after the review loop's promotion. Pass bar: `grep -c '^- \*\*Status:\*\* reviewed$' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints **1**.
- [ ] **AC10 — no agent set the ADR to `accepted`** (user-gated: `docs/adr/README.md:13`). Pass bar: `grep -c '^- \*\*Status:\*\* accepted$' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints **0**.
- [ ] **AC11 — the ADR's `## Decision` section names the ticket-signing key inside a numbered sub-decision** (the pinned findability contract: the key-material direction is a sub-decision of its own, and its own line carries the token `key`). Pass bar: `awk '/^## Decision$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cEi '^(\*\*|### )D[0-9]+ .*\b(keys?|jwks)\b'` prints **≥ 1**.
- [ ] **AC12 — this ticket's own `Status` reads `done` at close** (the ADR is at `reviewed` + recorded verdicts; the ticket is the close bar the parent's AC54 reads). Pass bar: `grep -c '^- \*\*Status:\*\* done\b' docs/tickets/TKT-207l-mint-authority-adr.md` prints **1**.

## Verification

Commands run and their evidence (fix lane, pre-flight **pass 2**, 2026-10-22, on the tree as it stands after the pass-1 fix set and the `draft` → `open` promotion in `410a27b0`).

### 1. RED at the current tree — every AC bar, verbatim

The ADR does not exist yet, and this ticket's own `Status` is `open`, not `done`. Each bar therefore measures the post-ADR state and cannot be green on a tree where the deliverable is absent. Every bar below is the bar exactly as its AC writes it, run from the repo root:

```
AC1:
$ test -f docs/adr/ADR-022b-join-ticket-mint-authority.md
exit 1                                    (no such file)

AC2:
$ grep -c '^- \*\*Status:\*\* \(draft\|reviewed\)$' docs/adr/ADR-022b-join-ticket-mint-authority.md
grep: docs/adr/ADR-022b-join-ticket-mint-authority.md: No such file or directory
exit 2

AC3:
$ grep -c 'ADR-022:14[57]' docs/adr/ADR-022b-join-ticket-mint-authority.md
grep: docs/adr/ADR-022b-join-ticket-mint-authority.md: No such file or directory
exit 2

AC4:
$ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT'
awk: fatal: cannot open file `docs/adr/ADR-022b-join-ticket-mint-authority.md' for reading: No such file or directory
0
exit 1

AC5:
$ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| backend-lead \| ACCEPT'
awk: fatal: cannot open file `docs/adr/ADR-022b-join-ticket-mint-authority.md' for reading: No such file or directory
0
exit 1

AC6:
$ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| architect \(author\) \| Draft cut submitted'
awk: fatal: cannot open file `docs/adr/ADR-022b-join-ticket-mint-authority.md' for reading: No such file or directory
0
exit 1

AC7:
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /(^|[^a-z0-9])prod(uction)?([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(dev|test[- ]vector|venue)([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(never|not|no|separate|until|requires?|only|gated|accepted|pending|blocked)([^a-z0-9]|$)/) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md
awk: fatal: cannot open file `docs/adr/ADR-022b-join-ticket-mint-authority.md' for reading: No such file or directory
exit 2

AC8:
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /accepted/ && (l ~ /auth/ || l ~ /mint/)) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md
awk: fatal: cannot open file `docs/adr/ADR-022b-join-ticket-mint-authority.md' for reading: No such file or directory
exit 2

AC9:
$ grep -c '^- \*\*Status:\*\* reviewed$' docs/adr/ADR-022b-join-ticket-mint-authority.md
grep: docs/adr/ADR-022b-join-ticket-mint-authority.md: No such file or directory
exit 2

AC10:
$ grep -c '^- \*\*Status:\*\* accepted$' docs/adr/ADR-022b-join-ticket-mint-authority.md
grep: docs/adr/ADR-022b-join-ticket-mint-authority.md: No such file or directory
exit 2

AC11:
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cEi '^(\*\*|### )D[0-9]+ .*\b(keys?|jwks)\b'
awk: fatal: cannot open file `docs/adr/ADR-022b-join-ticket-mint-authority.md' for reading: No such file or directory
0
exit 1

AC12:
$ grep -c '^- \*\*Status:\*\* done\b' docs/tickets/TKT-207l-mint-authority-adr.md
0
exit 1
```

### 2. GREEN on a conforming probe — the measurement the previous pass claimed and did not make

**The pass-1 witness is withdrawn and replaced by a real measurement.** The pass-1 `## Verification` block asserted a conforming-probe result for the as-landed AC4 and the as-landed AC8 ("AC4 → prints 2 … AC8 → prints 1"). **That measurement could not have happened.** `grep -cE` is POSIX **ERE**, where `\|` is a **LITERAL pipe character**, not an alternation: `(security\|backend-lead)` demanded the literal text `security|backend-lead`, and `^(\*\*\|### )` demanded the literal text `**|### `. Measured on the very sibling precedent the ticket pins (`docs/adr/ADR-022a-rtc-control-plane.md`), the as-written bars print **0** and **0**; the corrected bars print **2** and **1**:

```
$ grep -cE '^\| 2026-[0-9]{2}-[0-9]{2} \| (security\|backend-lead) \| ACCEPT' docs/adr/ADR-022a-rtc-control-plane.md
0                                                <- as written: 0 on the pinned precedent
$ grep -cE '^\| 2026-[0-9]{2}-[0-9]{2} \| (security|backend-lead) \| ACCEPT' docs/adr/ADR-022a-rtc-control-plane.md
2                                                <- corrected: 2 on the pinned precedent
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022a-rtc-control-plane.md | grep -cEi '^(\*\*\|### )D[0-9]+ .*key'
0                                                <- the as-landed AC8 as written: 0
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022a-rtc-control-plane.md | grep -cEi '^(\*\*|### )D[0-9]+ .*key'
1                                                <- corrected: 1
```

The measurement below is made with the **corrected** bars, against a probe built under `<scratch>/` — **never under `docs/adr/`**.

**The probe root** — the ADR probe sits at the path the AC names, so every bar runs **verbatim** with the working directory set to the probe root:

```
<scratch>/probe-root/
  docs/adr/ADR-022b-join-ticket-mint-authority.md      <- the conforming probe (bytes below)
  docs/tickets/TKT-207l-mint-authority-adr.md           <- the real ticket file with its status line flipped to done
```

The ticket probe is produced by `sed 's/^- \*\*Status:\*\* open$/- **Status:** done/' docs/tickets/TKT-207l-mint-authority-adr.md > <scratch>/probe-root/docs/tickets/TKT-207l-mint-authority-adr.md` — **the ticket file itself is never modified**; the probe copy is the only artifact.

**On the `<scratch>` placeholder.** `<scratch>` is the house's machine-neutral stand-in for a scratch directory **outside** the repo — the same form `docs/house-rules.md:104` and the 2026-10-22 session log use. `scripts/gate-path-leak.mjs` (check **P5**, fail-closed) refuses a staged file that hardcodes a machine-specific absolute path, so the probe's real location is recorded in the placeholder form rather than as a literal path. The probe layout itself is fully specified below, so any agent can rebuild it byte-for-byte and re-run every bar.

**The probe's bytes** (`<scratch>/probe-root/docs/adr/ADR-022b-join-ticket-mint-authority.md`, verbatim):

```
# ADR-022b: Join-ticket mint authority — the signal runtime mints, Core authorizes at mint

- **Status:** reviewed
- **Tags:** architecture, security
- **Date:** 2026-10-22
- **Linked ticket:** `docs/tickets/TKT-207l-mint-authority-adr.md`
- **Amends (by reference; body untouched):** [ADR-022](./ADR-022-webrtc-sfu-signaling.md) — the normative auth block at `ADR-022:145` and `ADR-022:147` is superseded by D1 below; ADR-022's text is cited, never rewritten.
- **Author:** architect · **Reviewers:** backend-lead, security — the tags name them; the author may not be the sole reviewer

## Purpose

ADR-022's accepted posture has a production mint path that does not exist in the tree, and only a dev-gated mint on the signal runtime. This ADR settles who signs the join ticket and what authorizes the caller at mint time.

## Audience

- **architect:** owns this ADR's text and the review routing
- **security:** reviews the mint-time caller authorization
- **backend-lead:** reviews the structural fit against the landed surfaces

## Context

The only JOIN-ticket minter at HEAD is signal's dev-gated `GET /mint`. ADR-022:145 binds the ticket to Core's issuance and ADR-022:147 says "Verify locally, authorize at mint."

## Decision

**D1 — The signal runtime mints the join ticket; Core authorizes the caller at mint time.** This supersedes the ADR-022:145 binding and the ADR-022:147 posture. The caller presents its Core JWT; signal forwards it to Core as opaque authz evidence and signs the ticket with its own in-process key.

**D2 — The ticket-signing key is the signal runtime's own in-process key, and it never leaves the process.** Custody: the signal runtime holds it. Transport: none — mint and verification are in one process, so no shared secret and no JWKS endpoint are required. Rotation is a child ticket, cut after the user accepts this ADR.

**D3 — The dev venue's test-vector mint claims no production traffic.** Any prod composition requires this amendment `accepted` plus the auth-at-mint shape implemented; production join traffic stays at the dev/test-vector posture until then.

## Alternatives rejected

| Alternative | Why rejected |
| --- | --- |
| Candidate A — Core mints, signal verifies locally | Requires a gateway core-JWT verification middleware that does not exist at HEAD and a ticket-key transport (shared secret or a JWKS endpoint) that does not exist either. |

## Consequences

Production join traffic remains at the dev/test-vector posture. The mint-time authz hop adds one round-trip to the re-auth path.

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- |
| The Core authz surface build | backend-lead | The mint-time check | The user's `accepted` decision |
| The `G-SIGNAL-AUTH-PROVENANCE` numeric bounds | backend-auth | The freshness bound | The user's `accepted` decision |

## References

- [ADR-022](./ADR-022-webrtc-sfu-signaling.md) — the superseded auth block

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-10-22 | architect (author) | Draft cut submitted | Submitted to backend-lead and security per the tags. Status stays `draft` until both return ACCEPT; `accepted` is the user's decision alone. |
| 2026-10-22 | security | ACCEPT | Mint-time authorization shape verified against the D1 text; the JWT-transit hygiene and the revocation bound were confirmed. No blocking item. |
| 2026-10-22 | backend-lead | ACCEPT (round 1; confirmed on the amended state) | D1 and D2 are buildable against the landed surfaces; the unowned builds are named as Deferred rows with owners. No blocking item. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | The signal runtime mints; Core authorizes at mint time. | One round-trip buys an authorization decision without a key-transport build. | Candidate A — Core mints: rejected; it depends on two surfaces that do not exist at HEAD. |
```

**Note on the paste:** the probe's own `## ` headings are inside this fenced block, so a line-based `grep -n '^## '` on THIS ticket also lists them — the ticket's own sections are the `## ` headings that appear outside the fences.

**Every bar, verbatim, on the conforming probe** (run with `cd <scratch>/probe-root`, so the subject path in each command is literally the one the AC names):

```
AC1:
$ test -f docs/adr/ADR-022b-join-ticket-mint-authority.md
exit 0                                    <- GREEN (expected: exit 0)

AC2:
$ grep -c '^- \*\*Status:\*\* \(draft\|reviewed\)$' docs/adr/ADR-022b-join-ticket-mint-authority.md
1
exit 0                                    <- GREEN (expected: prints 1)

AC3:
$ grep -c 'ADR-022:14[57]' docs/adr/ADR-022b-join-ticket-mint-authority.md
3
exit 0                                    <- GREEN (expected: prints >= 1)

AC4:
$ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT'
1
exit 0                                    <- GREEN (expected: prints >= 1)

AC5:
$ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| backend-lead \| ACCEPT'
1
exit 0                                    <- GREEN (expected: prints >= 1)

AC6:
$ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| architect \(author\) \| Draft cut submitted'
1
exit 0                                    <- GREEN (expected: prints 1)

AC7:
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /(^|[^a-z0-9])prod(uction)?([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(dev|test[- ]vector|venue)([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(never|not|no|separate|until|requires?|only|gated|accepted|pending|blocked)([^a-z0-9]|$)/) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md
1
exit 0                                    <- GREEN (expected: prints >= 1)

AC8:
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /accepted/ && (l ~ /auth/ || l ~ /mint/)) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md
1
exit 0                                    <- GREEN (expected: prints >= 1)

AC9:
$ grep -c '^- \*\*Status:\*\* reviewed$' docs/adr/ADR-022b-join-ticket-mint-authority.md
1
exit 0                                    <- GREEN (expected: prints 1)

AC10:
$ grep -c '^- \*\*Status:\*\* accepted$' docs/adr/ADR-022b-join-ticket-mint-authority.md
0
exit 1                                    <- GREEN (expected: prints 0; `grep -c` exits 1 when it selects zero lines, so the PRINTED COUNT is the bar, not the exit code)

AC11:
$ awk '/^## Decision$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cEi '^(\*\*|### )D[0-9]+ .*\b(keys?|jwks)\b'
2
exit 0                                    <- GREEN (expected: prints >= 1)

AC12:
$ grep -c '^- \*\*Status:\*\* done\b' docs/tickets/TKT-207l-mint-authority-adr.md
1
exit 0                                    <- GREEN (expected: prints 1)
```

**A note on the counts.** AC3 prints 3 and AC11 prints 2 on the probe: both bars count **lines**, and the probe cites the superseded lines on three lines and names the key on two numbered sub-decisions. The bars are "prints ≥ 1" for exactly that reason — the count is a witness that the shape is present, not a claim about how many times the shape appears.

**A note on AC12's `\b`.** AC12's bar uses `\b`, not `$`, because the family precedent writes the ticket's close summary in parentheses on the status line (TKT-207i, TKT-207j) and the parent's own AC54 bar reads `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-207l-mint-authority-adr.md`.

### 3. DISCRIMINATION — one probe per AC, each RED

A bar that is green on a conforming file proves nothing unless it is **RED on a file that is missing that outcome**. Each probe below is the conforming probe with exactly ONE outcome removed, under `<scratch>/disc/ACNN/` (each probe root has the same `docs/adr/` + `docs/tickets/` layout, so the bars run verbatim against it). The mutation and the bar's output are pasted for each.

```
AC1 — the deliverable is absent
  probe: <scratch>/disc/AC01  (the ADR file is deleted from the probe root)
  $ test -f docs/adr/ADR-022b-join-ticket-mint-authority.md
  exit 1                                    <- RED (expected: exit 0)

AC2 — the Status line is decorated instead of the pinned bare shape
  probe: <scratch>/disc/AC02  (the line becomes `- **Status:** `reviewed``)
  $ grep -c '^- \*\*Status:\*\* \(draft\|reviewed\)$' docs/adr/ADR-022b-join-ticket-mint-authority.md
  0
  exit 1                                    <- RED (expected: prints 1)

AC3 — the superseded lines are paraphrased instead of cited by line number
  probe: <scratch>/disc/AC03  (`ADR-022:145` -> `ADR-022 auth block`, `ADR-022:147` -> `ADR-022 posture`)
  $ grep -c 'ADR-022:14[57]' docs/adr/ADR-022b-join-ticket-mint-authority.md
  0
  exit 1                                    <- RED (expected: prints >= 1)

AC4 — the `security` ACCEPT row is removed from `## Review record`
  probe: <scratch>/disc/AC04  (the `| 2026-10-22 | security | ACCEPT | … |` row is deleted)
  $ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT'
  0
  exit 1                                    <- RED (expected: prints >= 1)

AC5 — the `backend-lead` ACCEPT row is removed from `## Review record`
  probe: <scratch>/disc/AC05  (the `| 2026-10-22 | backend-lead | ACCEPT … |` row is deleted)
  $ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| backend-lead \| ACCEPT'
  0
  exit 1                                    <- RED (expected: prints >= 1)

AC6 — the author's submission row is removed from `## Review record`
  probe: <scratch>/disc/AC06  (the `| 2026-10-22 | architect (author) | Draft cut submitted | … |` row is deleted)
  $ awk '/^## Review record$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| architect \(author\) \| Draft cut submitted'
  0
  exit 1                                    <- RED (expected: prints 1)

AC7 — the posture sentence is reduced to a bare "production" mention with no dev/test subject
  probe: <scratch>/disc/AC07  (D3 becomes `**D3 — The production tier is separate.**`)
  $ awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /(^|[^a-z0-9])prod(uction)?([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(dev|test[- ]vector|venue)([^a-z0-9]|$)/ && l ~ /(^|[^a-z0-9])(never|not|no|separate|until|requires?|only|gated|accepted|pending|blocked)([^a-z0-9]|$)/) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md
  0
  exit 0                                    <- RED (expected: prints >= 1; the printed count is the bar)

AC8 — the `accepted` trigger token is absent from the ADR
  probe: <scratch>/disc/AC08  (every `accepted` in the ADR becomes `ratified`)
  $ awk '/^## Decision$/{f=1;next} /^## /{f=0} f{ l=tolower($0); if (l ~ /accepted/ && (l ~ /auth/ || l ~ /mint/)) n++ } END{ print n+0 }' docs/adr/ADR-022b-join-ticket-mint-authority.md
  0
  exit 0                                    <- RED (expected: prints >= 1; the printed count is the bar)

AC9 — the ADR is still at `draft` (the review loop has not promoted it)
  probe: <scratch>/disc/AC09  (the Status line becomes `- **Status:** draft`)
  $ grep -c '^- \*\*Status:\*\* reviewed$' docs/adr/ADR-022b-join-ticket-mint-authority.md
  0
  exit 1                                    <- RED (expected: prints 1)

AC10 — an agent set the ADR to `accepted`
  probe: <scratch>/disc/AC10  (the Status line becomes `- **Status:** accepted`)
  $ grep -c '^- \*\*Status:\*\* accepted$' docs/adr/ADR-022b-join-ticket-mint-authority.md
  1
  exit 0                                    <- RED (expected: prints 0)

AC11 — no numbered sub-decision in `## Decision` names the key
  probe: <scratch>/disc/AC11  (the D2 key sub-decision is deleted and D1's `in-process key` becomes `in-process credential`)
  $ awk '/^## Decision$/{f=1;next} /^## /{f=0} f' docs/adr/ADR-022b-join-ticket-mint-authority.md | grep -cEi '^(\*\*|### )D[0-9]+ .*\b(keys?|jwks)\b'
  0
  exit 1                                    <- RED (expected: prints >= 1)

AC12 — this ticket's own Status is still `open`
  probe: <scratch>/disc/AC12  (the ticket probe's status line is `open` again)
  $ grep -c '^- \*\*Status:\*\* done\b' docs/tickets/TKT-207l-mint-authority-adr.md
  0
  exit 1                                    <- RED (expected: prints 1)
```

### 4. Factual evidence for the corrected claims (executed, 2026-10-22)

```
R1 — the gateway has NO core-JWT verification middleware:
$ rg -n 'jsonwebtoken|jose|jwt-decode' apps/gateway/src apps/gateway/package.json
exit 1                                    (no output — no JWT library is a dependency)
$ sed -n '6,9p' apps/gateway/src/tenant-journey/jwt-hook.ts
 * TODO(TKT-049-step-2): no gateway auth pattern exists yet — there is no
 * JWT middleware, guard, or session reader anywhere under
 * `apps/gateway/src`. When the TKT-052 JWT-claims middleware lands, replace
 * `extractBearerToken` passthrough with real verification (two-source rule
$ sed -n '40,42p' apps/gateway/src/tenant-journey/jwt-hook.ts
  // today the token is only forwarded, never trusted for authorization.
  return { bearerToken: match[1], hasCredentials: true };
}
$ ls apps/gateway/src/subdomain.middleware.ts apps/gateway/src/tenant-context.middleware.ts apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
apps/gateway/src/subdomain.middleware.ts
apps/gateway/src/tenant-context.middleware.ts
$ rg -n 'export function toEnvelope' apps/gateway/src/discovery/dto.ts
131:export function toEnvelope(
exit 0                                    (the error envelope EXISTS; the auth middlewares DO NOT)

R6 — the ADR's name is ADR-022b by the lettered-sibling rule:
$ ls docs/adr/ADR-022b*
exit 1                                    (no such file — ADR-022b is free)
$ sed -n '3p' docs/adr/ADR-022-webrtc-sfu-signaling.md
- **Status:** `accepted` (2026-09-25 — supervisor acceptance after security ACCEPT-uncondi…
$ ls docs/adr/ADR-022a-rtc-control-plane.md
docs/adr/ADR-022a-rtc-control-plane.md
$ ls docs/adr/ADR-039*
exit 1                                    (no such file — 039 would be the next free NUMERIC slot, which is NOT the rule that applies here)

R9/B10 — TKT-289 is a `draft` ticket, not an open one:
$ rg -n '^- \*\*Status:\*\*' docs/tickets/TKT-289-asymmetric-jwt-signing-transit.md
8:- **Status:** draft
$ rg -n 'TKT-289' docs/tickets/README.md
458:| [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md) | Asymmetric L3 JWT signing key in OpenBao Transit (Core mints, verifiers verify locally) + L3-storage doc reconciliation | design | security, crypto, architecture | draft | P4 |

R10 — the prose precision pass:
$ rg -n 'TurnMinter' apps/signal/src/rtc/signaling/endpoint.rs
57:    turn_mint::TurnMinter,
75:    pub turn_minter: Arc<TurnMinter>,
908:    turn_minter: Arc::new(TurnMinter::new(config.clone())),
$ rg -n 'async fn mint_dev_ticket|route\("/mint"' apps/signal/src/initializers/initialize_socketio.rs
8:async fn mint_dev_ticket(
122:                .route("/mint", get(mint_dev_ticket))
$ rg -in 'jwks' apps/gateway/src apps/core
exit 1                                    (no JWKS route in the gateway or in Core)
$ rg -c '^\s*rpc ' proto/csprng/auth/v1/auth.proto
6

B9 — Core's EXISTING JWT validation, each RPC at its own location:
$ rg -n 'func \(a \*AuthGRPCServer\) (FetchWrappedKeys|StoreWrappedKeys)' apps/core/internal/server/auth_grpc.go
395:func (a *AuthGRPCServer) FetchWrappedKeys(ctx context.Context, req *authv1.FetchWrappedKeysRequest) (*authv1.FetchWrappedKeysResponse, error) {
649:func (a *AuthGRPCServer) StoreWrappedKeys(ctx context.Context, req *authv1.StoreWrappedKeysRequest) (*authv1.StoreWrappedKeysResponse, error) {
$ sed -n '406p;417p;697p' apps/core/internal/server/auth_grpc.go
	claims, err := authz.ValidateClaims(raw, a.Svc.Validate)
	if strings.TrimSpace(claims.TenantID) == "" {
	} else if claims, jerr := authz.ValidateClaims(raw, a.Svc.Validate); jerr != nil {
exit 0                                    (FetchWrappedKeys validates at :406 and reads the tenant from the claims at :417; StoreWrappedKeys validates at :697)

B4/B5 — the footer audit, re-measured on the current tree:
$ for s in fd3e643d 7613fc73 410a27b0 e11370b6 dda249f8; do git log -1 --format='%b' $s | grep -E '^Refs:'; done
Refs: TKT-207
Refs: TKT-207
Refs: TKT-207l
Refs: TKT-207l
Refs: TKT-207l
$ git log --oneline --grep='Refs: TKT-207l' | wc -l
3                                        (measured 2026-10-22, immediately BEFORE this fix lane's own commit: 410a27b0, e11370b6, dda249f8. The two CUT commits fd3e643d and 7613fc73 carry the PARENT's footer `Refs: TKT-207` — history, recorded and never rewritten. This fix lane's own commit is the fourth and makes the live count 4.)
```

**Correction to the pass-1 paste, for the record.** The pass-1 block's `rg -n 'authz.ValidateClaims' apps/core/internal/server/auth_grpc.go` output was **truncated**: it showed four hits and omitted the two that carry the citation the ticket now makes — `:406` (FetchWrappedKeys) and `:697` (StoreWrappedKeys), plus the two comment hits at `:621` and `:707`. The full output is eight lines. The `git log --oneline --grep='Refs: TKT-207l' | wc -l` paste in the pass-1 block read **0**; that was true when it was written (the two landed commits then carried the parent's footer) and became FALSE the moment the fix set's own commits landed — it now reads **3** before this fix lane's commit and **4** after it. Both pastes are corrected above.

### 5. Gate results on this slice (2026-10-22)

```
$ node scripts/gate-doc-integrity.mjs --quiet
exit 0
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=264  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
        (no finding of any class names a TKT-207l path)

$ node scripts/gate-ticket-uniqueness.mjs
exit 0
PASS — 409 ticket files, 284 unique numeric IDs, 0 duplicates
VERDICT: PASS

$ node scripts/gate-ticket-scope-clarity.mjs
exit 0
TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=371
VERDICT: PASS

$ node scripts/gate-session-stamp-order.mjs
exit 0
TOTAL: 1224 stamps across 49 file(s), 0 violation(s)
VERDICT: PASS — all session stamps are in chronological order.

$ node scripts/gate-session-stamp-future.mjs
exit 0
TOTALS AHEAD=0 COMPARABLE=1223 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
VERDICT: PASS

$ node scripts/gate-decision-log-table.mjs        # ADVISORY
exit 1                                          # the corpus is red on OTHER lanes' files
...
  [D2] docs/tickets/TKT-153-query-hardening-build.md:133 [HISTORICAL-DISCLOSED] — malformed row: 5 cells vs 4 in header (line 96)
  [D2] docs/tickets/TKT-192-channel-scoped-verifier-read.md:194 [HISTORICAL-DISCLOSED] — malformed row: 3 cells vs 4 in header (line 132)
  [D2] docs/tickets/TKT-265-heading-one-per-line-gate.md:78 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 75)
VERDICT: FAIL
```

**Zero findings against THIS file** in the advisory decision-log gate: the focused script's splitter is the pre-`db4dd739` one (no code-span awareness), so a raw `|` inside a code span counts as a cell — the one raw pipe this file carried (in the R15 row's `rg` probe) is escaped, and the gate now names only OTHER lanes' files. The authoritative gate (`docs/house-rules.md` → "Documentation Integrity Gate") is the one that binds: exit 0, `REGRESSION=0`, and nothing under `docs/` modified.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-22 | supervisor (pre-flight, technical lane) | Draft-ticket pre-flight pass 1 — read-only lane | **HOLD.** Implementation-detail grade **C+** — below the B− floor. Blockers returned: **10** (R1–R10). |
| 2026-10-22 | supervisor (pre-flight, second lane) | Draft-ticket pre-flight pass 1 — second read-only lane | **HOLD.** Same blocker set. Every blocker was re-verified by the Supervisor with an executed command and is settled, not re-litigated. |
| 2026-10-22 | architect (fix lane) | Fix set R1–R10 landed + promotion `draft` → `open` in the SAME commit (index mirror in `docs/tickets/README.md`) — commit `410a27b0` | All ten blockers answered in the file; every new AC bar re-run and **RED** at the current tree (the ADR does not exist yet — see `## Verification`). Post-fix self-grade of `## Implementation details`: **B+**. **The pass-2 review verdict is PENDING** — the two read-only lanes have not yet re-run; this row reserves the slot and does NOT assert a pass. |
| 2026-10-22 | architect (fix lane) | Decision-log cell-count correction to the R1 row — commit `e11370b619a99e214122cfda7dc799e1179a1428` (the only finding the TKT-236 decision-log gate raised against this file) | The R1 row's Reasoning cell carried an UNESCAPED `\|` inside a code span (`rg -n 'jsonwebtoken\|jose\|jwt-decode' …`). `scripts/gate-doc-integrity.mjs` counts code spans as opaque and saw 4 cells; `scripts/gate-decision-log-table.mjs` counts naively and saw 6 — and in GitHub-flavoured Markdown a table cell is split on an unescaped `\|` even inside a code span, so the row would have RENDERED as six cells. The pipes are now escaped as `\|`, which renders back as the correct, copy-pasteable command and satisfies both counters. The exact command also stands unescaped in the `## Verification` code block, where it is copy-pasteable as written. | Leaving the pipe unescaped (rejected: the row renders broken, and the advisory gate calls it a REGRESSION against this file) / Dropping the probe from the row (rejected: the probe is the evidence for the R1 claim and the row must carry it) |
| 2026-10-22 | architect (fix lane) | Landing-commit index for this ticket's fix slice | This ticket's fix slice landed in two commits: `410a27b0415772186dcff03c86e440cdd6bc9364` (the R1–R10 fix set + the `draft` → `open` promotion + the index mirror) and `e11370b619a99e214122cfda7dc799e1179a1428` (the R1 decision-log row's cell-count correction). **This row's own commit SHA is filed by the close verdict** — the closer's row names the full set, per the template's "no SHA, no traceability" rule. | Leaving the second landing commit unnamed (rejected: the Audit must name every landing commit's full SHA, or the close has nothing to cite) |
| 2026-10-22 | supervisor (pre-flight, both read-only lanes) | Draft-ticket pre-flight pass 2 — the two read-only lanes | **HOLD on BOTH lanes.** Blockers returned: **10** (B1–B10). **The pass-2 implementation-detail grade as returned by the lanes is NOT carried in the material handed to the fix lane, and this row asserts no grade on the lanes' behalf** — the lanes' own grade is theirs to file, and the fix lane will not invent one. **The load-bearing finding, re-verified by the Supervisor with executed commands: TWO AC bars were UNSATISFIABLE BY CONSTRUCTION.** The as-landed AC4's and AC8's `grep -cE` patterns were POSIX ERE, in which `\|` is a LITERAL pipe character and not an alternation, so they printed **0** on any conforming file — including the sibling precedent [ADR-022a](ADR-022a-rtc-control-plane.md) the ticket pins. A second class of finding: the `## Verification` block carried a witness for a measurement that had not been made. |
 | 2026-10-22 | architect (fix lane) | Pre-flight pass-2 fix set — **SCOPE and paths** (this row's own commit SHA is filed by the close verdict) | **Scope: ONE path — `docs/tickets/TKT-207l-mint-authority-adr.md` (this file).** Nothing else was created, edited, staged or committed: no `docs/adr/**` (the ADR deliverable `docs/adr/ADR-022b-join-ticket-mint-authority.md` was **NOT** created — it is the next slice's deliverable), no `docs/tickets/README.md`, no parent ticket, no `docs/sessions/**`. The `Status` line is **UNCHANGED** (`open`): the `draft` → `open` promotion and its index mirror already landed in `410a27b0`, and there was no promotion left to make. **This row's own commit SHA is filed by the close verdict**, per the template's "no SHA, no traceability" rule. |
| 2026-10-22 | supervisor (pre-flight, both read-only lanes) | Draft-ticket pre-flight pass 3 — the two read-only lanes | **ACCEPT on BOTH lanes — the loop clears at pass 3 of the 10-pass cap.** Technical lane: every AC1–AC12 bar executed verbatim — all RED at the tree, all GREEN on a conforming probe rebuilt under a scratch directory outside the repo from the ticket's own pasted bytes, every discrimination probe RED on its minus-one mutation; every `grep -cE` alternation checked at byte level (`od -c`) — the ERE defect that sank passes 1 and 2 is ABSENT; all ten factual claim groups re-verified, **10/10 PASS**; Refs census prints **4** as claimed. Implementation-detail grade: **A−** (above the B− floor; two disclosed false-green paths — the AC8 substring bar and the AC11 findability bar — both named, with their semantic halves assigned to the review lanes). Lifecycle lane: template conformance complete; the two 2026-10-20 cut rows byte-identical from `7613fc73` to HEAD (`diff` empty); no post-cut rewrite/reorder/delete; the R5 correction is a NEW row; promotion + P3 re-level properly recorded and mirrored (`410a27b0` scope-clean); all linked artefacts resolve; ticket dispatchable. Gates at this pass: `gate-doc-integrity.mjs --quiet` → **exit 0** (`REGRESSION=0`; the foreign TKT-293 regressions the pass-2 brief warned of were healed by another lane mid-review), uniqueness → 0, scope-clarity → 0, stamp-order → 0, stamp-future → 0, decision-log advisory → zero findings against this file. |
| 2026-10-22 | architect (ADR drafting lane) | ADR-022b draft cut landed — commit SHA filed with the close verdict (this slice stages exactly `docs/adr/ADR-022b-join-ticket-mint-authority.md` + this ticket file; the closer files the complete SHA set) | **Result: the deliverable exists at the pinned path with `Status: draft`; no AC box ticked (the closer's/QA's act); `Status` and `Priority` unchanged.** The cut DECIDES Candidate B1 — the signal runtime signs the join ticket with its own in-process key (D2: custody signal-only, no JWKS at MVP, rotation and multi-pod distribution deferred), and Core authorizes the caller at mint via a new narrow authz surface (a new surface, not a new capability — Core already validates its JWTs on `FetchWrappedKeys`/`StoreWrappedKeys`). It UPHOLDS the `ADR-022:145` ticket-shape binding and the authorize-at-mint half of `ADR-022:147`, and SUPERSEDES by reference the "cached Core JWKS" mechanism and the "out-of-band only for revocation" clause of `ADR-022:147` and the "Core-minted" minter identity of `ADR-022:151`. D3 records the dev/prod split: the dev venue's test-vector mint claims no production traffic; any production composition requires this ADR `accepted` plus the auth-at-mint shape implemented. Asks security + backend-lead (both non-author) to return ACCEPT or REQUEST-CHANGES on that posture; the architect's `## Review record` row is a submission, never a verdict. |
| 2026-10-22 | architect (ADR re-cut lane) | ADR-022b re-cut to the Core-minted posture — the user's ruling on the mint authority and the two-wave key material; commit SHA filed with the close verdict (this slice stages exactly `docs/adr/ADR-022b-join-ticket-mint-authority.md` + this ticket file) | **Result: the ADR's D1/D2/D3 are re-cut to the ruled posture — the mint authority is CORE, signal verifies the join ticket locally, the key material is sequenced in two waves (wave 1 symmetric and join-ticket-plane-only; wave 2 asymmetric Transit signing plus a JWKS endpoint, owned by `TKT-289` → `ADR-037`), and D3's production trigger is the parent's own `ADR-022:151` "Core-minted ticket contents" provenance trigger, restored.** The withdrawn supersessions (the "cached Core JWKS" mechanism and the "out-of-band only for revocation" clause of `ADR-022:147`; the minter identity of `ADR-022:151`) are recorded as withdrawn in the ADR's `## Decision log (append-only)`; the ADR's `## Review record` carries a RE-CUT SUBMISSION row, so the round-1 verdicts (security REQUEST-CHANGES (round 1), backend-lead ACCEPT (round 1)) were returned on a basis that no longer stands and are to be re-reviewed against the re-cut text. The ADR's `Status` stays `draft` (`accepted` remains USER-ONLY), this ticket's `Status` stays `open`, its `Priority` is unchanged, and **NO AC box is ticked** (the closer's/QA's act). Every AC bar was re-run verbatim on the re-cut text: AC1 exit 0, AC2 → 1, AC3 → 13, AC4 → 0, AC5 → 1, AC6 → 1, AC7 → 4, AC8 → 2, AC9 → 0, AC10 → 0, AC11 → 2, AC12 → 0. |


## Files touched (TKT-207l)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207l-mint-authority-adr.md | cut 2026-10-20 (this file) + the candidate-space row (2026-10-20) + the pre-flight pass-1 fix set and the `draft` → `open` promotion (2026-10-22) + the R1 decision-log row's cell-count correction (2026-10-22) + the landing-commit index row (2026-10-22) + the pre-flight pass-2 fix set (2026-10-22) | `fd3e643d`, `7613fc73`, `410a27b0`, `e11370b6`, `dda249f8`, and this pass-2 fix commit (its SHA is filed with the close verdict) |
| docs/adr/ADR-022b-join-ticket-mint-authority.md | **THE DELIVERABLE** — the new ADR, created by this ticket's implementer lane; the draft cut landed 2026-10-22 (architect ADR drafting lane) | (this slice's commit SHA is filed with the close verdict — the Audit row names the landing; the closer files the complete SHA set, per the template's "no SHA, no traceability" rule) |
| docs/adr/ADR-022b-join-ticket-mint-authority.md + docs/tickets/TKT-207l-mint-authority-adr.md | **The re-cut slice (2026-10-22, architect ADR re-cut lane)** — the ADR's D1/D2/D3 re-cut to the user's ruled posture (Core mints, signal verifies locally, two-wave key material, the parent's provenance trigger restored), the withdrawn supersessions recorded in the ADR's `## Decision log (append-only)`, a re-cut submission row in the ADR's `## Review record`, the re-cut Deferred table (nine rows, each with an owner and a trigger), and this ticket's R16–R19 decision-log rows plus the re-cut Audit row | (this slice's commit SHA is filed with the close verdict — the Audit row names the landing; the closer files the complete SHA set, per the template's "no SHA, no traceability" rule) |

**Footer audit (measured 2026-10-22 and restated — the pass-1 text here was stale and self-contradictory).** The two **CUT** commits — `fd3e643d` and `7613fc73` — carry `Refs: TKT-207`, the **PARENT's** footer, and not `Refs: TKT-207l`. They are committed history, so the discrepancy is **recorded, never rewritten**. The three **fix-lane** commits — `410a27b0` (the pass-1 fix set + the `draft` → `open` promotion + the index mirror), `e11370b6` (the R1 decision-log row's cell-count correction) and `dda249f8` (the landing-commit index row) — carry the correct `Refs: TKT-207l` footer, and this ticket's pass-2 fix commit carries it too. `git log --oneline --grep='Refs: TKT-207l' | wc -l` therefore prints **3** measured immediately BEFORE the pass-2 fix commit (`410a27b0`, `e11370b6`, `dda249f8`) and **4** after it. The pass-1 text recorded that command as printing **0** — true when it was written, false the moment the fix set's own commits landed, and contradicted in the same paragraph by the claim that this ticket's own fix commit carried the right footer. The stale claim is corrected here; **nothing in history is rewritten**.

## Risks / open questions

- The caller-authorization candidates need real evidence before the ADR decides: **no HTTP JWKS route and no JWKS-serving endpoint exist** (probe `rg -in 'jwks' apps/gateway/src apps/core` → exit 1; signal's `jwks_cache` at `apps/signal/src/rtc/signaling/auth.rs:101` and `seed_test_jwks` at `:385` are an in-process cache and a test seam, NOT a server); Core JWTs are HS256; and the gateway's **error envelope exists** (`apps/gateway/src/discovery/dto.ts`, `toEnvelope`) while its **auth middlewares DO NOT** (no JWT middleware, guard or session reader anywhere under `apps/gateway/src`). If no candidate survives review cleanly, the ADR records `verify` items and keeps production STOPPED at the posture line instead of inventing a mechanism.
- ADR numbering: the name is FIXED by the lettered-sibling rule — `ADR-022b` (`docs/adr/README.md:3`) — because ADR-022 is `accepted` and ADR-022a exists; `ADR-022b` is free at the current tree. It is NOT "the next free ADR number" (that would be ADR-039). If another lane were to cut an ADR-022b concurrently, THIS ticket re-checks the path before the ADR lane starts and escalates the collision to the Supervisor rather than renaming silently.
- **Post-acceptance build handoff — the child tickets this ADR's outcome implies.** Each of the five consumed interfaces' BUILDS is a child ticket cut **after the user accepts ADR-022b** — never by this ticket and never inside an AC box: (a) the Core `IssueSessionTicket`-class RPC + its proto + its client + the route that calls it (Candidate A only); (b) the gateway core-JWT verification middleware (Candidate A only — **it does not exist at HEAD**, so it is an unowned build, not a re-use); (c) the Core authz surface for the mint-time check (Candidate B1 only — a new **surface**, not a new **capability**: Core already validates a presented Core JWT on `FetchWrappedKeys` — `apps/core/internal/server/auth_grpc.go:395`, claim validation at `:406` — and on `StoreWrappedKeys` — `:649`, claim validation at `:697`); (d) the prod key-material delivery — issuance, distribution, rotation, and, if the ADR picks asymmetric + JWKS, the JWKS endpoint (which does not exist at HEAD); (e) the `G-SIGNAL-AUTH-PROVENANCE` numeric bounds, whose owner is `backend-auth` (consulted on this ticket, NOT a verdict giver). **Owner:** the ADR's implementer lane records these children when the user accepts. **Trigger:** the user's `accepted` decision. Until then, production join traffic stays at the dev/test-vector posture.
- User acceptance is the unlock for implementation; the ask is recorded in the session log (owned by the Supervisor) when the ADR promotes to `reviewed`.
