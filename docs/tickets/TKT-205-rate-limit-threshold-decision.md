# Ticket: Rate-limit threshold decision — product sign-off on L1–L5

- **Type:** research
- **Priority:** P3
- **Tags:** security, research, design
- **Status:** done
- **Responsible agent:** product (decision owner — the `product` agent drafts per `.opencode/agents/product.md` / AGENTS.md:46, the judgment is a human input; this file is bookkeeping by project-manager)
- **Created:** 2026-10-02
- **Decision (owner, data source, deadline):** recorded once, authoritatively, in `## 1. Decision inputs` — the five asks product is answering are in `## Scope`, the answers land in `## 1` + `## 2`
- **Sealed reference (never rewrite):** TKT-147 §2 — `docs/tickets/TKT-147-availability-query-hardening.md:76-96` (L1–L5 table `:80-86`, PROPOSED caveat `:94-96`, status caveat `:5`, residual risk `:298`)
- **Named handoff:** TKT-153 — close gate recorded in its 2026-09-24 decision row ("acceptance still gated on threshold/product pins"); handoff owner: **backend-lead** (TKT-153 DRI). See `### Handoff to TKT-153` under Scope.
- **Related, no overlap (cross-linked, not duplicated):** TKT-164 (`slot_duration_minutes` floor — a different product value; `draft`) and TKT-165 (authenticated-IP velocity — a fraud-layer signal TKT-153 already recorded as explicitly non-blocking; `draft`)
- **Linked sessions:** `docs/sessions/2026-10-02.md` — filing recorded at :51/:67/:114/:198-212 there; this filing is bookkeeping, the session log stays outside this ticket's file scope.

## Goal

Every availability-query rate-limit tier (L1–L5) carries a recorded, reasoned product sign-off on its
sustained (60s) and burst (10s) value — with the evidence that decided it, the data source it was read
from, and a decision deadline — so the values stop carrying the PROPOSED-pending-product label they
have held since TKT-147 and TKT-153's close gate gets its pinned input.

## Background / context

- **The decision has never been made.** TKT-147 §2 is headed *"Rate-limit spec (PROPOSED thresholds —
  pending product; see decision (c))"*; its decision (c) row records the L1–L5 values as
  *"all PROPOSED-pending-product"* and states product *"must confirm against picker-prefetch fan-out;
  burst tier (not sustained) is the knob if prefetch exceeds 15/10s"* (`:276`). TKT-147 `:5` closes
  `done` with *"thresholds + anonymous tier pending product input, values PROPOSED not final"*, and
  `:298` still carries *"needs product input on ceilings"*. TKT-153 `:51-52` instructs
  *"Threshold values stay PROPOSED-pending-product — do not retune silently"*, and its 2026-09-24 row
  gates acceptance on *"threshold/product pins"*. A grep of `docs/tickets/` on 2026-10-02 finds **no
  product sign-off** for these values anywhere — the only "product input/sign-off" hits are TKT-142
  (timeout default, explicitly left OPEN), TKT-164 and TKT-165.
- **TKT-147 is a sealed closed record.** It is referenced here, never rewritten; the decision lands in
  this file.
- **The unpinned values are already compiled in, not merely documented.**
  `apps/core/internal/availability/ports.go:40-43` — `ConsumerSustainedLimit = 60`,
  `ConsumerBurstLimit = 15`, `OwnerSustainedLimit = 120`, `OwnerBurstLimit = 30`; windows at `:51-52`
  (`SustainedWindow = time.Minute`, `BurstWindow = 10 * time.Second`), whose own comment calls them
  *"the two proposed fixed-window tiers"*. So the undecided numbers are already the live defaults.
- **Only L1 and the L3/L4 owner tier are expressible today.** The frozen counter port
  `Incr(kid, sub, ttl)` has no provider and no source-IP dimension, so TKT-153's 2026-09-25
  port-tension decision deferred **L2** (per-caller-per-provider) and **L5** (anonymous by IP);
  anonymous requests get 401 with no counter (NT-Q5). Confirmed in tree: `ports.go:40-43` declares no
  L2 or L5 constant.
- **There is no production analytics for this endpoint — yet.** TKT-147 `:45-47` proved no availability
  query handler existed; TKT-153 built the first one and it has never served production traffic. So
  "confirm against analytics" is only partly satisfiable today: the honest pre-launch basis is the
  projected picker fan-out from the TKT-155b UX model plus TKT-153's recorded measurements. Real
  telemetry exists as a *named* series — `csprng_availability_valkey_eviction_reset_observed_total`
  (`apps/core/internal/availability/audit.go:414,446`, exposed on core `/metrics`) plus availability
  audit `rate`-outcome events — but only once the endpoint carries traffic.

## Scope

- In scope:
  - The decision itself: for each of L1–L5, **confirm or revise** the sustained (60s) and burst (10s)
    value, recorded in `## 2` with the evidence behind it.
  - The named data source, query date, decision owner, and decision deadline (`## 1`).
  - A per-tier disposition (`unchanged` / `revised`), and — for any tier whose observed burst breached
    its burst ceiling — an explicit burst-not-sustained notation, per TKT-147 `:94-96`.
  - The post-launch confirmation trigger: the named metric/audit source a later reviewer will read, so
    this decision cannot rot into "we'll check later".
- Out of scope / non-goals:
  - **Changing any Go constant.** The `ports.go:40-43` sync is a named handoff to backend-api (below),
    not work in this ticket — this ticket changes no product code.
  - Restating, correcting, or amending TKT-147 §2 (sealed) — reference only.
  - The counter-port amendment that would make L2/L5 expressible (separate ticket). This ticket only
    pins their values so that amendment lands with numbers instead of blank fields.
  - `slot_duration_minutes` floor (TKT-164) and authenticated-IP velocity (TKT-165) — adjacent product
    values, different decisions, cross-linked above, deliberately not duplicated here.
  - Pagination caps P1–P6, authZ matrix A1–A7, export refusal E1–E6 — already ratified in TKT-147 §§3–5.
- The decision owner is asked five questions; each answer is evidence-shaped, not a preference:
  1. **Picker prefetch fan-out (drives L1-burst).** How many availability queries does *one* user
     action — a range change, a month-grid render — issue against the implemented TKT-155b picker? The
     15/10s burst tier is only safe if the worst-case fan-out per 10s per caller is ≤15; if it is not,
     TKT-147 `:96` says the fix is L1-*burst*, not sustained.
  2. **Per-target fairness (drives L2 30/min + 8/10s).** Does any legitimate flow issue >30
     queries/min against a *single* provider — a provider-own console grid, a comparison view fanning
     out across weeks?
  3. **Owner/admin headroom (drives L3/L4 120/min + 30/10s).** Does the owner console or the platform
     admin grid exceed that — auto-refresh, bulk reschedule, a moderation sweep?
  4. **Is L5 still wanted (10/min, no burst tier)?** Anonymous requests are 401 with no counter today
     (TKT-153 NT-Q5). Does product still want a source-IP bucket for probe-blunting once the dimension
     exists, at 10/min, or should L5 be dropped as costless-but-inert while it has no counter?
  5. **Wrongful-429 UX.** When a legitimate caller hits a ceiling, does product prefer a higher
     ceiling, a client that honours `Retry-After` (TKT-153 pins a fixed 60s), or an elevated tier for
     support tooling? TKT-147 defines no bypass/elevated tier; that is itself a value decision.

### Handoff to TKT-153 (named, with owner — deliberately NOT an AC)

TKT-153 (`docs/tickets/TKT-153-query-hardening-build.md`, owner **backend-lead** as DRI) recorded its
close gate in its 2026-09-24 decision row: *"acceptance still gated on threshold/product pins"*. This
ticket supplies that pin. When `## 2` below is populated, backend-lead:

1. appends a decision-log row to TKT-153 citing `TKT-205 §2` (TKT-153 stays `in-progress` until
   backend-lead owns the close — this ticket does not flip it);
2. records any constant change there and applies it at `apps/core/internal/availability/ports.go:40-43`
   — TKT-153 `:51-52` forbids a silent retune, so the change is logged in TKT-153, not here.

Nothing in this ticket's ACs depends on TKT-153, and no TKT-153 edit is made from this file (a
parallel agent owns that ticket).

## Prerequisites

The decision leg below needs no live infra. The **post-launch** confirmation leg does:

- **WHAT:** a deployed core serving the availability query endpoint with real traffic, reading
  `csprng_availability_valkey_eviction_reset_observed_total` on the core `/metrics` endpoint
  (`apps/core/internal/availability/audit.go:414,446`; core's HTTP port serves probes/metrics only per
  TKT-049:75) plus the availability audit `rate`-outcome events.
- **HOW:** `curl -s http://<core-host>:8080/metrics | grep csprng_availability_valkey` (or the
  Grafana/Prometheus stack from TKT-014/TKT-015).
- **WHO:** devops-deploy provisions the venue; devops-qa asserts it is reachable.
- **STOP LINE:** if no environment carries traffic on this endpoint, the decision leg proceeds on the
  pre-launch basis and the post-launch leg is recorded as **not yet readable**, with the missing path
  named. Never fabricate a series, never quote a source that returns no rows, never read an absent
  metric as a zero-burst observation.

## Plan

1. Decision owner fills the four fields in `## 1` (data source, queried-on date, owner, deadline).
2. Record per-tier observed figures in `## 2` (Observed) — including `no production source exists yet`
   where that is the truth.
3. Record the confirm/revise value per tier in `## 2` (Values) with its disposition.
4. Append the decision-log row with reasoning **and** rejected alternatives — a decision without
   reasoning is incomplete.
5. backend-lead performs the handoff above; devops-deploy/devops-qa stand up the post-launch venue.

## 1. Decision inputs

_(fill all four; each is probed by an AC below)_

- **Data source:** pre-launch basis only — TKT-147:88-96 browsing-pattern derivation plus TKT-153:148-154 hermetic figures; production source: none readable yet — missing path: a deployed core serving the availability query endpoint with real traffic, read via core /metrics (see Post-launch confirmation)
- **Queried on:** 2026-10-02
- **Decision owner:** product (draft in this ticket — judgment input per TKT-206b:5; human ratification due 2026-10-16)
- **Decision deadline:** 2026-10-16
- **Post-launch confirmation:** series csprng_availability_valkey_eviction_reset_observed_total on core /metrics (audit.go:414,446) plus availability audit rate-outcome events; trigger: first production week of availability-query traffic, then re-read per-tier p95 sustained and burst and confirm or revise in a new dated row; until any environment carries traffic: not yet readable — devops-deploy provisions the venue and devops-qa asserts reachability

## 2. Observed evidence and values

### Observed (per tier, read from the `## 1` source)

_(one row per tier; `| L1 observed |` form is required by the AC probe)_

| Tier observed | Observed sustained req/min (p95) | Observed burst req/10s (p95) | Ceiling breached? |
| ------------- | -------------------------------- | ---------------------------- | ----------------- |
| L1 observed   | not yet readable — no production traffic (endpoint never served production per TKT-147:45-47) | not yet readable — no production traffic | no — nothing to breach; hermetic figures only (TKT-153:148-154) |
| L2 observed   | not yet readable — no production traffic; tier not expressible on the frozen port (TKT-153:100) | not yet readable — no production traffic | no — nothing to breach |
| L3 observed   | not yet readable — no production traffic | not yet readable — no production traffic | no — nothing to breach |
| L4 observed   | not yet readable — no production traffic | not yet readable — no production traffic | no — nothing to breach |
| L5 observed   | not applicable — tier withdrawn per ADR-028 D9, mirrored TKT-206a N1; no counter exists (401-always per TKT-153:105) | not applicable — no burst tier ever defined (TKT-147:86) | no — a withdrawn tier cannot breach |

Note: the only measured figures anywhere are hermetic, not tier observations — TKT-153:148-154 (single-counter fake p95 680ns over 128 samples against the 50ms evidence budget at ports.go:57-59; 8610 rows in 7.58ms generation; live-Valkey PING/INCR/TTL path PASS). No per-tier request-rate observation exists, and none is asserted here. Any future count read off Valkey is approximate under allkeys-lru early eviction per ADR-023:108 and must say so. No absent metric is read as a zero-burst observation.

### Values (L1–L5 — confirm or revise)

Baseline to revise against is TKT-147 §2 `:80-86` (sealed): L1 60/min + 15/10s, L2 30/min + 8/10s,
L3 120/min + 30/10s, L4 120/min + 30/10s, L5 10/min + no burst tier. Executable in tree today: L1 and
the L3/L4 owner tier only (`ports.go:40-43`).

_(one row per tier; disposition is exactly `unchanged` or `revised`; where a burst ceiling was breached,
the disposition reads `revised (burst raised)` per TKT-147 `:96` — never sustained)_

| Tier | Sustained (60s) | Burst (10s) | Disposition |
| ---- | --------------- | ----------- | ----------- |
| L1    | 60/min | 15/10s | unchanged — TKT-147:88-96 grounding holds (human navigation 5-10 range changes per min, 6-10x headroom); no measured picker-prefetch fan-out exists in TKT-155b (verify — owner frontend-dev); burst-not-sustained rule stands: if prefetch ever exceeds 15 per 10s, raise L1 burst only per TKT-147:96 |
| L2    | 30/min | 8/10s | unchanged — comparison-view grounding holds (about 5 providers briskly per TKT-147:91-93); value pinned now so the TKT-206b port amendment lands with numbers; not yet enforceable on the frozen port per TKT-153:100 |
| L3    | 120/min | 30/10s | unchanged — owner-console headroom at 2x consumer stands; no auto-refresh or bulk-reschedule flow evidenced above it; role selects threshold not key per ADR-028 D3 |
| L4    | 120/min | 30/10s | unchanged — same headroom as L3; admin sweep flows unevidenced above 120 per min; role selects threshold not key per ADR-028 D3 |
| L5    | 10/min (record only — withdrawn, not enforced) | no burst tier (withdrawn) | unchanged — value retained as record against baseline TKT-147:80-86; tier withdrawn from this endpoint per ADR-028 D9 accepted 2026-10-02 and mirrored TKT-206a N1; any edge-quota desire is new scope, not a threshold here |

## Decision log (reasoning required)

Every material decision is recorded here WITH its reasoning; a decision without reasoning is
incomplete. The ratification row is appended by the decision owner when `## 2` is populated.

| Date       | Decision                                    | Reasoning                                                                 | Alternatives rejected (and why) |
| ---------- | ------------------------------------------- | ------------------------------------------------------------------------ | -------------------------------- |
| <YYYY-MM-DD> | <the confirm/revise decision per tier>     | <evidence + why>                                                         | <other values considered>         |
| 2026-10-02 | Filed as a standalone decision ticket instead of folding the decision into TKT-153 | TKT-153 `:51-52` forbids a silent retune and its 2026-09-24 row makes threshold pins a close gate; folding the ask into the build ticket would put the decision in the hands of the lane that must obey it, and TKT-147 is sealed. A separate one-lane ticket gives the ask an owner (product), a deadline, and a close bar that is a recorded artifact. | Leave the ask inside TKT-153 (rejected: no named decision owner, no deadline, and the build agent would be ratifying its own ceilings) |
| 2026-10-02 | Type `research`, tags `security, research, design` from the shared vocabulary (`docs/tickets/README.md:5`) | The deliverable is an evidence record plus a pinned decision, with no code of its own (the constant sync is a handoff), which is what `research` marks in this taxonomy — precedent TKT-114 (an evaluate-and-choose decision, `research`). `product` is **not** a member of the shared tag vocabulary, so the product ownership fact is carried in the `Decision owner` header line and Scope rather than as a tag. | `feature` (rejected: implies a code deliverable this ticket does not own); tag `product` (rejected: outside the shared vocabulary — inventing a tag is an index-taxonomy change, not this filing's job) |
| 2026-10-02 | Correct `:6` roster premise — the `product` agent exists, so it drafts and the human ratifies | `:6` stated the roster has no `product` agent, which is stale: `.opencode/agents/product.md` exists and AGENTS.md:46 rows it (verified 2026-10-02 in the TKT-205 start-readiness review, `docs/sessions/2026-10-02.md:298/302`). The decision still needs a human input per TKT-206b:5, so the correction only moves the draft work to the live agent and leaves ownership, deadline, and human-ratification unchanged. | Keep the stale "no product agent" line (rejected: factually wrong and would misroute the wave-2 draft); record product ownership as a tag (rejected: `product` is outside the shared tag vocabulary per the 2026-10-02 row above) |
| 2026-10-02 | Draft: confirm L1–L4 values unchanged, record L5 withdrawn — L1 60 per min plus 15 per 10s, L2 30 per min plus 8 per 10s, L3/L4 120 per min plus 30 per 10s, L5 10 per min record-only withdrawn | Pre-launch basis is the only honest one: no production handler traffic exists (TKT-147:45-47; TKT-153 built the first handler, hermetic figures only at TKT-153:148-154), and TKT-155b records no measured prefetch fan-out, so the TKT-147:88-96 derivation stands unrefuted — human navigation at 5-10 range changes per min keeps 6-10x headroom at L1, comparison views stay inside L2, owner and admin consoles stay inside L3/L4. Counts stay approximate under allkeys-lru eviction per ADR-023:108. L5 is withdrawn per ADR-028 D9 (accepted 2026-10-02, mirrored TKT-206a N1), so its row is record-only. Ratification stays a human gate due 2026-10-16 per TKT-206b:5 — that human-gate row is not written here. | Raise L1 sustained instead of burst (rejected: TKT-147:96 pins burst as the knob); lower any ceiling pre-launch without traffic evidence (rejected: unevidenced tightening risks degrading legitimate browsing, the TKT-153:171 open risk); keep L5 as an enforceable tier (rejected: ADR-028 D9 withdrew it — no IP seam exists, 401-always is normative, and an edge quota is new scope); invent a prefetch fan-out number (rejected: fabrication — ships as verify owned by frontend-dev via TKT-155b) |
| 2026-10-02 | Draft ruling on wrongful-429 UX (ask 5): Retry-After-honouring client first; no pre-launch ceiling raise; no elevated or bypass tier | Settled mechanics are recorded, not re-decided: post-build Retry-After is PTTL-derived per ADR-028 D5, and the fixed 60s stands for unavailable-only per TKT-153:104, truthful in the unsafe direction only per ADR-028 D5. The genuine preference needs no traffic to settle: with ceilings unbreached by any observed flow, raising them would spend enumeration defense for no evidenced UX gain, while a honouring client turns a 429 into a short wait. A bypass or elevated tier does not exist in TKT-147 and would be a new authZ surface needing its own ticket and review. | Higher ceilings now (rejected: no breached flow evidences the need; weakens the L1/L2 enumeration defense); fixed-60s-forever for rate-limited replies (rejected: ADR-028 D5 already rules PTTL-derived once TKT-206b lands — re-deciding settled mechanics); support-tooling elevated tier in this ticket (rejected: new surface, needs its own scope and threat review, not a threshold row) |
| 2026-10-02 | Ratified as drafted (human): L1–L4 confirmed unchanged, L5 recorded withdrawn per ADR-028 D9, wrongful-429 Retry-After-client-first with no bypass tier | User reviewed the product-draft evidence and reasoning (pre-launch basis TKT-147:88-96 plus TKT-153:148-154 hermetic, ADR-028 D9/D5, ADR-023:108 approximation) and accepted it without revision, 14 days before the 2026-10-16 deadline; values stay enforced interim defaults until the backend-lead TKT-153 handoff lands | Revised values for any tier (none requested — accepted as drafted); deferring to deadline (rejected: evidence sufficient and TKT-153's pin gate is the downstream unblock); pinning L5 as enforceable (rejected: stands withdrawn per ADR-028 D9) |
| 2026-10-02 | Close: 7/7 AC bars green, ratified, handoff landed — ticket done | All 7 bars re-run verbatim green pre-close (AC1 `4`, AC2 `5`, AC3 `5`, AC4 `5`, AC5 zero matches, AC6 `1`, AC7 exit `0`); human ratification 2026-10-02 as drafted stands; handoff `422dc6a` landed on TKT-153 as a no-op pin row (1 insertion, TKT-153 untouched otherwise); commits made `612d350` (PM repairs), `4f69906` (product draft), `457a5b0` (ratification), `422dc6a` (TKT-153 handoff). Decision recorded + ratified + pinned downstream; nothing further this ticket owns — post-launch confirmation is a future reviewer's trigger, not open work | Leave open until post-launch readings (rejected: Prerequisites STOP LINE defines `not yet readable` as the valid terminal state pre-launch; holding open adds no information) |

## Acceptance criteria

Per the AC STANDARD rules 1–3: each AC is one checkable outcome with its own runnable pass bar, no AC is
satisfiable only by opening another ticket, and none requires a manual/eyeball check. The judgment
(product's answer to the five asks) is human input and is deliberately *not* agent-verifiable; the bars
below therefore probe the **recorded artifact**, never the correctness of the opinion.

- [x] Decision-inputs block is complete: all four required fields carry a real value (no unfilled
  placeholder). Bar:
  `rg -c '^- \*\*(Data source|Queried on|Decision owner|Decision deadline):\*\* [^<\s]' docs/tickets/TKT-205-rate-limit-threshold-decision.md`
      → expected `4`, exit `0`.
- [x] Observed-evidence table has exactly one **filled** row per tier L1–L5. Bar:
  `rg '^\| L[1-5] observed +\|' docs/tickets/TKT-205-rate-limit-threshold-decision.md | rg -vc '<'` → expected `5`, exit `0`.
- [x] Values table has exactly one **filled** row per tier L1–L5. Bar:
  `rg '^\| L[1-5] +\|' docs/tickets/TKT-205-rate-limit-threshold-decision.md | rg -vc '<'` → expected `5`, exit `0`.
- [x] Every filled tier row carries a disposition of `unchanged` or `revised`. Bar:
  `rg '^\| L[1-5] +\|' docs/tickets/TKT-205-rate-limit-threshold-decision.md | rg -v '<' | rg -c '(unchanged|revised)'`
      → expected `5`, exit `0`.
- [x] `## 2` carries no provisional marker and no leftover placeholder — no `PROPOSED`, no
      `pending product`, no `<value>`/`<unchanged` (a tier left in that state is not decided, which is
      what this ticket exists to end). Cite the baseline by line (`TKT-147:80-86`), never by its
      provisional label — the bar forbids that word anywhere in the slice. Bar:
  `awk '/^## 2\./,/^## Decision log/' docs/tickets/TKT-205-rate-limit-threshold-decision.md | rg -c 'PROPOSED|pending product|<value>|<unchanged'`
      → expected no output and exit `1` (zero matches).
- [x] The ratification is recorded as its own dated decision-log row, not only as table values. Bar:
  `rg -c '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| .*[Rr]atified' docs/tickets/TKT-205-rate-limit-threshold-decision.md`
      → expected a count of `1` or more, exit `0`.
- [x] Post-launch confirmation names the source a later reviewer will read (or records
      `not yet readable` + the missing path). Bar:
  `rg -q '^- \*\*Post-launch confirmation:\*\* [^<\s]' docs/tickets/TKT-205-rate-limit-threshold-decision.md` → expected exit `0`.

## Verification

Product draft recorded 2026-10-02; human ratified as drafted 2026-10-02 (AC6 probed PASS below). Bars run verbatim:

- AC1: `rg -c '^- \*\*(Data source|Queried on|Decision owner|Decision deadline):\*\* [^<\s]' ...` → `4`, exit `0`. PASS, ticked.
- AC2: `rg '^\| L[1-5] observed +\|' ... | rg -vc '<'` → `5`, exit `0`. PASS, ticked.
- AC3: `rg '^\| L[1-5] +\|' ... | rg -vc '<'` → `5`, exit `0`. PASS, ticked.
- AC4: `rg '^\| L[1-5] +\|' ... | rg -v '<' | rg -c '(unchanged|revised)'` → `5`, exit `0`. PASS, ticked.
- AC5: `awk '/^## 2\./,/^## Decision log/' ... | rg -c 'PROPOSED|pending product|<value>|<unchanged'` → no output, exit `1` (zero matches). PASS, ticked.
- AC6: `rg -c '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| .*[Rr]atified' ...` → `1`, exit `0` (human ratification row 2026-10-02). PASS, ticked.
- AC7: `rg -q '^- \*\*Post-launch confirmation:\*\* [^<\s]' ...` → exit `0`. PASS, ticked.
- Index row check (`rg -n 'TKT-205' docs/tickets/README.md`): one row at `:222`, status `in-progress` matching this ticket (flipped `79e3799`).

## Risks / open questions

- **Deadline slip.** Trigger: 2026-10-16 passes with `## 2` unpopulated. Interim posture is explicit —
  the TKT-147 baseline values stay the enforced defaults at `ports.go:40-43`, no silent retune
  (TKT-153 `:51-52`), and TKT-153 stays `in-progress` with its gate recorded. Re-baselining is
  allowed only as a **new dated decision-log row** (visible action, never a silent slip). Escalation
  ask owner: backend-lead (TKT-153 DRI); decision owner: product.
- **Decision/code drift.** The constants are already live: a revision here that backend-lead's TKT-153
  handoff does not land leaves code and decision silently disagreeing. Mitigation: the handoff names
  the constant, file, and line so the sync is traceable to one row.
- **L2/L5 are not enforceable yet.** Pinning their values does not make them shipped controls — the
  frozen `Incr(kid, sub, ttl)` port has no provider/source-IP dimension. Owners: architect (port
  contract) + backend-api (amendment). Recorded here so product's answer for L2/L5 is not mistaken for
  a deployed limit; a value pinned now makes that amendment cheaper, not redundant.
- **Valkey counts are approximate.** ADR-023 `:108` — `allkeys-lru` with RDB off evicts early, so
  counters reset before the window (never exact); `csprng_availability_valkey_eviction_reset_observed_total`
  is the visibility signal. Any decision resting on observed counts must state this approximation.
- **No production source today.** If product declines to decide on the pre-launch basis *and* no traffic
  exists, the values stay PROPOSED and TKT-153 cannot close — that is the intended no-surprise
  consequence, not a bug to be smoothed over.
- **Open question for product:** does the L5 blind figure matter at all while anonymous requests are 401
  with no counter (ask 4)? A value for a tier that cannot fire is a false sense of coverage.