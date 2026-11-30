<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-404d — Capability transport contract and generic error envelope

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer — proto + gateway DTO, pending); backend-testing (testing, pending); backend-qa (QA static, pending); backend-lead (QA code review + closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** TKT-404c (three-state stored shape mirrored on the wire), ADR-017a (accepted); wave-2 START is gated on the first wave-1 close.

Parent: [TKT-404](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md) (draft). This is its lettered child 404d. Sibling slices: TKT-404a (PRF-evaluation parameter pin), TKT-404b (UI/UX mockups), TKT-404c (credential + capability metadata model), TKT-404e (WebAuthn enrollment probe), TKT-404f (WebAuthn login unlock branch), TKT-404g (negative-path verification). [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) is **accepted**; this child carries its capability result on the wire without deciding an unlock path.

## Goal

The proto and gateway DTO carry the three-state PRF-salt capability result at enrollment and expose it at login to the authenticated caller, using only the inherited generic error vocabulary. The gateway does no business logic, no persistence and no unlock decision: it decodes, validates shape and forwards. TKT-404e/404f consume the exposed value; TKT-404c owns the stored shape this contract mirrors.

## Requirements

- **R1 — Wire field shape.** The capability result MUST cross the wire as `optional bool prf_salt_capability`: absent means not probed or unknown, `false` means `non-PRF-salt`, `true` means salt-capable; no bytes, salt material or PRF output may cross on this field. `Supersedes: none`
- **R2 — Two named legs.** The field MUST be present on the enrollment request `StoreWrappedKeysRequest` and on the authenticated login response `FetchWrappedKeysResponse` in `proto/csprng/auth/v1/auth.proto`, with fresh field numbers that do not recycle reserved or used numbers. `Supersedes: none`
- **R3 — Gateway boundary only.** The gateway DTO MUST parse and validate shape only, MUST carry the comment `no unlock decision here` and `no persistence here`, and MUST NOT interpret the result, choose an unlock route, write a repository or emit a capability-specific status. `Supersedes: none`
- **R4 — Generic errors only.** Any malformed value of the capability field MUST map to the existing generic validation envelope with code `validation_failed` and message `request could not be processed`; there MUST be no distinct probe-failure signal, no capability echo in an error and no enumeration oracle. `Supersedes: none`
- **R5 — Transport test.** A named gateway fixture `TKT-404d carries prf_salt_capability without a decision` MUST exist, and the scoped Nx gateway test target MUST pass with that named case green. The Nx project name is `gateway` (verified by `bunx nx show projects`, not guessed). `Supersedes: none`
- **R6 — Boundary discipline.** This child consumes TKT-404c's nullable boolean shape without reinterpreting it, owns only the wire half and hands the exposed value to TKT-404e/404f; it does not edit the model, migration, proto of another service, UI, ADR, sibling ticket or session file. `Supersedes: none`
- **R7 — Lineage is checkable.** This ticket MUST cite the accepted ADR-017a, name parent TKT-404 as draft, name all six sibling slices, and state the consumed 404c shape. `Supersedes: none`

## Background / context

ADR-017a D1 pins the probe result as non-blocking metadata; D2 routes a `non-PRF-salt` passkey through the explicit OPAQUE fallback under the same tenant-scoped `sub`; D3 forbids server-known or stored PRF output and excluded factors. The parent's R4 requires generic errors on every new enrollment, probe and login surface, and its `## Subtickets` map gives this child the wire shape while TKT-404c fixes the stored shape.

At HEAD, `proto/csprng/auth/v1/auth.proto` owns the Gateway→Core enrollment store RPC `StoreWrappedKeys` (`StoreWrappedKeysRequest` uses fields 1–11) and the login fetch RPC `FetchWrappedKeys` (`FetchWrappedKeysResponse` uses fields 1–13, with `FetchWrappedKeysRequest` reserving field 2). The next free numbers are therefore 12 on the store request and 14 on the fetch response. The Nx project list at this HEAD contains `gateway` (project config at `apps/gateway/project.json` exposes `test` via `@nx/jest:jest` and `proto-generate` via `buf generate`); the package name `@csprng/gateway` is not the Nx project name and must not be used as the test selector.

## Scope

- In scope:
  - Two proto fields and their comments in `proto/csprng/auth/v1/auth.proto`.
  - Gateway DTO parsing and response view in `apps/gateway/src/auth/dto.ts` plus one named spec `apps/gateway/src/auth/capability.spec.ts`.
  - Generated TypeScript proto output (regenerated by the normal `gateway:proto-generate` path, gitignored, not hand-edited).
  - The scoped gateway test run and its pasted output.
- Out of scope / non-goals:
  - Business logic, unlock-route selection, downgrade decisions, repository writes or persistence of any kind.
  - Enrollment ceremony or login assertion work (TKT-404e/404f); schema, migration or ERD work (TKT-404c); UI copy or mockups (TKT-404b); negative-path suite composition (TKT-404g and parent).
  - Storing or transmitting PRF output, salt material or byte-encoded probe results; capability-specific error codes; changing the `sub`.
  - Editing ADR-017, ADR-017a, ADR-026, the parent, any sibling ticket, the README or a session file; hand-editing generated proto TypeScript.

**Interface boundaries (consumed):** this child consumes TKT-404c's `PRFSaltCapability *bool` / `prf_salt_capability BOOLEAN NULL` three-state shape and ADR-017a D1–D3 (accepted). The half owned here is the proto field numbers, the gateway DTO parser and the generic error mapping; the half owned by TKT-404c is the stored column, and the half owned by ADR-017 §0 is the verify/mint/proxy boundary (gateway proxy-only, Core the JWT authority). TKT-404e/404f consume the exposed value; this child never decides what it means for key unlock.

## Implementation details

- In `proto/csprng/auth/v1/auth.proto`:
  - Add `optional bool prf_salt_capability = 12;` to `StoreWrappedKeysRequest` (enrollment leg) with a comment stating: absent means not probed, `false` means `non-PRF-salt`, `true` means salt-capable, no bytes cross, and no persistence or unlock decision happens on this wire field.
  - Add `optional bool prf_salt_capability = 14;` to `FetchWrappedKeysResponse` (login leg) with the same three-state semantics, exposed only on the authenticated response for the caller's own `sub`.
  - Do not reuse `FetchWrappedKeysRequest`'s reserved field 2 or any used number; do not add the field to any unauthenticated response.
- In `apps/gateway/src/auth/dto.ts`:
  - Export `type PrfSaltCapability = boolean | undefined;` and `function parsePrfSaltCapability(record: Record<string, unknown>): { capability?: boolean } | { failure: ValidationFailure }`.
  - Absent input returns `{}`; a boolean input returns `{ capability: value }`; any other shape returns `{ failure: { code: 'validation_failed', message: 'request could not be processed' } }` — the generic envelope, with no capability echo.
  - Export an interface `PasskeyCapabilityView` with `prfSaltCapability?: boolean` for the authenticated login response surface.
  - Carry the exact comments `no unlock decision here` and `no persistence here` next to the parser; both strings are AC-checked and must not be softened.
- In `apps/gateway/src/auth/capability.spec.ts`, name the fixture exactly `TKT-404d carries prf_salt_capability without a decision`; assert the three-state mapping, the generic rejection of a non-boolean value and the absence of any unlock-route or persistence call.
- Regenerate gateway proto TypeScript with `bunx nx run gateway:proto-generate`; do not hand-edit `apps/gateway/src/proto/**`.
- Test command uses the verified Nx project name `gateway`: `bunx nx test gateway --testPathPattern=capability.spec.ts --runInBand --skip-nx-cache --verbose`. The bare `--testNamePattern` selector is not sufficient: a missing fixture can make Jest report success on zero matched tests, so the AC pairs the runner exit with a `Tests: ... passed` line and a named `✓` case guard.
- No live venue, port-forward or service start is involved; all verification is local and hermetic.

## Plan

1. Add the two proto fields with their comments and regenerate gateway proto TypeScript through `gateway:proto-generate`.
2. Add the DTO parser, view interface, generic error mapping and the named spec; run the scoped gateway test and paste command + exit into `## Verification`.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Carry the capability as `optional bool` at enrollment and login rather than bytes or an enum. | TKT-404c already fixed the stored shape as a nullable boolean; mirroring it keeps model and wire in one three-state vocabulary and structurally prevents PRF output or salt bytes from crossing. A named enum would invent a fourth standing-bearing value; bytes would reopen the server-known material ADR-017a D3 forbids. | **Bytes or base64 field** (rejected: key-material channel and new decoding surface); **enum with `unknown` member** (rejected: drift from the stored shape); **two separate booleans for probe success and salt capability** (rejected: invites conflicting states). |
| 2026-11-25 | Use `StoreWrappedKeysRequest` field 12 and `FetchWrappedKeysResponse` field 14 in the existing auth proto. | Those are the next free numbers in the two messages that already carry enrollment and login wrapped positions between Gateway and Core; adding new messages or a new service would duplicate the RPC boundary ADR-017 §0 already pins. | **New dedicated RPC** (rejected: extra surface with no owner); **recycle reserved or used numbers** (rejected: wire compatibility); **put the field in an unauthenticated response** (rejected: capability oracle). |
| 2026-11-25 | Gateway parses shape only; all errors collapse to the generic `validation_failed` envelope. | ADR-017a's non-enumeration posture and the parent's R4 forbid a distinct probe-failure signal; the gateway is proxy-only under ADR-017 §0, so it cannot choose an unlock route or write a repository. | **Capability-specific error code or message** (rejected: enumeration oracle); **gateway-side unlock selection** (rejected: business logic outside the proxy and ahead of the 404a pin); **persist the result in the gateway** (rejected: TKT-404c owns storage). |
| 2026-11-25 | Scope the gateway test to a named fixture in `capability.spec.ts` with positive pass guards. | The verified Nx project is `gateway`; a bare `--testNamePattern` can report success on zero tests when a fixture is missing or renamed, which would be a vacuous green. A named fixture plus a `✓` output guard and a `Tests: ... passed` line makes the bar fail closed. | **Whole `nx test gateway` suite** (rejected: red for unrelated pre-existing failures); **no named fixture** (rejected: vacuous green); **guessing an `@csprng/` project name** (rejected: verified Nx name is `gateway`). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `backend-dev` — the implementing lane accountable for the next action. | At cut the field was `backend-lead`, a lead pointer rather than the implementing lane; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead accountable for the next action, and this child's next action is the proto plus gateway DTO owned by `backend-dev`. `architect` is excluded because it authors ADRs, not tickets. | Leave the lead/PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [ ] **AC1 — Proto enrollment leg carries the field. (R1, R2)**
      Pass bar: `grep -qE 'optional bool prf_salt_capability = 12;' proto/csprng/auth/v1/auth.proto` → exit 0.
- [ ] **AC2 — Proto login leg exposes the field. (R1, R2)**
      Pass bar: `grep -qE 'optional bool prf_salt_capability = 14;' proto/csprng/auth/v1/auth.proto` → exit 0.
- [ ] **AC3 — Gateway DTO parser exists. (R3)**
      Pass bar: `grep -Fq 'export function parsePrfSaltCapability' apps/gateway/src/auth/dto.ts` → exit 0.
- [ ] **AC4 — Generic error message is pinned. (R4)**
      Pass bar: `grep -Fq 'request could not be processed' apps/gateway/src/auth/dto.ts` → exit 0.
- [ ] **AC5 — No-decision boundary is pinned. (R3)**
      Pass bar: `grep -Fq 'no unlock decision here' apps/gateway/src/auth/dto.ts` → exit 0.
- [ ] **AC6 — No-persistence boundary is pinned. (R3)**
      Pass bar: `grep -Fq 'no persistence here' apps/gateway/src/auth/dto.ts` → exit 0.
- [ ] **AC7 — The named fixture exists. (R5)**
      Pass bar: `grep -Fq 'TKT-404d carries prf_salt_capability without a decision' apps/gateway/src/auth/capability.spec.ts` → exit 0.
- [ ] **AC8 — The scoped gateway test passes with the named case. (R5)**
      Pass bar: `out=$(bunx nx test gateway --testPathPattern=capability.spec.ts --runInBand --skip-nx-cache --verbose 2>&1) && echo "$out" | grep -qE 'Tests:.*[1-9][0-9]* passed' && echo "$out" | grep -qF '✓ TKT-404d carries prf_salt_capability without a decision'` → exit 0. The source guard in AC7 plus both output guards prevent a zero-match vacuous green.
- [ ] **AC9 — The consumed 404c shape is stated. (R6, R7)**
      Pass bar: `grep -Fq 'nullable boolean' docs/tickets/TKT-404c-credential-capability-metadata-model.md` → exit 0.
- [ ] **AC10 — Accepted ADR-017a is cited. (R7)**
      Pass bar: `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404d-capability-transport-contract.md` → exit 0.
- [ ] **AC11 — All six sibling slices are named. (R7)**
      Pass bar: `test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404d-capability-transport-contract.md | sort -u | wc -l)" -eq 7` → exit 0.
- [ ] **AC12 — No capability bytes cross on the wire field. (R1)**
      Pass bar: `! grep -qE 'bytes prf_salt_capability|string prf_salt_capability' proto/csprng/auth/v1/auth.proto` → exit 0.

## Verification

Verified at cut: `bunx nx show projects` returns `["@csprng/admin-e2e","@csprng/web-e2e","gateway","signal","admin","core","@csprng/web","ops","ai"]`, and `apps/gateway/project.json` defines `test` with `jestConfig: apps/gateway/jest.config.ts`; the selector is therefore `gateway`. Implementation bars are owed at close; no service, venue or port-forward is involved.

```
AC1  grep -qE 'optional bool prf_salt_capability = 12;' proto/csprng/auth/v1/auth.proto   → owed at close: exit 0
AC2  grep -qE 'optional bool prf_salt_capability = 14;' proto/csprng/auth/v1/auth.proto   → owed at close: exit 0
AC3  grep -Fq 'export function parsePrfSaltCapability' apps/gateway/src/auth/dto.ts       → owed at close: exit 0
AC4  grep -Fq 'request could not be processed' apps/gateway/src/auth/dto.ts               → owed at close: exit 0
AC5  grep -Fq 'no unlock decision here' apps/gateway/src/auth/dto.ts                      → owed at close: exit 0
AC6  grep -Fq 'no persistence here' apps/gateway/src/auth/dto.ts                          → owed at close: exit 0
AC7  grep -Fq 'TKT-404d carries prf_salt_capability without a decision' <spec>            → owed at close: exit 0
AC8  bunx nx test gateway --testPathPattern=capability.spec.ts ...                        → owed at close: exit 0, named ✓ case present
AC9  grep -Fq 'nullable boolean' docs/tickets/TKT-404c-...md                              → PASS (exit 0)
AC10 grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404d-...md            → PASS (exit 0)
AC11 distinct TKT-404[a-g] IDs                                                            → PASS (7)
AC12 no bytes/string capability field in proto                                           → owed at close: exit 0
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | project-manager (author/cutter) | Cut placeholder — QA gates owed, not run | `Status: draft`; no verdict at cut. At close: scoped gateway suite with coverage, TS static checks, team-lead code review `A` or `A+`, read-only doc-integrity gate, then lead close verdict with full commit SHAs. |

## Files touched (TKT-404d)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404d-capability-transport-contract.md | 2026-11-25 | TBD (cut commit) |
| proto/csprng/auth/v1/auth.proto | 2026-11-25 | TBD (two fields + comments) |
| apps/gateway/src/auth/dto.ts | 2026-11-25 | TBD (parser, view, generic envelope) |
| apps/gateway/src/auth/capability.spec.ts | 2026-11-25 | TBD (named fixture) |

Generated gateway proto TypeScript is regenerated through `gateway:proto-generate` and stays gitignored; it is not listed as a committed artifact.

## Risks / open questions

- Field numbers 12 and 14 are next-free at cut; if another lane occupies either first, renumber both proto fields in one commit and record the reason here before landing.
- The capability value is exposed only on the authenticated fetch response; any new unauthenticated surface carrying it would be a capability oracle and a scope breach.
- A future pin may re-enable the PRF arm (TKT-404a); until then the exposed value must not be read as a request to use PRF unlock.
- The gateway's generic validation envelope is inherited, not redefined; a capability-specific status code would break ADR-017a's no-enumeration posture.
