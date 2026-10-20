<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-036 — Opt-in public tenant directory

- **Status:** draft
- **Date:** 2026-10-20
- **Tags:** architecture, security — max 3, most-specific first
- **Linked ticket:** none — design-first; implementation tickets cut after acceptance
- **Author:** architect · **Reviewers:** security, backend-lead, frontend-lead — the tags name `architecture`/`security`; `backend-lead` and `frontend-lead` are named in Audience because they own parts — the author may not be the sole reviewer

## Purpose

The platform hosts multiple isolated B2 tenants (marketplaces), each invisible to the others and to prospective consumers/providers outside them. As the tenant count grows, this isolation — correct for data — becomes a growth blocker: consumers cannot discover that a relevant marketplace exists, providers cannot signal availability across tenants, and tenants have no visibility surface to attract participants. This ADR settles **whether and how** a public tenant directory exists, under what visibility rules, and what it exposes — without violating the schema-per-tenant isolation model that governs every other surface.

## Audience

- **architect:** owns the directory's place in the tenancy model, the isolation-boundary review, and this ADR; author.
- **backend-lead:** owns the directory table, the opt-in/opt-out API, the metadata schema, the join-flow configuration surface, and the activity-metrics ban enforcement.
- **frontend-lead:** owns the directory browsing UI, the tenant listing-settings page, and the join-flow selection interface.
- **security:** owns the isolation review, the metadata-exposure assessment, the activity-metrics ban rationale, and the cross-tenant data-bleed analysis.
- **product (PM):** owns the metadata field set, the join-flow option taxonomy, and the deferred moderation policy.

## Context

**The isolation model.** Every tenant has its own Postgres schema (`tenant_{tid}`) — the schema IS the tenant boundary, not a `tenant_id` column (`rbac-rls.md:85-86`). Tenant-scoped tables carry no `tenant_id` column; isolation is structural. Shared/platform tables live in `public` (`rbac-rls.md:132`). The tenancy key is `(b1_tenant, org_id, provider_id, consumer_id, session_id)` (`tenancy-data.md:19`). B2 tenants enter via B1 provisioning/sales invite; providers via org invites; consumers via open signup scoped by Host (`rbac-rls.md:37-39`, `independent-provider-model.md:18`). Independent providers use `org_id = provider:{provider_id}` with their own `ind_{provider_id}` schema (`independent-provider-model.md:27-28`).

**The discovery problem.** The consumer discovery pipeline (`consumer-discovery.md`) is strictly tenant-scoped: every read path is partitioned by `tenant_id`, and a missing tenant predicate is a data-breach class incident (`consumer-discovery.md:60`). This means a consumer in tenant A can never discover that tenant B exists, let alone what it offers. There is no cross-tenant listing, no tenant metadata surface, and no "find a marketplace" flow. This is correct for session/booking data — but it means the platform has no top-of-funnel visibility. A prospective consumer searching for "math tutors in Berlin" has no way to find a tutoring marketplace on the platform unless they already know it exists and are scoped to it.

**Why now.** The platform has reached a tenant count where cross-tenant discovery is a growth prerequisite, not a nice-to-have. Without a directory, each tenant acquires participants in isolation; there is no network effect between tenants, and the platform cannot surface "there are tutoring marketplaces on the platform" to a searching consumer. The directory is the minimum surface that creates top-of-funnel visibility without opening cross-tenant data flows.

**Why this does not violate isolation.** The directory exposes **only** tenant-authored, tenant-approved public metadata — never session, booking, PII, or operational data. The isolation model governs data *within* a tenant; the directory is a platform-level (`public` schema) listing of tenants who **opt in**. A non-participating tenant is invisible — the default state is no listing. The directory creates no cross-tenant data flow: it reads from a single `public.directory_entries` table that tenants write to themselves (via opt-in) and that the directory read path queries without touching any `tenant_{tid}` schema.

## Decision

**D1 — Opt-in visibility; non-participating tenants are invisible.** A tenant appears in the public directory **only if** it explicitly opts in. The default state for every tenant is **not listed**. Opt-in is a tenant-level setting, controlled by the tenant's B2 admin. A tenant may opt out at any time; the directory entry is removed (soft-delete with a grace period for cache/distribution propagation, or hard-delete — mechanism is a backend-lead implementation detail). _Reasoning:_ the isolation model's core promise is that tenants are invisible to each other by default (`rbac-rls.md:85-86`). Mandatory listing would break that promise for every tenant that joined the platform for its isolation. Opt-in preserves the default and makes visibility a conscious choice. The asymmetry of failure costs applies: a wrongly-listed tenant is a privacy incident; a wrongly-unlisted tenant is a growth miss. The design leans toward invisible.

### Recommendation note — opt-out mechanism existence

**Recommended value:** An opt-out mechanism must exist (a tenant can unlist itself).

**Reasoning:** "Opt-in" logically implies the ability to reverse the choice; a one-way door would be a novel pattern with no precedent in the platform's consent/visibility model.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force. (D1 above states opt-out exists; this note records that the *existence* is inferable from D1's "opt-in" framing, while the *mechanism* is not.)

### Recommendation note — directory table placement in `public` schema

**Recommended value:** The directory entries table lives in the `public` schema.

**Reasoning:** `rbac-rls.md:132` states "Shared/platform tables live in `public`." The directory is a platform-level, cross-tenant listing surface — it is not tenant-scoped data, so it cannot live in a `tenant_{tid}` schema.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force.

### Recommendation note — directory keyed by `tenant_id`

**Recommended value:** The directory entries table is keyed by `tenant_id`.

**Reasoning:** `tenant_id` is the platform-wide tenant identifier (`rbac-rls.md:94`, `tenancy-data.md:23`). The directory lists tenants, so `tenant_id` is the natural primary key.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force.

**D2 — Configurable join flow, per participant type.** Each tenant configures how providers and consumers join, independently. The join flow is a tenant-level setting with two independent dimensions:
- **Provider join flow** — e.g., open signup link (any provider can claim a link and start onboarding) vs. request-to-join (provider submits a request; tenant admin approves).
- **Consumer join flow** — e.g., open signup link vs. request-to-join.

The join-flow options are a closed vocabulary (the set of options is fixed by the platform, not invented per tenant). The directory displays the join-flow configuration for listed tenants so that prospective participants know how to enter. _Reasoning:_ the existing entry model already distinguishes invite-gated vs. self-serve paths (`independent-provider-model.md:18`, `rbac-rls.md:37-39`), and the P0 onboarding branch already branches at Organization vs. Independent (`independent-provider-model.md:40`). Making the join flow a tenant-level configuration extends an established pattern rather than inventing one. Per-type configuration (provider vs. consumer) is necessary because the two sides have different risk profiles — an open provider signup is a supply-quality risk, while an open consumer signup is a demand-generation choice.

**D3 — Standard public metadata set.** A listed tenant displays exactly the following public metadata fields:

| Field | Type | Description |
| ----- | ---- | ----------- |
| `tenant_id` | opaque ID | The tenant's platform identifier (key, not display name) |
| `display_name` | text | The tenant's public-facing name |
| `vertical` | closed-vocab | The marketplace's vertical (tutoring, recruiting, coaching, etc.) |
| `geography` | closed-vocab / tags | Geographic scope (country/region tags) |
| `service_categories` | closed-vocab / tags | Service categories offered |
| `description` | text (bounded) | Tenant-authored public description |
| `website` | URL | Public website |
| `logo` | URL | Tenant-authored public-facing logo image |
| `certifications` | structured (bounded list) | For regulated verticals: professional licenses, accreditations, regulatory certifications. Displayed in the tenant's marketplace footer as a persistent trust signal. Each entry may carry a label, issuer, and verification URL. Tenant-authored claims, displayed as-is; the platform does not guarantee the legitimacy, accuracy, or validity of any certification claim (see D5). |

This set is **closed** — tenants cannot add arbitrary metadata fields. The field types are constrained (closed vocabularies where applicable, bounded text, validated URLs). _Reasoning:_ a closed metadata set is enforceable — the directory API can validate against a schema, the UI can render a known set, and the exposure surface is bounded. An open-metadata model (tenants define their own fields) would make the directory schema unbounded, complicate moderation, and create an unbounded exposure surface for future field additions. The specific fields were selected in the 2026-10-20 user discussion as the minimum set that supports "find a relevant marketplace" without leaking operational detail.

The `logo` and `certifications` fields were added in a 2026-10-20 amendment. `logo` gives tenants a public-facing visual identity on the directory listing — a recognition signal that supports the "find a relevant marketplace" goal. `certifications` serves regulated verticals (counselling, legal, medical-adjacent) where trust and compliance signals are prerequisites for participation; it is displayed in the tenant's marketplace footer as a persistent, always-visible trust signal, not solely as a directory-listing attribute. Both fields are tenant-authored and bounded — they extend the fixed set without opening it.

### Recommendation note — metadata is tenant-authored

**Recommended value:** The metadata content is authored by the tenant (B2 admin), not by the platform.

**Reasoning:** The tenant is the authority on its own public identity (`tenancy-data.md:39` — B2 is the tenant/customer business). The platform's role is to host and display, not to author.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force.

**D4 — No activity metrics exposed.** The directory does **not** expose provider counts, booking volumes, revenue, session counts, or any activity-leaking metric. A listed tenant's directory entry contains **only** the D3 metadata fields — no derived or computed activity data. This ban is **total**: it extends to any future metric whose disclosure would leak operational activity, not just the named examples. _Reasoning:_ the isolation model's promise is that tenants are invisible to each other (`rbac-rls.md:85-86`). Activity metrics are a cross-tenant signal: a tenant with 500 providers and one with 3 are distinguishable, which leaks operational scale and maturity. The discovery pipeline already treats tenant-scope as a data-breach class incident (`consumer-discovery.md:60`); activity metrics in the directory would create a legitimate cross-tenant data flow that bypasses the session-scoped isolation model. The ban is total because any activity-derived metric — even one not yet conceived — creates the same inference channel.

**D5 — The platform does not guarantee certification legitimacy.** The platform displays tenant-authored certification claims **as-is** and does **not** guarantee, warrant, or attest to the legitimacy, accuracy, or validity of any certification displayed in the directory or in a tenant's marketplace footer. The platform's role is solely to display tenant-authored metadata. The verification URL (if present) is tenant-supplied and points to the issuer's verification page — it is not a platform-managed attestation. _Reasoning:_ the platform's role is to host and display tenant-authored metadata, not to author or verify it (see the "metadata is tenant-authored" recommendation note above). No verification mechanism exists anywhere in the platform today; adding one would be a new operational surface with no precedent. The verification URL is a common industry pattern (e.g., "Verify our license at [URL]") that shifts the verification burden to the issuer, not the platform. This is a firm legal/compliance stance, not a recommendation — the disclaimer must be displayed alongside certifications wherever they appear (see Consequences).

## Alternatives rejected

- **Mandatory listing (all tenants listed by default) — REJECTED: violates the isolation model's default.** `rbac-rls.md:85-86` establishes that tenants are invisible to each other by default. Mandatory listing would make every tenant visible to every other tenant and to the public, breaking the core isolation promise for all existing tenants who joined for it. The asymmetry of failure costs: a wrongly-listed tenant is a privacy incident; a wrongly-unlisted tenant is a recoverable growth miss.

- **Per-field opt-in (tenants choose which metadata fields to expose) — REJECTED: unbounded exposure surface, moderation burden, and decision fatigue.** A per-field model would let tenants expose their website but hide their vertical, or expose geography but hide description. This creates an N-dimensional exposure surface that is harder to audit, harder to moderate, and harder for consumers to reason about ("why does this marketplace show a website but no description?"). The all-or-nothing model (listed with the standard set, or not listed) keeps the exposure surface binary and auditable. Per-field opt-in also creates a future hazard: adding a new metadata field would require every existing tenant to make a new opt-in decision, or the field would be silently absent — a governance burden.

- **Exposing activity metrics (provider counts, booking volumes, revenue) — REJECTED: cross-tenant signal leak.** Activity metrics are a cross-tenant inference channel. A consumer comparing "Tutor Marketplace A (500 tutors)" with "Tutor Marketplace B (3 tutors)" can infer operational scale, maturity, and market position — information the isolation model is designed to prevent. Even aggregated or bucketed metrics ("50–100 providers") leak ordinal information. The discovery pipeline treats missing tenant predicates as data-breach class incidents (`consumer-discovery.md:60`); activity metrics in the directory would create a legitimate cross-tenant data flow that bypasses the session-scoped isolation model.

- **Open metadata model (tenants define their own metadata fields) — REJECTED: unbounded schema, unbounded exposure.** An open-metadata model would make the directory schema tenant-defined, which complicates validation, moderation, rendering, and auditing. Every new field type is a new exposure surface. The closed set (D3) is enforceable by schema validation at the API boundary.

## Consequences

- **What becomes true:** a prospective consumer or provider can discover that a relevant marketplace exists on the platform without already being scoped to it. Tenants gain a visibility surface to attract participants. The platform gains a top-of-funnel discovery path that does not exist today.

- **What becomes harder:** the directory creates a new cross-tenant read surface that did not exist before. While it reads only from `public`, it must be audited to ensure no `tenant_{tid}` data leaks into directory entries. The metadata schema is closed, which means future field additions require an ADR amendment (the same friction as the envelope field set in ADR-035).

- **Enforcement surfaces:**
  - The directory API validates metadata against the D3 schema — any field not in the standard set is rejected at the write boundary. `logo` is validated as a URL (same constraints as `website`); `certifications` is validated as a bounded list with a maximum entry count and per-entry field constraints (label, issuer, verification URL).
  - The directory read path queries only `public.directory_entries` — no join to any `tenant_{tid}` schema is permitted.
  - The activity-metrics ban (D4) is enforced at the API boundary: the directory entry schema has no activity-metric fields, so none can be written. A future proposal to add such a field requires an ADR amendment with security review.
  - The opt-in flag is a tenant-level setting; the directory read path filters on `is_listed = true`. A tenant that opts out is immediately invisible to the directory read path (cache propagation latency is an implementation detail).
  - The platform's disclaimer of certification legitimacy (D5) is displayed alongside certifications wherever they appear — in the directory listing and in the tenant's marketplace footer — so that consumers see the disclaimer at the point of the certification claim, not only in this ADR.

- **Trust assumptions:**
  - (i) The tenant (B2 admin) is the authority on its own public identity and listing decision — the platform does not list a tenant without its explicit opt-in.
  - (ii) The directory read path is the only cross-tenant surface — it must never be extended to join tenant-scoped data without a new ADR and security review.
  - (iii) The metadata field set (D3) is sufficient for discovery without leaking operational detail — if a future use case requires more, the ADR is amended, not bypassed.

- **Cost/limitations accepted:** the directory is a growth surface, not a discovery-pipeline integration. It does not participate in the semantic search pipeline (`consumer-discovery.md`); it is a separate, simpler listing. Integrating directory entries into the discovery pipeline (e.g., "search for math tutors across all listed tutoring marketplaces") would require a new ADR and is out of scope here.

## Deferred

| # | Item | Owner | Blocks | Revisit trigger |
| --- | --- | --- | --- | --- |
| 1 | Moderation policy for directory listings (who reviews tenant-authored metadata, what content is allowed, takedown process) | product (PM) + security | Directory launch with UGC metadata | Platform policy decision or first listing submission |
| 2 | Independent provider visibility (whether/how independent providers appear in the directory, given their `org_id = provider:{provider_id}` scoping) | architect + backend-lead | Independent provider discovery | Independent provider onboarding path is built (TKT-103 follow-up) |
| 3 | Join-flow option taxonomy (the closed set of join-flow options, their UX, and their enforcement) | product (PM) + backend-lead | Join-flow configuration surface | D2 implementation starts |
| 4 | Directory entry caching and distribution (CDN, cache invalidation on opt-out, propagation latency) | backend-lead | Performance at scale | Directory read path is built |

## References

- [tenancy-data.md](../architecture/tenancy-data.md) — the tenancy key (`:19`), org vs. independent scoping (`:45-50`), data classification (`:79-89`)
- [consumer-discovery.md](../architecture/consumer-discovery.md) — Rule 5 tenant-scoped results (`:60`), the five-rule contract (`:43-60`), the asymmetry of failure costs (`:187`)
- [independent-provider-model.md](../architecture/independent-provider-model.md) — `org_id = provider:{provider_id}` namespace (`:27-28`), self-onboarding (`:18`), P0 entry branch (`:40`)
- [rbac-rls.md](../architecture/rbac-rls.md) — schema-per-tenant isolation (`:85-86`), `public` schema for platform tables (`:132`), role hierarchy (`:27-39`)
- [ADR-025 — Tenant-isolated identity](./ADR-025-tenant-isolated-identity.md) — per-tenant identity isolation model
- [ADR-035 — Query embedding is server-side](./ADR-035-query-embedding-server-side-envelope.md) — precedent for a closed field set with enforcement at the API boundary

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-10-20 | architect (author) | Draft cut submitted | Draft submitted to security, backend-lead, frontend-lead per tags + Audience. Status stays `draft`; `reviewed` only after ACCEPT rows here. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | Record the **opt-in visibility** model (D1) — tenants choose whether to be listed; non-participating tenants are invisible | The isolation model's core promise is that tenants are invisible by default (`rbac-rls.md:85-86`); mandatory listing would break that promise for every tenant who joined for isolation. The asymmetry of failure costs: wrongly-listed is a privacy incident; wrongly-unlisted is a recoverable growth miss | **Mandatory listing** — violates the isolation default; **per-field opt-in** — unbounded exposure surface, moderation burden, decision fatigue |
| 2026-10-20 | Record the **configurable join flow** model (D2) — per-type (provider/consumer) join-flow configuration with a closed option set | The existing entry model already distinguishes invite-gated vs. self-serve (`independent-provider-model.md:18`); per-type configuration extends an established pattern. Provider and consumer sides have different risk profiles | **Single join flow for both types** — ignores the different risk profiles; **open option set (tenants invent flows)** — unbounded schema, same problem as open metadata |
| 2026-10-20 | Record the **standard public metadata set** (D3) — closed field set: tenant_id, display_name, vertical, geography, service_categories, description, website | A closed set is enforceable by schema validation, auditable, and bounded. The fields support "find a relevant marketplace" without leaking operational detail | **Open metadata model** — unbounded schema and exposure surface; **per-field opt-in** — N-dimensional exposure surface, governance burden on field addition |
| 2026-10-20 | Record the **total activity-metrics ban** (D4) — no provider counts, booking volumes, revenue, or any activity-leaking metric | Activity metrics are a cross-tenant inference channel — a consumer comparing "500 tutors" vs. "3 tutors" can infer operational scale and maturity. The ban is total because any activity-derived metric creates the same inference channel | **Exposing activity metrics** — cross-tenant signal leak; **aggregated/bucketed metrics** — still leak ordinal information |
| 2026-10-20 | Number this ADR **ADR-036** | ADR-035 is the highest existing ADR (confirmed by file listing). No reservations recorded for 036. | Taking a lower number (rejected: would collide with existing ADRs) |
| 2026-10-20 | Amend D3 to add `logo` and `certifications` fields to the standard public metadata set | `logo` gives tenants a public-facing visual identity (same tenant-authored, bounded model as other metadata). `certifications` serves regulated verticals where trust/compliance signals are prerequisites; displayed in the marketplace footer as a persistent trust signal. Both are additions to the closed set — not a move to open metadata | **Logo as open-ended URL** — unbounded validation surface; **certifications as platform-verified** — new operational burden with no platform precedent; **certifications as activity metric** — would leak operational detail (banned by D4) |
| 2026-10-20 | Elevate the certifications disclaimer from a recommendation note to a firm decision (D5) — the platform does not guarantee, warrant, or attest to the legitimacy, accuracy, or validity of any certification claims | The platform's role is solely to display tenant-authored metadata as-is. No verification mechanism exists in the platform today; adding one would be a new operational surface with no precedent. This is a binding legal/compliance stance, not a recommendation — the disclaimer must be displayed alongside certifications wherever they appear | **Platform-verified certifications** — new operational burden with no precedent; **leaving as a recommendation** — too weak for a binding legal/compliance stance; **removing certifications from the directory** — unnecessary, since the disclaimer addresses the risk |
| 2026-10-20 | Record the ADR index row + index note for ADR-036, and that the file is untracked | The ADR existed on disk with no row in the index table in `docs/adr/README.md`, and the index is the reader's discovery path for ADRs (`docs/adr/README.md:3`: it is where each ADR's tags are mirrored once ADRs exist) — an ADR absent from that table is unreachable by the path a reader uses, so the gap is a real index defect, not a cosmetic one. The row's `Status` cell **mirrors** the ADR file's own `- **Status:** draft` rather than setting it: `accepted` is the user's decision alone (`docs/adr/README.md:13`), and `reviewed` requires ACCEPT rows in the ADR's own Review record, which at index time carries exactly one row — the author's `Draft cut submitted`. The four in-file **Recommendation notes** (opt-out mechanism existence, `public`-schema placement, `tenant_id` keying, tenant-authored metadata) stay **un-pinned**: each note's own text requires a formal pin + security review + user sign-off before the value is in force, so none is recorded as a decided fact. The index note records the ADR as unlinked to a ticket at index time — the ADR itself declares `Linked ticket: none`, and TKT-284 is being cut in parallel by `project-manager` — and records the summoned reviewers (`security`, `backend-lead`, `frontend-lead`) as having returned nothing yet. No line of the ADR body was edited: the index row and the index note are this slice, and the file is another lane's authoring artefact. | **Promote the row's status to `reviewed`** — rejected: no ACCEPT row exists in the ADR's Review record, so `reviewed` would assert a review pass that has not run (the step-4 bar, `docs/adr/README.md:12`). **Silently edit the ADR body to fix the recommendation notes** — rejected: the file is another lane's authoring artefact, and the notes are the author's own disclosure of what is not yet pinned, not an index defect; correcting them would both mutate that lane's work and destroy the disclosure. **Edit `docs/adr/README.md`'s tag-vocabulary line so the two-tag row matches the "max 3" convention** — rejected: that line is outside this lane's file set, and the ADR file's own `Tags:` header is the source of truth for the Tags column, so the row mirrors two tags rather than trimming them; the vocabulary line is unchanged. **Leave the ADR untracked** — rejected: an untracked ADR is not in history and cannot be reviewed, cited by SHA, or reached by the acceptance path, which is the defect's other half. |
