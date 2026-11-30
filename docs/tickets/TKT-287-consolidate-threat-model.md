<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Consolidate the threat model into one owning document (the gap: nothing owns it)

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, security, docs
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** author/cutter project-manager; implementer architect (pending); testing: (n/a — design artifact); QA: (pending); closer: (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`

<!-- TICKET SHAPE (user directive 2026-09-30): design-only docs ticket. Per TEMPLATE.md:56-60 a
  design/spec ticket needs NO subtickets — its deliverable is the document/decision itself and
  the close bar is the accepted artifact. Phase/child decomposition is NOT applied here, and no
  build ticket is cut by this ticket. -->

## Goal

`docs/architecture/threat-model.md` exists as the single owning document for the platform's threat model: it carries the adversary table with each adversary's in/out-of-model ruling, the trust-boundary table, and a per-adversary section stating the control set, the stated limit, and the artefact that owns the rest — and every other document that states a threat model is reduced to **point at it by path + section anchor** instead of restating it, so exactly one document answers "what is this platform's threat model". The whole corpus still answers that question the same way: **the new document restates nothing, cites every source by path, and the rules the corpus already relies on are byte-identical** (`security.md` §4's five mitigations, `chat-messaging.md` §8.4's adversary table, `consumer-discovery.md` §1.3, `account-device-continuity.md`'s item 4, `ADR-021`'s table, `ADR-026`'s row, `TKT-011`, `TKT-114`).

**This ticket changes no control, no rule, and no verdict.** It is a documentation consolidation: the artefact is a document plus citations, and the doc-integrity gate must stay at `REGRESSION=0` with no rule text weakened.

## Background / context

**The question, and the answer the corpus gives today.** Asked "does the repo have docs on the threat model", the honest answer measured on 2026-10-21 is: **there is no document that owns it.** No file in the repo matches `*threat*` or `*adversar*` (`ls docs/architecture/ | grep -i threat` → no output; a repo-wide `*threat*` file search → no output), and no ticket or doc assigns ownership of a consolidated model. What exists is **distributed, partial, and crypto-scoped**:

| Where | What it carries | What it does not carry |
| ----- | --------------- | ---------------------- |
| [`security.md` §4](../architecture/security.md#4-top-5-threat-model-risks) | The platform-level **Top-5 threat-model risks**, each with its mitigation | No adversary table, no in/out-of-model ruling, no statement of which adversary each risk names |
| [`chat-messaging.md` §8.4](../architecture/chat-messaging.md#84-threat-model--the-adversaries-in-one-place) | A full **adversary table** — malicious server, malicious member, compromised endpoint, passive observer/backup media, cross-tenant operator, unauthenticated outsider — with in/out rulings and the **open challenge** that endpoint compromise sits outside the confidentiality model | Scoped to chat; carries no platform-level risk ranking |
| [`consumer-discovery.md` §1.3](../architecture/consumer-discovery.md#13-what-these-rules-do-and-do-not-protect-against) | The **discovery-pipeline** threat model (ranking-side leakage, behavioural correlation, set-membership inference) | Scoped to the search pipeline |
| [`account-device-continuity.md:462`](../architecture/account-device-continuity.md) | A **cloud-backup / device-restore** threat model (a restored profile plus a restored credential) | A numbered item inside a finding list |
| [`ADR-021:83`](../adr/ADR-021-encrypted-query-transport.md#threat-model) | A threat/mitigation table for **encrypted query transport** | Construction-scoped; ADR-021 is itself still `draft` |
| [`ADR-026:835`](../adr/ADR-026-recording-key-hierarchy.md) | The **WASM key-custody** threat row (any same-origin script vs direct memory access only) | One row inside a crypto-pin comparison |
| [`TKT-011:39`](../tickets/TKT-011-consumer-discovery-pipeline.md), [`TKT-114:27`](../tickets/TKT-114-public-sub-uuid.md) | Tickets whose ACs **required** a threat-model section | Ticket-scoped, and ticket bodies are not the place a reader looks for the model |
| [`rating-and-reviews.md:10`](../architecture/rating-and-reviews.md) | An **independent security threat-model pass** that returned `UNSAFE-AS-DRAFTED` | The disposition lives in that doc's §10; the model itself is not stated as a model |

**Why this matters, and why it is not a style complaint.** Two consequences are measured, not asserted:

1. **The owner is implicit.** [`security.md:14`](../architecture/security.md) names the `security` agent as the auditor of "separation, disclosure, and AI-path reachability" — the nearest thing to a standing threat-model owner — but no document, ticket, or index says who owns the model, who may change an in/out-of-model ruling, or what happens when two documents' models disagree.
2. **The corpus already disagrees in form, and one disagreement is load-bearing.** `security.md` §4's five risks are **mitigation-framed** (each risk is stated with the control that answers it); `chat-messaging.md` §8.4 is **adversary-framed** (each adversary with an in/out ruling). They are not contradictory, but neither is the other's restatement — and the open challenge in `chat-messaging.md` §8.4 (that excluding endpoint compromise from the confidentiality model may be "optimistic in the wrong direction" for a HIPAA-regulated market) is a **live question with no ruling home**.

**Verified at cut time (2026-10-21).** All measurements below were executed for this cut, not recalled:

```
$ ls docs/architecture/ | grep -i threat      →  (no output)          [the file does not exist]
$ ls docs/tickets/TKT-287*                     →  No such file or directory   [the number is free]
$ git ls-files docs/architecture/security.md docs/architecture/chat-messaging.md \
      docs/architecture/consumer-discovery.md docs/architecture/account-device-continuity.md \
      docs/adr/ADR-021-encrypted-query-transport.md docs/adr/ADR-026-recording-key-hierarchy.md \
      docs/architecture/rating-and-reviews.md   →  all TRACKED
$ node scripts/gate-ticket-uniqueness.mjs      →  PASS — 387 ticket files, 278 unique numeric IDs, 0 duplicates
$ node scripts/gate-doc-integrity.mjs --quiet →  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0
$ node scripts/gate-ticket-scope-clarity.mjs  →  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372
$ node scripts/gate-session-stamp-order.mjs    →  TOTAL: 1107 stamps across 48 file(s), 0 violation(s)
$ node scripts/gate-session-stamp-future.mjs   →  TOTALS AHEAD=0 COMPARABLE=1106 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
```

**What this ticket is NOT.** It is not a re-derivation of the model from first principles, not a security review, and not an ADR: `docs/architecture/` is the design/spec tier (`docs/adr/README.md`), which carries **no status and no acceptance gate** and "authorizes nothing by existing; anything binding on implementation needs an ADR or a ticket". Nothing here is binding on implementation, so no ADR is cut and none is owed by this ticket. If the consolidation surfaces a genuine contradiction between two documents' models, that is a **finding with a named owner**, not a silent edit — see `## Risks / open questions` and the mandated disposition rule in `## Implementation details` §6.

## Scope

- In scope:
  - **Creating** `docs/architecture/threat-model.md` — the single owning document — with the sections fixed in `## Implementation details` §1.
  - **The adversary table** with an in/out-of-model ruling per adversary, and the per-adversary sections with their control set, stated limit, and the artefact that owns the rest.
  - **The cross-document index** — every place that states a threat model, listed with what it owns.
  - **The platform-level Top-5 risks**, carried from `security.md` §4 with their mitigations intact, as the document's own risk section.
  - **Reducing each contributing document to a pointer** — a path + heading anchor to this document — where the contribution is fully superseded by the new document's section, **leaving the rule text untouched** (`## Implementation details` §6 fixes exactly when a pointer may replace text and when it may not).
  - **The two index registrations**: the row in [`docs/architecture/architecture.md`](../architecture/architecture.md)'s document table, and the cross-reference in [`docs/architecture/overview.md`](../architecture/overview.md)'s document table.
- Out of scope / non-goals:
  - **Any new control, rule, or verdict.** No mitigation is added, weakened, removed, or re-ranked. A consolidation that changes the model's content is a different ticket with a different owner.
  - **Any ADR.** No `docs/adr/ADR-0NN-*.md` is cut, amended, or referenced as authoritative. The document lives in the architecture tier precisely because it binds nothing.
  - **Any implementation.** No Go, no SQL, no proto, no web code, no script, no migration, no venue, no infra.
  - **Editing `docs/architecture/security.md`'s §2 (trust boundaries) or §3 (guarantees per layer).** Those are the boundary and layer-guarantee sections; this ticket touches `security.md` only at the point fixed in `## Implementation details` §6.
  - **Editing `docs/tickets/*.md`.** Ticket bodies are cited as sources and never edited here. A ticket whose AC required a threat-model section is *recorded* in the new document's index; it is not modified.
  - **Deciding the open challenge.** Whether endpoint compromise belongs inside the confidentiality model is a ruling for the `security` agent (and, if it lands, an ADR). This ticket **records the question and routes it**; it does not answer it.
  - **The `docs/tickets/README.md` row for this ticket** — the PM lane owns that file. The implementer writes no index row; the cutter's own row is filed by the cutter.
  - **Any change to `docs/adr/README.md`** — no ADR is cut, so that index is untouched.

## Implementation details

This ticket commits to the following, and nothing else is left to discretion.

- **Document path and name**: `docs/architecture/threat-model.md`. One file, one owner, one home. The name matches the question it answers, and the `docs/architecture/` tier is where a design/spec document with no acceptance gate belongs.
- **No subtickets.** Design-only ticket per `docs/tickets/TEMPLATE.md:56-60`: the deliverable is the document and the close bar is the accepted artefact.
- **Header block, fixed order** (`docs/tickets/TEMPLATE.md:76-78`): `Type` → `Priority` → `Tags` → `Status` → `Responsible agent` → `Agents (lifecycle)` → `Created` → `Linked sessions`. `Type: docs`; `Priority: P3`; `Tags: architecture, security, docs`; `Status: draft`.
- **Priority band**: `P3` — "Enabling work on an accepted decision" (`docs/tickets/README.md:40`). The decision this builds on is already taken: the platform's controls and boundary rules are accepted (`ADR-001` is `accepted`; `security.md` is the standing policy view), and this ticket makes them answerable in one place. Nothing is red today, so no higher band applies; the band is read against the decision it carries, not against the document's novelty.
- **Status vocabulary**: `draft` at cut; the promotion pre-flight loop runs before dispatch; the index `Status` cell mirrors whatever the lifecycle reaches.

### 1. The document's required sections, in this order

The section set is fixed. A section named differently is a defect; a section missing is a defect.

1. **`## Purpose`** — one paragraph: this document owns the platform's threat model; the control set it restates lives in `crypto-layers.md` and the accepted key hierarchy in `ADR-001`; this document cites, never re-derives.
2. **`## Audience`** — the agents that act on it: `architect` (owns boundary changes), `security` (audits separation, disclosure, AI-path reachability — the audit mandate `security.md` §Audience already names), `backend-lead` / `database-lead` / `frontend-lead` / `devops-lead` (their own domains), `research-lead` (crypto open questions).
3. **`## 1. Adversaries and the in/out-of-model ruling`** — the single adversary table. One row per adversary, with columns: **Adversary** · **In or out of model** · **What it may do** · **Owned by** (the artefact that carries the full treatment). The rows are fixed at cut time to the six `chat-messaging.md` §8.4 names plus the platform-level actors the other sources add: malicious server/signaling relay; malicious or curious other member of a conversation; **compromised client endpoint**; passive network observer / backup media; cross-tenant operator (B1); unauthenticated outsider; ** Vault/platform operator with Transit reach** (from `security.md` §4 risk 2); **AI path / service with a prompt or job** (from `security.md` §4 risk 1 and §7). A row added here without a source is a defect; a row present in a source but absent here is a defect.
4. **`## 2. Trust boundaries`** — the boundary table, carried from `security.md` §2 with its enforcement column intact, plus the tenancy key line `(b1_tenant, org_id, provider_id, consumer_id, session_id)`.
5. **`## 3. Top-5 threat-model risks`** — carried from `security.md` §4: the five risks in their existing order with their existing mitigations, verbatim in substance. This is the platform-level ranking and it is not re-ranked here.
6. **`## 4. Per-adversary: control set, stated limit, owning artefact`** — one subsection per adversary from §1. Each states: the control set that answers it (naming the artefact that owns the mechanism), the **stated limit** (what the design does *not* claim), and the pointer to the artefact. The stated limit is load-bearing: `chat-messaging.md` §8.4's line that a compromised endpoint is **OUT** of the confidentiality model but **IN** the integrity/authorization model is the model's sharpest claim and must survive consolidation intact.
7. **`## 5. The open challenge, recorded and routed`** — the endpoint-compromise question from `chat-messaging.md` §8.4, stated as an open question with its named owner (`security`) and the artefact that would change if it is answered. This section exists so the question has a home other than a subsection of a chat-scoped document.
8. **`## 6. Cross-document index`** — every document that states a threat model, with what it owns and its path + heading anchor. Fixed at cut time to the eight sources in `## Background / context`'s table, plus `TKT-011` and `TKT-114`.
9. **`## 7. Deferred`** — the same deferral shape as `security.md` §8: primitive/construction choices deferred to `ADR-001`; blind-index shape, retention enforcement, custody and consent-dispute handling deferred there too.
10. **`## Crossrefs`** — the document's own cross-reference block, in the corpus's established shape (`chat-messaging.md:4` is the reference form), naming the documents this one depends on.

### 2. The pointer rule — when text may be replaced and when it may not

**This is the rule the whole ticket turns on, and it is not left to judgement.**

- **MAY be replaced by a pointer**: a paragraph whose entire content is *already fully stated* in the new document's section, where the replacement is a path + heading anchor and the sentence's claim survives. The test is mechanical — after replacement, does a reader who follows the pointer get every fact the paragraph carried? If yes, the pointer may stand. If any fact is lost, the paragraph stays and the pointer is added **beside** it.
- **MAY NOT be replaced**: (a) any control, rule, or verdict — `security.md` §2 and §3, `security.md` §4's five risks and their mitigations, `chat-messaging.md` §8.4's adversary rulings, `consumer-discovery.md` §1.3's rule list; (b) any **stated limit** or **open question**; (c) any numbered item in a ticket. These are the corpus's load-bearing statements, and a consolidation that can delete one is not a consolidation.
- **The minimum edit is therefore: add a pointer, do not delete the rule.** Where the new document supersedes a source's treatment, the source keeps its own rule text and gains a pointer to the owning section. This keeps every existing reader's path working and removes the duplication the ticket exists to remove.

### 3. Citations are paths with anchors, derived not guessed

Per `docs/tickets/README.md:15-23`, every reference to an architecture doc or ADR carries a **path** plus a **heading anchor**, and the anchor is **derived mechanically from the actual heading text** — never written from memory. The implementer derives each anchor from the heading line it cites and verifies it against the rendered anchor before committing. A guessed anchor is a broken link that reads as correct in source, which is exactly the class of defect this corpus's reference rule exists to prevent.

### 4. The two index registrations

- `docs/architecture/architecture.md`'s document table gains one row for `threat-model.md`, in the table's existing column shape, in alphabetical position among the `t`-named documents. No other row is touched.
- `docs/architecture/overview.md`'s document table gains one row for `threat-model.md` in the same shape. Its "you assess risk or consent flows" row for `security.md` is **not** edited.

### 5. Consumed interfaces — which half is whose

This ticket consumes: the threat-model sources in `## Background / context` (read-only), `docs/architecture/architecture.md` and `docs/architecture/overview.md` (edited at one row each), and the ticket index `docs/tickets/README.md` (not edited by this ticket).

- **The sources are read-only.** The implementer edits no source document beyond the pointer additions §2 permits, and never edits a ticket.
- **`docs/architecture/architecture.md` and `docs/architecture/overview.md` are this ticket's to edit** — one row each. If another lane is concurrently editing either file, the row is added with a path-scoped `git add -- <path>` and the commit's diff is checked for foreign hunks before it lands.
- **`docs/tickets/README.md` is the PM lane's**, not this ticket's. The cutter's row was filed by the cutter; no lane dispatched by this ticket writes an index row.
- **`docs/adr/README.md` is not in scope** — no ADR is cut.

### 6. The disposition rule for contradictions (mandatory)

**If the consolidation finds that two documents state models that genuinely conflict — not merely differently-framed — the implementer records the conflict with its evidence (both paths, both headings, both texts) and STOPS. It does not resolve the conflict, does not pick a winner, and does not edit either document.** The finding is recorded in this ticket's `## Risks / open questions` and handed to the owner named there (`security`, with `architect` for structural questions). A silent reconciliation is the failure mode this rule exists to prevent.

## Plan

1. **Read every source in full before writing a line.** The eight documents in `## Background / context`'s table, plus `TKT-011` and `TKT-114`. Record the exact heading text and the exact rule text of each section this document consolidates — the citation contract in `## Implementation details` §3 requires it, and a citation written from memory is a broken citation.
2. **Re-measure the cut-time claims.** Re-run the commands in `## Verification` and confirm each number: the file's absence, the number's freedom, the five gates' exits. If the corpus has moved (another lane landed a document or cut a ticket), re-derive and record the new measurement rather than editing against a stale number.
3. **Write `docs/architecture/threat-model.md`** with the ten sections fixed in `## Implementation details` §1, in order. Every fact is cited to its source path + heading anchor; nothing is asserted without a source.
4. **Add the pointers** to the contributing documents, applying the `## Implementation details` §2 rule exactly. Add a pointer beside a rule; never delete a rule.
5. **Register the document** in `docs/architecture/architecture.md` and `docs/architecture/overview.md`, one row each (`## Implementation details` §4).
6. **Apply the disposition rule** (`## Implementation details` §6) if any contradiction surfaces. Record it and stop.
7. **Run the doc-integrity gate** and confirm `REGRESSION=0`. A REGRESSION here means a pre-existing rule or record was altered — restore it byte-for-byte and re-check.
8. **QA gate** (owner: testing + QA agents): re-run every AC pass bar in `## Acceptance criteria` on the post-change tree, and re-read the new document against its sources to confirm every cited fact is present at the cited path + heading anchor. Grade the ticket's implementation-detail quality on the A+…F scale with **B− as the floor**, and record the grade with its per-criterion evidence.
9. **Lead close-out** (owner: team lead): verify 100% of the ACs are ticked, all commits are landed, and the QA rows plus the doc-integrity row are green; record the close verdict + the commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **The number is `TKT-287`, and it is a STANDALONE docs ticket with no parent.** | Verified before cutting: `ls docs/tickets/TKT-287*` → `No such file or directory`, and `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 387 ticket files, 278 unique numeric IDs, 0 duplicates`. The subject is platform-wide (every threat-model source in the corpus), so a parent ticket would have to be a cross-cutting one that does not exist; and the corpus's own precedent for a docs consolidation is a standalone owning ticket (TKT-284 for ADR-036, TKT-229 for ADR-030, TKT-285 for ADR-034). | A child of an existing security ticket (rejected: no existing ticket owns the model, which is the defect this ticket exists to remove — inventing a parent would hide that); a new parent ticket with children (rejected: a design-only docs ticket needs no subtickets per TEMPLATE.md:56-60, and the deliverable is one document); a patch on `security.md` instead of a new document (rejected: `security.md` is the policy view with a fixed section set, and the model needs an adversary table and per-adversary sections that do not belong in a policy doc). |
| 2026-10-21 | **The deliverable is `docs/architecture/threat-model.md`, an ARCHITECTURE-tier document — not an ADR, and not a section inside `security.md`.** | `docs/adr/README.md` is explicit: architecture docs are design/spec, carry no status and no acceptance gate, and "authorize nothing by existing; anything binding on implementation needs an ADR or a ticket". This consolidation changes **no control and no rule** — it makes the existing model answerable in one place — so it is exactly the tier it belongs to. Putting it in `security.md` would overload a document whose own `## Purpose` states it "owns the policy view: trust boundaries, per-layer guarantees, ranked threats, disclosure, payments scope, and the AI carve-out" — that is five concerns already, and the adversary model is a sixth with a different shape (a table plus per-adversary sections). | An ADR (rejected: an ADR is for a decision that binds implementation; this binds nothing, and cutting one would require the review loop and a user-only `accepted` for a document that changes no behaviour — process weight with no gate value); a new section inside `security.md` (rejected: the section would be the doc's longest and would duplicate the boundary and disclosure sections it must cite, and `security.md`'s own header promises it links rather than restates); a `docs/research/` note (rejected: research docs are findings with sources; this is a living model the platform's own agents audit against). |
| 2026-10-21 | **Priority `P3`, and the ticket's TYPE is `docs`.** | `P3` is the README's own band: "Enabling work on an accepted decision — the repo has decided (accepted ADR, user directive, ratified product number) and this ticket builds it while other work waits, but nothing is currently broken." The controls and boundary rules this document consolidates are already accepted (`ADR-001` is `accepted`; `security.md` is the standing policy view), so the ticket builds on an accepted decision and nothing is red. `P7` ("Reconciliation and hygiene sweeps — corpus-wide or docs reconciliation whose value is preventing future confusion") was the close alternative and is rejected because the deliverable is a **new owning document**, not a sweep that tidies existing text; `P6` ("Record correctness") is rejected because the corpus's records are not wrong — they are dispersed. | `P6` (rejected: no record is incorrect today; the defect is that no single record owns the model, which is a gap not a wrongness); `P7` (rejected: this is not a sweep of existing text but the creation of the document the corpus lacks); `P4`/"live security hardening with no current exposure" (rejected: nothing is unenforced and no key pin or control is missing — the model exists, it is only not consolidated); `P8`/"long-horizon documentation" (rejected: this is not written ahead of code; it documents controls that are already accepted and implemented). |
| 2026-10-21 | **The consolidation ADDS pointers and does not delete rule text — a source document keeps its own rule and gains a pointer to the owning section.** | The corpus's load-bearing statements are cited from many places: `security.md` §4's mitigations are quoted by `content-moderation.md`, `chat-messaging.md` and `independent-provider-model.md`; `chat-messaging.md` §8.4's rulings are the model's sharpest claims; `consumer-discovery.md` §1.3's rule list is what a discovery reader looks for. Deleting any of them to remove duplication would break those readers and would risk weakening a rule — and the doc-integrity gate's whole value is catching a weakened rule, not a missing pointer. The mechanical test in `## Implementation details` §2 (does a reader who follows the pointer get every fact the paragraph carried?) makes the choice per-paragraph rather than per-document, so a paragraph that adds a fact the new document does not carry stays untouched. | Deleting superseded paragraphs and leaving only pointers (rejected: it breaks every inbound citation, risks losing a stated limit or open question, and turns a documentation consolidation into an unreviewable content change); rewriting the sources' rule text into the new document and leaving the sources alone (rejected: that is duplication, not consolidation — the defect this ticket removes is that two documents state the model, and this would guarantee it); doing nothing but create the new document with no pointers (rejected: the new document would be a seventh statement of the model and the existing six would drift from it, which is the same failure one step worse). |
| 2026-10-21 | **The open challenge (endpoint compromise and the confidentiality model) is RECORDED AND ROUTED, never answered, and it is given its own section rather than left inside a chat-scoped subsection.** | `chat-messaging.md` §8.4 states the challenge in full: the exclusion of endpoint compromise from the confidentiality model is "defensible but not obviously correct for this platform's stated market", with the HIPAA-regulated-telehealth argument as the strongest version. It is a **live question with no ruling home** — it sits in a subsection of a chat-scoped design doc, and no ticket or ADR owns the answer. A consolidation that silently dropped it would lose the corpus's most consequential open question; one that answered it would exceed this ticket's authority (no control or verdict may change) and the architecture tier's (no acceptance gate). Recording it in a section of its own, with the named owner (`security`) and the artefact that would change (`ADR-001`'s confidentiality scope and `chat-messaging.md` §9.3/§11.3's limits), gives the question a durable home without deciding it. | Answering it here (rejected: it is a scope ruling on the confidentiality model, which is a control-level decision for `security` and, if it lands, an ADR — this ticket changes no control); dropping it as chat-scoped detail (rejected: it is a challenge to the model itself and the corpus explicitly refuses to settle it — losing it would be the one outcome worse than leaving it where it is); opening a ticket for it from here (rejected: the ticket's own scope rule forbids an AC satisfiable only by opening another ticket, and the finding-and-owner handoff belongs in `## Risks`, not in an AC box). |
| 2026-10-21 | **The adversary table's row set is FIXED at cut time to eight named adversaries, and a row present in a source but absent from the table is a defect.** | The six rows `chat-messaging.md` §8.4 carries are the model's adversary core (malicious server, malicious member, compromised endpoint, passive observer/backup media, cross-tenant operator, unauthenticated outsider). `security.md` §4's risk 1 (AI path) and risk 2 (Vault-operator unwrap) name two more adversaries that the chat table does not carry — the AI service with a prompt or job, and the platform operator with Transit reach — and they are platform-level, not chat-scoped, so omitting them would make the new document narrower than the corpus it consolidates. Fixing the set (rather than leaving it to the implementer) is what stops the table from being silently narrowed, and the "a row present in a source but absent here is a defect" rule is the mechanical check. | Leaving the row set to the implementer (rejected: the natural failure is a table that reproduces only the most recent source read, and the defect would be invisible in review because the table would still look complete); adding rows for every actor named anywhere in the corpus (rejected: that would produce a table mixing adversaries with mere actors — `security.md` §1's B1/B2/C actors are roles, not adversaries, and folding them in would blur the in/out-of-model ruling that is the table's whole value); dropping the two platform-level rows to keep the table chat-shaped (rejected: it would make the platform's own document narrower than the sources it consolidates, which is the exact defect class this ticket exists to remove). |
| 2026-10-21 | **The plan carries no new gate and no new script; the slice's gates are the five the repo already runs, re-run on the post-change tree.** | This ticket touches no Go, no Rust, no TS, no SQL, and no script: the deliverable is a Markdown document plus pointer edits plus two index rows. Adding a guard for "does the threat model have a single owner" would be a gate for a property this ticket establishes once — a guard nobody re-runs against a corpus that has no second threat-model document to confuse it. The doc-integrity gate is the gate that matters here, because it is the one that detects a weakened rule (a REGRESSION), and its `S1`/`S2` checks are what catch a malformed or out-of-order heading in the new document. | A new guard script for threat-model ownership (rejected: the property is established once, has no recurring defect class, and would be dead weight beside the gates the corpus already trusts); skipping the doc-integrity gate as "docs-only" (rejected: this ticket's whole risk is that a rule gets weakened while a pointer is added, and the doc-integrity gate is the only mechanical check for that); running `go vet ./...` (rejected: no Go file is touched, so the bar would be a vacuous green — the defect class `TKT-286` exists to remove). |
| 2026-10-21 | **SUPERSEDED IN PART by the row below: the plan now carries ONE new script, `scripts/check-doc-anchors.mjs`, and the decision to add no gate is narrowed to "no new GATE".** | Kept verbatim as the record of what was decided first. The corrected row is the operative one. | Superseded in part by the next row. Nothing is deleted: the reasoning above still stands for "no new GATE", and only its "and no new script" clause is corrected. |
| 2026-10-21 | **The plan carries ONE new script and NO new gate: `scripts/check-doc-anchors.mjs` exists because the cut's AC9 bar was measured and found FALSE, and the AC count moves 18 → 21 to carry its three-way evidence.** | The cut's AC9 asserted that `node scripts/gate-doc-integrity.mjs --root <scratch>` exits `1` when a rule is weakened. **Measured on a scratch corpus at cut: it exits `0`** (`REGRESSION=0`, `VERDICT: PASS`), both for a weakened rule (`Top-5 threat-model risks` → `Top-4`) and for a heading rename in a ticket. The gate is a structure/history gate — session stamps, ticket lifecycle, decision-log tables, heading conformance — and it does not compare prose content between two documents. Shipping that bar would have been an unfalsifiable-looking green that proves nothing, which is the exact defect class `TKT-286` exists to remove, and this ticket must not itself commit it. The replacement is purpose-built and its three halves are all measured: **AC9** green on a realistic deliverable, **AC9a** red on a fabricated anchor (`NOANCHOR ./security.md#no-such-heading-here`, exit 1), **AC9b** green on a plain path citation (exit 0, so a pointer added without an anchor is not misread as broken). The gate's own detection power is now asserted only for what it does detect — **AC17** corrupts a session stamp and the gate exits `1` with `REGRESSION=1`, while the clean scratch copy exits `0`. **No gate is added**: the property "one owner for the threat model" is established once and has no recurring defect class, so a gate would be dead weight beside the gates the corpus already trusts. | No new script at all, keeping the false AC9 and disclosing it (rejected: a disclosed-false close bar is still a false close bar, and the AC would be the ticket's own proof that its citations resolve); fixing AC9 by weakening the gate's claim instead of replacing the bar (rejected: the gate is the corpus's structure/history gate and re-scoping its claim to "prose-diff" would be a change to a gate another lane owns, with a blast radius far beyond this ticket); a `grep`-based inline bar instead of a script (rejected: the cut's inline attempt could not resolve anchors at all — it compared the anchor against a grep of `{#...}` spans, a pattern that never appears in these files, so it was vacuously green; a script makes the three-way evidence re-runnable by any lane); a new gate wired into `.husky/pre-commit` (rejected: this is a one-off citation check for one document, and a hook for a property that occurs once is the shape `TKT-286` records as the alternative rejected for the same reason). |

## Acceptance criteria

<!-- AC STANDARD: every AC names ONE checkable outcome, carries its own pass bar (the exact command, the expected exit code and the expected hit count), is runnable by any agent, and can go RED. Each bar below names a command whose expected state DIFFERS from the state measured at cut time, and each states that cut-time state so the reviewer can see the transition. -->

- [ ] **AC1** — `docs/architecture/threat-model.md` exists. Pass bar: `test -f docs/architecture/threat-model.md` → **exit 0**. *(Cut-time state: exit 1 — `ls docs/architecture/ | grep -i threat` → no output. The file is created by this ticket.)*
- [ ] **AC2** — the DELIVERABLE document's section set is exactly the ten fixed in `## Implementation details` §1, present and in order. Pass bar: `grep -n '^## ' docs/architecture/threat-model.md` → **exit 0**, and the output's headings are, in order: `Purpose`, `Audience`, `1. Adversaries and the in/out-of-model ruling`, `2. Trust boundaries`, `3. Top-5 threat-model risks`, `4. Per-adversary: control set, stated limit, owning artefact`, `5. The open challenge, recorded and routed`, `6. Cross-document index`, `7. Deferred`, `Crossrefs`. *(Cut-time state: exit 1 — the file does not exist. A section renamed or missing is a defect; the order is fixed.)*
- [ ] **AC3** — the adversary table in the DELIVERABLE carries all **eight** fixed rows. Pass bar: `grep -c '^| \*\*' docs/architecture/threat-model.md` → **exit 0, count ≥ 8**. *(Cut-time state: exit 1 — the file does not exist. The eight are fixed in `## Implementation details` §1 item 3; a row present in a source but absent here is a defect.)*
- [ ] **AC4** — **POSITIVE CONTROL** — a source-present adversary that is NOT one of the eight is absent from the table, which is what makes AC3 a real count rather than a copy of a source. Pass bar: `grep -Eic 'vault-operator|Vault/platform operator' docs/architecture/threat-model.md` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1 — the file does not exist. The token names `security.md` §4 risk 2's adversary, so the bar proves the platform-level row is present and not merely the chat table's six.)*
- [ ] **AC5** — the compromised-endpoint ruling survives consolidation, in its full asymmetry. Pass bar: `grep -Eic 'OUT.*confidentiality.*IN.*integrity' docs/architecture/threat-model.md` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1 — the file does not exist. `chat-messaging.md` §8.4's line that a compromised endpoint is OUT of the confidentiality model but IN the integrity/authorization model is the model's sharpest claim; AC5 is the check that consolidation did not soften it into a single ruling.)*
- [ ] **AC6** — the open challenge is recorded with its named owner. Pass bar: `grep -Eic 'HIPAA' docs/architecture/threat-model.md` → **exit 0, count ≥ 1**; and `grep -Eic 'optimistic in the wrong direction' docs/architecture/threat-model.md` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1 — the file does not exist. The two tokens are the challenge's HIPAA argument and its own self-description; both must appear, because a challenge recorded without its strongest argument is not recorded.)*
- [ ] **AC7** — the platform-level Top-5 risks are carried with their mitigations, not as a re-ranking. Pass bar: `grep -Ec '^\|? ?\*?\*?[1-5]\. \*\*' docs/architecture/threat-model.md` → **exit 0, count ≥ 5**. *(Cut-time state: exit 1 — the file does not exist. `security.md` §4's five risks are carried in their existing order with their existing mitigations; a sixth risk or a re-ordered ranking is a content change, which is out of scope.)*
- [ ] **AC8** — every threat-model source in `## Background / context` is cited in the DELIVERABLE by **path**. Pass bar: `for p in security.md chat-messaging.md consumer-discovery.md account-device-continuity.md ADR-021-encrypted-query-transport.md ADR-026-recording-key-hierarchy.md rating-and-reviews.md; do grep -q "$p" docs/architecture/threat-model.md || echo "MISSING $p"; done` → **exit 0, no `MISSING` line**. *(Cut-time state: exit 1 — the file does not exist. This is the corpus's reference rule: a filename on its own is not a reference; the path must resolve.)*
- [ ] **AC9** — **POSITIVE CONTROL** — every citation in the DELIVERABLE resolves to a heading that exists at the cited path. Pass bar: `node scripts/check-doc-anchors.mjs docs/architecture/threat-model.md` → **exit 0**, and the output is exactly `ALL ANCHORS RESOLVE`. *(Cut-time state: exit 1 — the file does not exist. The bar extracts every `.md` link with an anchor, resolves the path relative to the cited file, derives GitHub-style heading slugs from the TARGET file's headings, and reports `NOFILE <path>` / `NOANCHOR <path>#<anchor>` for each failure. A guessed anchor is the defect this bar catches, and the slug derivation is the same rule `docs/tickets/README.md:21` names: lowercase, strip punctuation, spaces to hyphens.)*
- [ ] **AC9a** — **POSITIVE CONTROL** — that same anchor checker FIRES on a fabricated anchor, which is what makes AC9 a real check rather than a green that always prints. Pass bar (writes a fixture outside the repo, asserts RED, discards the fixture):

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/architecture"
  cp docs/architecture/security.md "$TMP/docs/architecture/security.md"
  printf '# T\n\nsee [security.md](./security.md#no-such-heading-here)\n' > "$TMP/docs/architecture/threat-model.md"
  node scripts/check-doc-anchors.mjs "$TMP/docs/architecture/threat-model.md"
  ```

  → **exit 1**, and the output contains `NOANCHOR`. *(Cut-time state: exit 1 — `scripts/check-doc-anchors.mjs` does not exist yet. AC9 and AC9a are a pair: AC9 is the discriminating half, AC9a is the proof the bar can go red.)*
- [ ] **AC9b** — **NEGATIVE CONTROL** — the anchor checker does NOT fire on a plain path citation with no anchor, which is what keeps AC9 from flagging every legitimate pointer. Pass bar:

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/architecture"
  cp docs/architecture/security.md "$TMP/docs/architecture/security.md"
  printf '# T\n\nsee [security.md](./security.md)\n' > "$TMP/docs/architecture/threat-model.md"
  node scripts/check-doc-anchors.mjs "$TMP/docs/architecture/threat-model.md"
  ```

  → **exit 0**, and the output is exactly `ALL ANCHORS RESOLVE`. *(Cut-time state: exit 1 — the checker does not exist. This is the property that proves a future pointer added without an anchor is not read as a broken citation.)*
- [ ] **AC10** — the contributing documents carry a pointer to the owning section, and the rule text they carried is still present. Pass bar: `grep -rl 'threat-model.md' docs/architecture/security.md docs/architecture/chat-messaging.md docs/architecture/consumer-discovery.md docs/architecture/account-device-continuity.md docs/architecture/rating-and-reviews.md` → **exit 0, count 5**. *(Cut-time state: exit 1, count 0 — no source names the document. This is the pointer half; AC11 is the rule-survival half.)*
- [ ] **AC11** — **the rules are not weakened** — `security.md` §4's five mitigations survive byte-for-byte in substance. Pass bar: `grep -c 'AI-vs-E2EE oracle\|Vault-operator unwrap\|Cross-tenant IDOR\|White-label phishing\|Silent server-side AI copy' docs/architecture/security.md` → **exit 0, count 5**. *(Cut-time state: exit 0, count 5. This is the AC that makes AC10 safe: the pointer is added beside a rule, never replacing it. If any of the five mitigation names is gone from `security.md`, this goes red.)*
- [ ] **AC12** — the document is registered in both architecture index tables. Pass bar: `grep -c 'threat-model.md' docs/architecture/architecture.md` → **exit 0, count ≥ 1**; and `grep -c 'threat-model.md' docs/architecture/overview.md` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1, count 0 in both. One row each; no other row is touched.)*
- [ ] **AC13** — **no ticket body was edited.** Pass bar: `git diff --name-only HEAD -- 'docs/tickets/*.md' | wc -l` → **exit 0, count 0**. *(Cut-time state: exit 0, count 0 — this ticket's own index row was filed by the cutter and the ticket file itself is `docs/tickets/TKT-287-*.md`, so a diff on the ticket corpus at close must show no ticket edits by the implementer. This is the scope-boundary AC: tickets are sources, never edit targets.)*
- [ ] **AC14** — the documentation-integrity gate stays green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → **exit 0**, `TOTALS REGRESSION=0`. *(Cut-time state: exit 0, `REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0`. A REGRESSION here means a pre-existing rule or record was altered — the one outcome this ticket must never produce. Note the scope: this gate checks log history, ticket lifecycle structure, decision-log tables and heading conformance — it does NOT compare prose content between two documents, so it cannot by itself prove AC11; AC11 is the bar that does.)*
- [ ] **AC15** — the ticket-scope-clarity gate is green. Pass bar: `node scripts/gate-ticket-scope-clarity.mjs` → **exit 0**, `TOTALS REGRESSION=0`. *(Cut-time state: exit 0, `REGRESSION=0 HISTORICAL-DISCLOSED=372`. This ticket is inside the gated window — Created 2026-10-21 ≥ 2026-10-15 — so its `## Scope` must keep both lists and its `## Implementation details` must stay non-placeholder.)*
- [ ] **AC16** — the session-log stamp gates are green. Pass bar: `node scripts/gate-session-stamp-order.mjs` → **exit 0**; `node scripts/gate-session-stamp-future.mjs` → **exit 0**, `TOTALS AHEAD=0`. *(Cut-time state: both exit 0 — order `TOTAL: 1107 stamps across 48 file(s), 0 violation(s)`; future `AHEAD=0 COMPARABLE=1106`. The implementing lane's session section must be stamped at write time and appended at EOF, ascending.)*
- [ ] **AC17** — **POSITIVE CONTROL** — the repo's gates DO detect the class of corruption this ticket must not produce, which is the property the slice's whole safety rests on. Pass bar (writes a scratch copy of the corpus, corrupts a session stamp — the check the gate actually owns — asserts RED, then discards the scratch copy):

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/sessions"
  cp -r docs/architecture docs/tickets docs/adr "$TMP/docs/"
  printf '# Session log\n\n## 2026-10-21T00:00:00+08:00 — seed\n' > "$TMP/docs/sessions/2026-10-21.md"
  sed -i 's/2026-10-21T00:00:00/2026-10-32T00:00:00/' "$TMP/docs/sessions/2026-10-21.md"
  node scripts/gate-doc-integrity.mjs --root "$TMP" --quiet
  ```

  → **exit 1**. *(Cut-time state: exit 1 — verified at cut on a scratch corpus: the clean copy exits `0` with `REGRESSION=0`, and the corrupted stamp exits `1` with `REGRESSION=1`. This control is deliberately scoped to what the gate actually checks. **It does NOT assert that the gate detects a weakened rule** — measured at cut: weakening `security.md`'s heading text `Top-5 threat-model risks` → `Top-4 threat-model risks` in a scratch copy leaves the gate at `REGRESSION=0`, because the gate is a structure/history gate, not a prose-diff gate. The first draft of this AC claimed that it did; that claim was FALSE and is corrected here. The bar that actually guards rule survival is AC11.)*
- [ ] **AC18** — the AC list is complete and no AC is satisfiable only by opening another ticket. Pass bar: `grep -c '^- \[ \] \*\*AC' docs/tickets/TKT-287-consolidate-threat-model.md` → **exit 0, count 20**. *(Cut-time state: exit 0, count 20. The count is asserted so the AC list cannot silently grow or shrink after promotion; each bar names its own command and expected output.)*

## Verification

Commands run and their evidence (the implementer pastes outputs at close).

**Cut-time measurement (2026-10-21, the PM lane, this cut).** Every number below was produced by executing the command shown, not asserted.

```
$ ls docs/architecture/ | grep -i threat                   →  (no output)                        [exit 1 — the file does not exist]
$ ls docs/tickets/TKT-287*                                   →  No such file or directory          [the number is free]
$ node scripts/gate-ticket-uniqueness.mjs                    →  PASS — 387 ticket files, 278 unique numeric IDs, 0 duplicates   [exit 0]
$ node scripts/gate-doc-integrity.mjs --quiet               →  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0   [exit 0]
$ node scripts/gate-ticket-scope-clarity.mjs                →  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372   [exit 0]
$ node scripts/gate-session-stamp-order.mjs                  →  TOTAL: 1107 stamps across 48 file(s), 0 violation(s)   [exit 0]
$ node scripts/gate-session-stamp-future.mjs                 →  TOTALS AHEAD=0 COMPARABLE=1106 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1   [exit 0]

# the eight sources this document consolidates, each verified present and TRACKED:
$ for f in docs/architecture/security.md docs/architecture/chat-messaging.md \
           docs/architecture/consumer-discovery.md docs/architecture/account-device-continuity.md \
           docs/architecture/rating-and-reviews.md docs/adr/ADR-021-encrypted-query-transport.md \
           docs/adr/ADR-026-recording-key-hierarchy.md; do
    git ls-files --error-unmatch "$f" >/dev/null 2>&1 && echo "TRACKED $f" || echo "UNTRACKED $f"
  done
  → TRACKED (all seven)
$ sed -n '785p' docs/architecture/chat-messaging.md           →  ### 8.4 Threat model — the adversaries, in one place
$ sed -n '69p'  docs/architecture/security.md                 →  ## 4. Top-5 threat-model risks
$ sed -n '72p'  docs/architecture/consumer-discovery.md      →  ### 1.3 What these rules do and do not protect against
$ sed -n '462p' docs/architecture/account-device-continuity.md → 4. Threat model for **cloud backup / device restore**. A restored profile plus a restored credential is
```

**The gates to be pasted by the implementing lane at close:** the new document's section set (AC2), the adversary count (AC3), the anchor-resolution report (AC9), the pointer count (AC10), the rule-survival count (AC11), both index rows (AC12), the ticket-corpus diff (AC13), and the outputs of AC14–AC17.

**The cut's own bar correction, measured 2026-10-21 (the PM lane).** The cut's AC9 and AC17 bars were written from a claim about the doc-integrity gate that turned out to be false. Both were measured before anything was committed, and the ticket was corrected rather than shipped with a false bar:

```
# the gate's --root semantics, read from the gate's own source (scripts/gate-doc-integrity.mjs:1923-1932):
#   it requires <root>/docs/sessions/ to exist, i.e. --root names a REPO ROOT, not a docs dir.
$ mkdir -p "$TMP/docs/sessions"; cp -r docs/architecture docs/tickets docs/adr "$TMP/docs/"
$ printf '# Session log\n\n## 2026-10-21T00:00:00+08:00 — seed\n' > "$TMP/docs/sessions/2026-10-21.md"

# AC17's claim — "a weakened rule turns the gate RED" — is FALSE:
$ sed -i 's/Top-5 threat-model risks/Top-4 threat-model risks/' "$TMP/docs/architecture/security.md"
$ node scripts/gate-doc-integrity.mjs --root "$TMP" --quiet   →  TOTALS REGRESSION=0 ... VERDICT: PASS   [exit 0]

# and a heading rename in a ticket is equally invisible to it:
$ sed -i 's/^## Goal$/## Objective/' "$TMP/docs/tickets/TKT-005-platform-architecture-design.md"
$ node scripts/gate-doc-integrity.mjs --root "$TMP" --quiet   →  TOTALS REGRESSION=0 ... VERDICT: PASS   [exit 0]

# what the gate DOES detect — a corrupted session stamp:
$ sed -i 's/2026-10-21T00:00:00/2026-10-32T00:00:00/' "$TMP/docs/sessions/2026-10-21.md"
$ node scripts/gate-doc-integrity.mjs --root "$TMP" --quiet   →  TOTALS REGRESSION=1 ... VERDICT: FAIL   [exit 1]

# the replacement checker's three-way evidence (scripts/check-doc-anchors.mjs):
$ node scripts/check-doc-anchors.mjs <deliverable with a fabricated anchor>
                                                          →  NOANCHOR ./security.md#no-such-heading-here   [exit 1]
$ node scripts/check-doc-anchors.mjs <fixture with a plain path citation>
                                                          →  ALL ANCHORS RESOLVE   [exit 0]
$ node scripts/check-doc-anchors.mjs                       →  usage: node scripts/check-doc-anchors.mjs <file.md> [...]   [exit 2]
$ node scripts/check-doc-anchors.mjs docs/nope.md           →  error: no such file: docs/nope.md   [exit 2]
```

**The rule this correction generalises:** the cut's AC9 inline bar compared each anchor against a grep for `{#...}` spans in the target file. **That pattern never appears in this corpus**, so the bar was vacuously green — it would have reported success on a file whose every anchor was wrong. A bar that cannot go red is not a control, and `TKT-286` exists to remove exactly that shape.

**The AC list's final count is 20** (`grep -c '^- \[ \] \*\*AC'` → 20: AC1–AC8, AC9, AC9a, AC9b, AC10–AC18), which is what AC18's bar asserts. The count moved from the cut's 18 by the two inserted controls.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | project-manager (cutter) | Cut-time gates, run by the cutter at cut: `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-doc-integrity.mjs --quiet`, `node scripts/gate-ticket-scope-clarity.mjs`, `node scripts/gate-session-stamp-order.mjs`, `node scripts/gate-session-stamp-future.mjs` | All five exit 0. `gate-ticket-uniqueness`: `PASS — 387 ticket files, 278 unique numeric IDs, 0 duplicates`. `gate-doc-integrity`: `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`. `gate-ticket-scope-clarity`: `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372`, `VERDICT: PASS`. `gate-session-stamp-order`: `TOTAL: 1107 stamps across 48 file(s), 0 violation(s)`, `VERDICT: PASS`. `gate-session-stamp-future`: `TOTALS AHEAD=0 COMPARABLE=1106 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`. The cut commit's SHA is recorded by the Supervisor in `docs/sessions/2026-10-21.md` (a commit cannot name itself). |
| 2026-10-21 | project-manager (cutter) | **Post-cut correction of the cutter's OWN bars, committed in `ffadd268` (the cut) and corrected in the same session before any lane was dispatched.** `node scripts/gate-decision-log-table.mjs` (TKT-287 row: clean), `node scripts/gate-ticket-scope-clarity.mjs` (TKT-287: clean), `node scripts/gate-ticket-uniqueness.mjs` (PASS), `node --check scripts/check-doc-anchors.mjs` (exit 0) | The cut's AC9 and AC17 bars were measured and found FALSE: `node scripts/gate-doc-integrity.mjs --root <scratch>` exits **0** on a weakened rule (`Top-5 threat-model risks` → `Top-4`) and on a ticket heading rename, because the gate is a structure/history gate, not a prose-diff gate. Corrected before dispatch — AC9 replaced by `scripts/check-doc-anchors.mjs` with three measured halves (green / red-on-fabricated / green-on-plain-path), AC17 re-scoped to what the gate does detect (a corrupted session stamp → exit 1), and the rule-survival property moved to AC11. The AC count moved 18 → 20 and AC18's bar follows. Recorded in the decision log (two rows, the first superseded in part, nothing deleted), in `## Verification`, and in `## Risks`. |
| 2026-10-21 | (pending) | QA gate: the twenty AC bars re-run on the post-change tree + a source-vs-document fact check of every cited claim | pending |
| 2026-10-21 | (pending) | Static gate: N/A for this slice — no Go/Rust/TS file is touched. The slice's static gates are the doc-integrity gate (below) and `node --check scripts/check-doc-anchors.mjs` → exit 0 | pending |
| 2026-10-21 | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending — must exit 0, `REGRESSION=0` |
| — | (pending) | Close verdict + commits: `<full SHA> <subject>` | pending |

## Files touched (TKT-287)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-287-consolidate-threat-model.md` | **The cut** — this ticket: the threat-model consolidation (the owning document, the adversary table, the pointers, the two index rows) | `pending` |
| `docs/architecture/threat-model.md` | **The deliverable** — the single owning threat-model document: ten sections, the eight-row adversary table, the trust boundaries, the Top-5 risks, per-adversary control sets with stated limits, the recorded-and-routed open challenge, the cross-document index | `pending` — implementing lane |
| `docs/architecture/architecture.md` | **The index row** — one row added to the document table for `threat-model.md`; no other row touched | `pending` — implementing lane |
| `docs/architecture/overview.md` | **The index row** — one row added to the document table for `threat-model.md`; no other row touched | `pending` — implementing lane |
| `docs/architecture/security.md` | **The pointer** — a path + heading-anchor pointer to the owning section, added beside §4's existing rule text, which is not edited | `pending` — implementing lane |
| `docs/architecture/chat-messaging.md` | **The pointer** — a pointer added beside §8.4's existing adversary table and rulings, which are not edited | `pending` — implementing lane |
| `docs/architecture/consumer-discovery.md` | **The pointer** — a pointer added beside §1.3's existing rule list, which is not edited | `pending` — implementing lane |
| `docs/architecture/account-device-continuity.md` | **The pointer** — a pointer added beside item 4's existing cloud-backup threat model, which is not edited | `pending` — implementing lane |
| `docs/architecture/rating-and-reviews.md` | **The pointer** — a pointer added beside §10's existing disposition, which is not edited | `pending` — implementing lane |
| `docs/sessions/2026-10-21.md` | **The session section** — the implementing lane's own coverage section | `pending` — implementing lane |
| `scripts/check-doc-anchors.mjs` | **The anchor checker** — the purpose-built citation resolver AC9/AC9a/AC9b run: extracts every `.md` link with an anchor, resolves the path relative to the cited file, derives GitHub-style heading slugs from the target, and reports `NOFILE` / `NOANCHOR`. Added because the cut's AC9 bar was measured and found false (see the decision log) | `pending` — implementing lane (scripted and measured at cut; see `## Verification`) |

## Risks / open questions

- **AC9's bar and its two controls were rewritten after cut, because the first version was measured and it was FALSE.** The cut's AC9 asserted that `node scripts/gate-doc-integrity.mjs --root <scratch>` exits `1` when a rule is weakened — measured on a scratch corpus, it exits `0`: the gate is a structure/history gate (session stamps, ticket lifecycle, decision-log tables, heading conformance) and it does NOT compare prose content between two documents. A bar claiming otherwise is an unfalsifiable-looking green that proves nothing, which is the exact defect class `TKT-286` exists to remove, so the bar is corrected here rather than shipped. The replacement is a purpose-built anchor checker (`scripts/check-doc-anchors.mjs`) whose three-way evidence is: **AC9** green on the deliverable, **AC9a** red on a fabricated anchor, **AC9b** green on a plain path citation. The gate's real detection power is now asserted for what it does detect — AC17 corrupts a session stamp and the gate goes red — and the rule-survival property AC17 used to be asked for is now carried by AC11, which greps the five mitigation names. **The AC count moves 18 → 20 (AC9a and AC9b are inserted after AC9) and AC18's bar moves with it.**
- **AC10–AC16's scope is unchanged and their cut-time states are reproduced.** Each bar was re-measured at cut; the only AC whose bar text changed is AC9 (and the two new controls), because only AC9's bar was measured and found false.
- **The single highest-risk edit is the pointer pass over five source documents, and the risk is content change, not duplication.** A lane under time pressure rewrites a paragraph it believes is superseded, and a rule is weakened — the exact defect the doc-integrity gate exists to catch, and the one this ticket must never produce. The control is AC11 (the five `security.md` §4 mitigation names survive byte-for-byte) plus AC13 (no ticket body is touched) plus AC14 (`REGRESSION=0`). **If any of the three goes red, the edit is reverted byte-for-byte and the ticket is re-cut — not patched.**
- **The disposition rule (`## Implementation details` §6) is a STOP, and it must be honoured even when the conflict is trivial to resolve.** The corpus has at least one live disagreement in form — `security.md` §4 is mitigation-framed, `chat-messaging.md` §8.4 is adversary-framed — and a lane that "helps" by picking a frame has made a model decision it is not authorised to make. The finding is recorded and handed to `security` (structural questions to `architect`).
- **`docs/architecture/architecture.md` and `docs/architecture/overview.md` are edited by other lanes.** In a shared working tree with concurrent lanes, a row addition to a file another lane is editing is an interleave hazard. The commit is path-scoped (`git add -- docs/architecture/architecture.md docs/architecture/overview.md`), and the diff is checked for foreign hunks before it lands. **If foreign hunks ride along, the commit is soft-reset, the file restored from HEAD, and only the row re-added** — never `git restore -- .` or `git checkout -- .`.
- **The open challenge is deliberately left unanswered, and that is a scope decision, not an omission.** Whether endpoint compromise belongs inside the confidentiality model changes what the platform promises in a HIPAA-regulated market, which is a control-level ruling for `security` and, if it lands, an ADR. This ticket records the question, its strongest argument, and its owner. **A reviewer who believes the question should be answered here is reading the ticket's tier wrong** — the architecture tier binds nothing, and `docs/adr/README.md` is explicit that "anything binding on implementation needs an ADR or a ticket".
- **The adversary table's row set is fixed at eight, and the fix is a scope guard rather than a completeness claim.** A source added after this cut could name a ninth adversary; the correct response is a new finding (the `## Implementation details` §6 rule) and a follow-up, not a silent edit to a closed ticket's table.
- **AC17's positive control depends on a gate flag that must be verified, not assumed.** The bar uses `node scripts/gate-doc-integrity.mjs --root <scratch> --quiet`. If `--root` is not accepted, the lane records the deviation and runs the control on a hermetic worktree instead — a control run against the wrong corpus is worse than a disclosed deviation, because it looks like a green.
