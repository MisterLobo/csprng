<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Hide unbookable providers from discovery and rankings (405c)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical); backend-qa (pre-flight lifecycle); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

A provider failing the composite eligibility predicate is absent from discovery results and rankings — never shown as a visible-but-disabled card — using the same predicate as the booking gate and no new wire field.

## Requirements

- **R1 — Same predicate.** Filtering uses `CompositeEligibility` from 405b; no separate discovery-only rule. Supersedes: none
- **R2 — Hide, not disable.** Unbookable providers are removed from the read result; no card status, badge, or field is added. Supersedes: none
- **R3 — Hot reads.** Applies to `search.Search`, `search.FilterByAvailability`, `provider.GetPublicProviderProfile`, `availability.QuerySlots` as named in the TKT-401 record. Supersedes: none
- **R4 — Fail closed.** Missing eligibility data ⇒ provider hidden, not shown. Supersedes: none

## Background / context

Parent [TKT-405](TKT-405-adr029a-impl-family.md). ADR-029a G2 ([`:485`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L485)) rules "unbookable means hidden"; no visible-but-disabled card and no new discovery wire field. 405b owns the predicate; this ticket applies it to the discovery reads.

## Scope

- In scope: filter insertion at the four named read paths and tests.
- Out of scope: predicate definition (405b), carrier schema (405a), any UI change or wire field.

### Interface boundaries consumed

- 405b `CompositeEligibility` — **owned by 405b;** consumed read-only.
- `search`/`provider`/`availability` core readers — **owned by their lanes;** filter inserted at the read, not post-filtered in the gateway.

## Implementation details

- Apply the predicate in the read's WHERE/eligibility stage for each named path; a provider failing eligibility is excluded before ranking/pagination.
- No new proto field, no response-shape change, no client-side filtering.
- Tests assert: eligible provider present; ineligible absent; missing carrier data ⇒ absent.

## Plan

1. Pre-flight, promote. 2. Implement filter (backend-dev); commit `Refs: TKT-405c`. 3. QA gate. 4. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | Read-time filter using the shared predicate | G2 forbids a visible disabled card and a new wire field; the same predicate must gate booking and visibility. | Render-time filter (rejected: booking saga unguarded); new discovery field (rejected). |

## Acceptance criteria

- [ ] **AC1 — Search filter (R1,R3).** Named test: ineligible provider absent from `search.Search`; PASS line.
- [ ] **AC2 — Availability filter (R3).** Named test over `FilterByAvailability`/`QuerySlots`; PASS line.
- [ ] **AC3 — Public profile (R3).** Named test: `GetPublicProviderProfile` for ineligible provider denies generically; PASS line.
- [ ] **AC4 — No wire field (R2).** `git diff --name-only <base>..HEAD -- proto` → zero lines.
- [ ] **AC5 — Fail closed (R4).** Named test with missing carrier state asserts absence; PASS line.
- [ ] **AC6 — Toolchain (R1-R4).** `cd apps/core && go build ./... && go vet ./...` → exit 0.

## Verification

```
<command>  → <exit 0 + summary>
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs ticked, Status → done> |

## Files touched (TKT-405c)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-405c-discovery-visibility-filter.md | 2026-11-26 | (cut, uncommitted) |

## Risks / open questions

- Depends on 405b's predicate; dispatch after it lands.
