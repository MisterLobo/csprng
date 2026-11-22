<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-012f: Booking-fee value representation — one int64 minor-unit value for fixed and percent alike, closed option consts, percent as an interpretation carve-out (lettered sibling of ADR-012e, by addition)

- **Status:** draft
- **Tags:** database, backend, security — max 3, most-specific first
- **Date:** 2026-11-22
- **Linked ticket:** `docs/tickets/TKT-316f-booking-fee-schema-and-live.md` (open, dispatched). This ADR, once `accepted`, **supersedes TKT-316f R1's `fee_value` decimal-string / `numeric(11,2)` / regex reading for BOTH fee modes**, and names the implementation revision that ticket must make. **This file does not edit, open, close, tick, or dispatch that ticket** — the revision is a named follow-up, owned by the ticket's own lead, dispatched by the user's separate ruling.
- **Author:** architect · **Reviewers:** `security` (the security half — no float at any wire/DB boundary, fail-closed closed option sets, no money/percent confusion, no PII/amount echo introduced by the new types) · `backend-lead` (the buildability half — proto wire-type change, typed const carriers in Go/TS/C#, the TKT-316f follow-up's expressibility) · `database-lead` (the schema half — `BIGINT` vs `numeric(11,2)`, Go-first model≡SQL regeneration, TEXT enums staying TEXT with no DB CHECK). The author may not be the sole reviewer. There are three summoned halves; the overall grade is the lowest half grade.
- **Parent ADR:** [ADR-012e-enterprise-standard-cadence-artefacts.md](ADR-012e-enterprise-standard-cadence-artefacts.md) (**accepted 2026-11-15; byte-frozen; cited by file and line only, never edited by this file**). This sibling **amends it by addition** — it pins the house money representation for a surface ADR-012e did not own (booking-fee config), while inheriting ADR-012e's minor-unit discipline and two-decimal display rule without narrowing or rewriting any of its bytes.
- **Other cited ADRs:** [ADR-041-tenant-admin-journey-transport.md](ADR-041-tenant-admin-journey-transport.md) (accepted — the PATCH carrier this value rides) · [ADR-008-payment-provider.md](ADR-008-payment-provider.md) (accepted — Stripe manual capture; the app-fee class) · [ADR-029-settlement-merchant-of-record.md](ADR-029-settlement-merchant-of-record.md) (accepted — MoR topology; fee application at charge time is out of scope here). None is edited.
- **Measurement HEAD:** `a12b439a3` (2026-11-22). The working tree carries many foreign uncommitted hunks; every `file:line` below was read against this HEAD and each cited fact is stable against those hunks. Claims that drift with the tree are marked *measured — re-verify at review*.

> **What this is, and is not.** This ADR is a **lettered sibling under ADR-012e's parent number**, on its own lifecycle, that amends by addition: it does not edit one byte of ADR-012e or any accepted ADR, does not open/tick/dispatch TKT-316f, does not change any source, proto, schema, or ticket, and **authorises nothing until the user accepts it**. `draft` is its only status at cut; no agent sets `accepted`. Its force, on acceptance, is a *contract pin* that TKT-316f's implementation must be revised to before that ticket proceeds — by the ticket's own lead, at the user's dispatch, with its own gates. The fee's application at booking charge time stays owned by TKT-188f and is untouched here.

## Purpose

`fee_value` has no accepted ADR ruling its representation. TKT-316f R1 (`TKT-316f:24`) pins it as a **decimal string** with `numeric(11,2)` storage and regex `^\d{1,9}(\.\d{1,2})?$`; its only recorded rationale is "avoid float64 scans" (`:48`) — which rules out `float64`, but never actually considered the house's **integer minor units**, the form ADR-012e already accepted for every money amount (`ADR-012e:78-79`, `:190`, `:225`, `:294`, and the two-decimal display rule at `:390`). The user's 2026-11-22 rulings settle the gap: **one int64 minor-unit field for both fee modes** ("wait the fee_value can be fixed amount though so use the int minor"), with the value options **closed and named** ("also use enums to make the value options clear" — corrected to "use enums or consts"). Without this ADR, the revision would be improvised inside an in-flight ticket, and "percent" would be miscast as a currency amount — a semantic error with no currency or exponent to divide by. This ADR makes the representation one ruled decision, now, before the code change proceeds.

**The Goal, in one sentence:** pin a single canonical `fee_value` representation — **int64 integer minor units on every leg**, where a currency `fixed` value is minor units of the tenant's currency and a `percent` value is hundredths of a percent (interpretation/display only, never currency), with `fee_application`/`fee_kind` as closed, named option sets at every layer — and supersede TKT-316f R1's decimal-string reading by addition for both modes once accepted.

## Audience

- **architect:** owns this ADR — the placement (lettered sibling, by addition), the single-field int64 ruling, the percent interpretation carve-out, the per-layer closed-option choices, and the supersession contract. Owns no implementation.
- **security:** **reviewer.** Owns the security half — no `float64`/JS `number` at any wire or DB boundary; the zero-value `UNSPECIFIED`/empty-string refusal is fail-closed; a `percent` value can never be formatted with a currency symbol, divided as money, or echoed as a charge amount; the closed option sets admit no off-enum value at any seam.
- **backend-lead:** **reviewer.** Owns the buildability half — the `string` → `int64` wire-type change at the existing proto field numbers, the typed const carriers in Go/TS/C#, the migration regeneration path (no `migrate diff` instrument exists; `TKT-316f:50,:117`), and whether the named TKT-316f follow-up is expressible without widening other lanes.
- **database-lead:** **reviewer.** Owns the schema half — `BIGINT` vs the landed `numeric(11,2)` (`000062_booking_fee.up.sql:86`), the Go-first model≡SQL regeneration, and the fact that `fee_application`/`fee_kind` stay TEXT with the service as sole validator (no DB CHECK at this cut, per `TKT-316f:190`).
- **backend-dev / frontend-dev / ops lane:** implementers **only** under the post-acceptance TKT-316f revision and the user's dispatch; nothing here dispatches them.
- **product:** owns any future change to the two closed option sets or to the percent bound; not dispatched here.
- **project-manager:** owns the `docs/adr/README.md` index row at promotion; the `draft` row present at cut mirrors the file's state at the user's direction and sets nothing.
- **devops-qa:** runs the doc-integrity gate (final, read-only); nothing else.

## Context

Facts only; measured at HEAD `a12b439a3` or cited to a record that was.

### C1 — The house money representation is integer minor units (cited, never re-derived)

1. **ADR-012e is accepted and byte-frozen** (`ADR-012e:5`: "accepted (user, 2026-11-15 …)"). Its body is cited by line, never rewritten.
2. **Plan prices are integer minor units**: `enterprise-monthly` `unit_amount = 150000` and `enterprise-annual` `unit_amount = 1800000` ("$1,500.00" / "$18,000.00" at `ADR-012e:78-79`). The parser pin is "**integer minor-unit amounts**" (`:190`, restated at `:225` and in the enforcement surface at `:294`). The display rule is exact: "**Minor-unit formatting is exactly two decimals, the ISO code is the literal `USD`**" (`:390`). This is the house representation for money; a new money-bearing surface inherits it rather than inventing a second encoding.
3. **No float discipline is already the rule** (ADR-012e parser strictness at `:190`, fail-closed parse at `:192`); TKT-316f R1 agrees on that point (`:24`) but stops short of the integer form.

### C2 — What TKT-316f currently pins, and why it is the wrong shape

4. **R1** (`TKT-316f:24`): "`fee_value` is a decimal string on every leg … `0.00 <= v <= 999,999,999.99` … `^\d{1,9}(\.\d{1,2})?$` with NUMERIC scale 2. No Go float or JS number crosses a wire or DB boundary." Its sole rationale is at `:48`: "string `FeeValue` by deliberate design … avoids upstream float64 scans of NUMERIC columns."
5. **The 2026-11-21 bound row** (`TKT-316f:114`) canonicalised `numeric(11,2)` / `{1,9}` to match the shipped stub's `999_999_999.99` (`store.ts:20`, `page.tsx:140`); it never weighed integer minor units. The 2026-11-22 row (`:124`) relaxed only the Bun model tag to `type:numeric` so dev AutoMigrate can parse it. **Neither row chose string over integer on the merits** — the string form was inherited from the 2026-11-12 `numeric(10,2)` ruling and its "Bun tooling pain" is a symptom of the non-integer form, not an argument for it.
6. **The fields are already landed at HEAD** (*measured — re-verify at review*): `proto/csprng/tenant/v1/tenant.proto:191-193` carries `string fee_application = 15; string fee_kind = 16; string fee_value = 17;` and `:295-297` carries `optional string fee_application = 9; optional string fee_kind = 10; optional string fee_value = 11;`. The migration `apps/core/migrations/000062_booking_fee.up.sql:84-86` lands `fee_application text`, `fee_kind text`, `fee_value numeric(11,2) NOT NULL DEFAULT '0.00'`, with the value-form comment at `:26-27`. The proto already uses the `UNSPECIFIED = 0` convention elsewhere (`tenant.proto:145-146`, `TENANT_STATUS_UNSPECIFIED`), so zero-value sentinels are a house idiom, not a new invention.

### C3 — The user's 2026-11-22 rulings (verbatim, by addition)

7. **"wait the fee_value can be fixed amount though so use the int minor"** — the value field is **always** an integer minor-unit value, for `fixed` **and** `percent`. There is **no** separate string/decimal form for fixed amounts and **no** "string for fixed, int for percent" split. One field, one canonical representation; `fee_kind` discriminates **meaning only**.
8. **"also use enums to make the value options clear"**, corrected in the same session to **"use enums or consts"** — the options must be **closed and named at every layer**, self-documenting and fail-closed, with no bare `"commission"` / `"fixed"` literals at call sites. The mechanism per layer is this ADR's call, with the trade-off recorded (§Decision D4, decision log).

### C4 — Arithmetic that forces int64 (not a preference)

9. The pinned max `999,999,999.99` is **`99,999,999,999` minor units**, which **exceeds int32's `2,147,483,647`** and fits `int64`. `BIGINT` is therefore the only 64-bit integer column that preserves the ruled bound. Percent's `0..100.00` is `0..10000` hundredths, which fits int32 — but it rides the same field, so the field's width is set by the fixed maximum.
10. `12.50%` as integer hundredths of a percent is `1250`; `30.00` USD as currency minor units is `3000`. In both cases the stored/wire integer is the **value of record**; division by 100 is a **display/interpretation** step, never a storage or wire transformation.

### C5 — Boundaries and what is explicitly out of scope

11. TKT-316f's patch semantics (`TKT-316f:84`, `:53-58`): an **absent** field means "leave unchanged" on a partial patch; a **present-but-empty** string is a validation failure. That semantics is preserved for the typed values (D5).
12. The fee is **configuration** at this cut; applying it at booking charge time is owned by **TKT-188f** and is out of scope (`TKT-316f:70`, `:111`). Multi-currency conversion settles in TKT-093 / ADR-029, elsewhere. ADR-012e's two-decimal display rule (`:390`) is the only exponent ruling inherited here; no other exponent is opened.

## Decision

Numbering is fresh within this sibling (`D1`–`D8`); no ADR-012e number is reused, renumbered, or edited. Every rule states its reasoning and its failure direction. **No rule here dispatches a build or edits a ticket.**

**D1 — One canonical `fee_value`: int64 integer minor units, for both modes.**

> `fee_value` is an **`int64` integer minor-unit value on every leg** — Go domain, Bun model, proto wire, generated stubs, migration, ops DTO, and admin client. It is a **single field** with a **single representation**. For `fee_kind = fixed`, the integer is minor units of the tenant's currency (`3000` = `$30.00` at two decimals). For `fee_kind = percent`, the integer is **hundredths of a percent** (`1250` = `12.50%`). **There is no string or decimal form for fixed amounts anywhere**, and no "string for fixed / int for percent" split. `fee_kind` discriminates interpretation, never storage or wire type.

- Reasoning: the user ruled "use the int minor" for a value that "can be fixed amount" — the clarification explicitly closes the split; ADR-012e's house rule is integer minor units (`ADR-012e:78-79`, `:190`, `:225`, `:294`); two encodings for one value guarantee drift and reintroduce the float/parse surface the string form carried.
- Fail direction: any `string`/`float64`/JS `number` carrying `fee_value` across a wire or DB boundary is a defect class, refused at the seam; no value is accepted in a non-integer form.

**D2 — Width: `int64` / `BIGINT`, not int32.**

> The Go field is `int64`, the proto wire type is `int64`, and the column is **`BIGINT`**. Reasoning is arithmetic, not taste: the pinned `999,999,999.99` is `99,999,999,999` minor units (C4:9), past int32's ceiling. Display rounds to exactly two decimals per `ADR-012e:390`; the integer is the value of record.

- Reasoning: int32 silently truncates a value the ticket already pins as legal; int64/BIGINT preserves the whole ruled range with no widening decision left to an implementer.
- Fail direction: a numeric column narrower than BIGINT, or a 32-bit wire carrier, fails review — not a warning.

**D3 — The percent carve-out is INTERPRETATION/DISPLAY ONLY.**

> For `fee_kind = percent`, the stored/wire integer is hundredths of a percent, bound **`0..10000`** (`0..100.00%`), and display is `value / 100` followed by the literal `%`. This integer is **NOT currency minor units**: it has **no currency and no exponent**, must **never** be formatted with a currency symbol or ISO code, must **never** be divided as money (no `/100` → `$`-render pipeline), and must never be echoed as a charge amount. The same `int64` field and the same `BIGINT` column carry both modes — the carve-out changes neither the type nor the carrier.

- Reasoning: percent has no currency/exponent; applying ADR-012e's money formatting to `1250` would render `$12.50` where `12.50%` is meant — a money-semantic error on a billing surface.
- Fail direction: any code path that formats a `percent` value with `$`/`USD` or feeds it to a charge calculation is a defect; the `fee_kind` discriminator is checked before any reader interprets the integer.

**D4 — Closed, named option sets at every layer ("enums or consts" — per-layer choice with reasoning).**

> `fee_application ∈ {commission, surcharge}` and `fee_kind ∈ {fixed, percent}` are **closed option sets** at every layer — self-documenting, fail-closed, with **no bare string literals at call sites**. The user ruled "use enums or consts"; this ADR chooses the mechanism per layer:
>
> | Layer | Mechanism ruled | Reasoning |
> | ----- | --------------- | --------- |
> | **Proto / wire** | **Keep `string` fields at the existing numbers; pin the closed allowed values as a NAMED CONST SET in the contract docs** (e.g. `FEE_APPLICATION = {commission, surcharge}`, `FEE_KIND = {fixed, percent}`). Do **not** convert to proto `enum`. | The fields are **already landed** (`tenant.proto:191-193`, `:295-297`, C2:6). `string` → `enum` is a **breaking wire-shape change on a landed contract** and forces regeneration plus a translation at the C#/TS edges for no new guarantee — a closed const set gives the same self-documenting values with **zero wire churn**. The one unavoidable wire-type change is `fee_value` (D1/D6); this cut keeps the break to exactly that field. |
> | **Go (domain + Bun + service)** | **Typed string constants** — `type FeeApplication string`, `type FeeKind string`, with `const FeeApplicationCommission FeeApplication = "commission"`, `…Surcharge`, `FeeKindFixed = "fixed"`, `FeeKindPercent = "percent"` — plus a closed-set `Valid()` / parser. The Bun model stores the TEXT bytes through the typed string; the validator accepts only the typed set. | This is the "consts" option; it preserves the landed TEXT column and the existing wire bytes while making off-enum values unrepresentable at call sites and in the validator. A Go string-backed type is the natural carrier for a TEXT column with a service-side closed set. |
> | **TypeScript (admin)** | **String-literal union or `as const` object** for `TenantDetail` and the `patchTenant` body. | Replaces open `string`; the options are visible in the editor and at compile time with no runtime cost and no wire change. |
> | **Ops C#** | **Typed `enum` with an explicit string mapping at the DTO edge** (or a closed const set of `const string` values). | "Enums or consts" — a type, **not duplicated business logic**: the ticket pins ops thin (`TKT-316f:112`); a type/mapping mirrors the contract's closed set without a second validation regime. |
> | **DB** | Columns **stay TEXT** (`fee_application`, `fee_kind`); the **service is the sole fail-closed validator**; **no DB `CHECK` at this cut** (per the recorded risk at `TKT-316f:190`). | The enum/const is a **type-level guarantee**, not new DDL. A CHECK would be a second enforcement authority and is a follow-up with its own gate. |
>
> A value outside either closed set is a validation refusal at the core (`JourneyError{Code: CodeValidationFailed}` → 400), exactly as TKT-316f R5 pins (`TKT-316f:28`).

- Reasoning: "also use enums to make the value options clear" is satisfied by **closed, named options**; choosing consts on the wire and typed enums/consts inside each runtime keeps the landed contract intact while making every option list explicit and compile/runtime-enforced.
- Fail direction: a bare `"commission"`/`"surcharge"`/`"fixed"`/`"percent"` literal at a call site, or an open `string` type in a client/DTO, is a defect; an off-set value is refused, never defaulted.

**D5 — Empty/UNSPECIFIED is a refusal; absent is unchanged (patch semantics preserved).**

> A present-but-empty `fee_application`/`fee_kind` (or a proto `UNSPECIFIED`-equivalent) is a **validation refusal**, never a default. An **absent** field on a partial patch still means "leave unchanged" (`TKT-316f:84`, `:53-58`). The closed parser is applied only to values that are actually present. The zero-value `UNSPECIFIED` convention already exists in this proto (`tenant.proto:145-146`) and is reused as the fail-closed sentinel concept where an enum is chosen at a non-wire layer.

- Reasoning: a default-allow on empty would silently overwrite a persisted fee with a value nobody chose; TKT-316f already pins empty-as-failure and this ADR does not relax it.
- Fail direction: empty or off-set ⇒ 400, record unwritten; absent ⇒ unchanged; no third behavior.

**D6 — Supersession of TKT-316f R1 BY ADDITION, and the required follow-up.**

> This amendment **supersedes TKT-316f R1's `fee_value` decimal-string / `numeric(11,2)` / `^\d{1,9}(\.\d{1,2})?$` reading for BOTH `fixed` and `percent`, by addition** — the ticket's existing rows and bytes stand as landed record and are **not edited by this file**. On **acceptance**, TKT-316f's implementation must be revised to the pinned form before it proceeds:
>
> 1. **Bun model** (`apps/core/internal/models/public.go` + `tenants_bun.go`): `FeeValue` becomes `int64`; the numeric-with-scale tag and the `test for parseable numeric tag` accommodation (`TKT-316f:124`) are replaced by a plain integer mapping. `FeeApplication`/`FeeKind` become the typed string constants of D4.
> 2. **Proto wire**: `fee_value` becomes `int64` at the **existing** field numbers (`PatchTenantRequest = 11`, `TenantDetail = 17`); `fee_application`/`fee_kind` stay `string` at 9/10 and 15/16 with the named const set of D4. **This is a wire-type change** (`string` → `int64` is varint vs length-delimited — wire-incompatible with any shipped reader); the TKT-316f follow-up must confirm no shipped consumer and, if one exists, **reserve the old numbers and add fresh int64 fields** instead. This check is a named condition of the follow-up, not a new ruling here.
> 3. **Migration SQL**: the authoritative column becomes `BIGINT` with an **integer-literal zero default** (`0`, never the decimal-string `'0.00'` of `000062:86`); the Go-first chain is regenerated (no `migrate diff` instrument exists — `TKT-316f:50`, `:117`), model + `.up.sql` + `.down.sql` + ERD refresh land in one commit; the `000062` bytes are superseded by a **new** migration, never edited in place.
> 4. **Stub conversion**: regeneration through `apps/core/buf.gen.yaml` (no generated byte hand-edited); the admin client's JS-number → two-fraction-digit-string conversion (`TKT-316f:87`, `:191`) is replaced by an integer parse/validation at the same seam; the stub store's unit semantics follow.
> 5. **Closed option sets** land in Go, TS, and C# per D4; the validator uses the typed set; no bare literals.
>
> Ticket ACs, evidence, status, and decision log are revised by **that ticket's own lead** under the user's dispatch — not by this ADR.

- Reasoning: the user ruled the int-minor representation before the code change proceeds; the honest carrier is an accepted ADR that names the exact follow-up while leaving another lane's ticket untouched.
- Fail direction: a TKT-316f landing that still carries `string`/`numeric(11,2)` `fee_value` after this ADR is accepted is contract drift, refused at review.

**D7 — No float at any boundary; integer is the value of record.**

> The canonical wire carrier is the **proto `int64`** (D6.2); where a text transport makes a binary int64 impossible, the fallback is an **integer-string** (`"3000"`, `"1250"` — ASCII digits, **no decimal point**), never the old two-decimal string. No `float64`, no fractional value, and no decimal-point-bearing string crosses a wire or DB boundary carrying `fee_value`; the DB column is `BIGINT` (D2). A JS `number` is permitted **only as an in-memory rendering value** and must be an exact integer within `Number.MAX_SAFE_INTEGER` — the pinned max `99,999,999,999` is far below that ceiling, so no precision is lost; it is never the wire or DB representation. Conversion to display text happens **only** at the render edge, from the integer, by integer division by 100 with an explicit two-decimal format (`ADR-012e:390`) for `fixed`, or `/100` + `%` for `percent`. This restates and strengthens the ADR-012e discipline (`ADR-012e:190`, `:192`) for this surface.

- Reasoning: float64 was the original feared drift (`TKT-316f:24`, `:48`); the integer form removes it by construction rather than by discipline. Naming the integer-string fallback explicitly prevents an implementer from "temporarily" reverting to the old decimal string when a JSON boundary appears.
- Fail direction: any fractional value, decimal-point string, or float-typed carrier of `fee_value` is a defect at every seam from proto to DB to UI.

**D8 — Scope fence.**

> In scope: the representation of `fee_value`, `fee_application`, `fee_kind` and their typed carriers on the TKT-316f config path. **Out of scope:** the booking charge-time application of the fee (**TKT-188f** owns it); currency exponent handling beyond ADR-012e's pinned two decimals (`:390`); multi-currency conversion (TKT-093 / ADR-029); any new DB CHECK; any new fee option or percent bound beyond the ruled `0..10000`; any change to TKT-316f's status, ACs, or dispatch.

- Reasoning: the fence keeps this amendment a representation ruling, not a charge-pipeline or pricing redesign.
- Fail direction: anything outside the fence requires its own ADR or ticket ruling — nothing widens by convenience.

## Alternatives rejected

| Rejected option | Why rejected |
| --- | --- |
| **Decimal string / `numeric(11,2)` / `^\d{1,9}(\.\d{1,2})?$` (TKT-316f R1), for fixed or for both modes** | Inherited from the 2026-11-12 `numeric(10,2)` ruling; no ADR ever chose it over integer minor units (C2:5); it caused the Bun `parseLen` failure and the follow-up tag relaxation (`TKT-316f:124`); it contradicts the house representation (`ADR-012e:78-79`, `:190`, `:294`). Superseded by addition for **both** modes (D6), including fixed amounts. |
| **`float64` / JS `number` as the value of record** | Precision drift — the exact risk TKT-316f R1 and ADR-012e's parser strictness exist to avoid (`:24`, `ADR-012e:190`, `:192`). |
| **Storing percent in currency minor units (e.g. treating `1250` as `$12.50`)** | Semantic error: percent has no currency and no exponent; formatting `12.50%` as a money amount produces a false charge figure (D3). |
| **A "string for fixed / int for percent" split, or two separate fields** | Explicitly closed by the user's clarification ("use the int minor" for a value that "can be fixed amount"): one field, one representation; `fee_kind` discriminates meaning only (D1). |
| ** proto `enum` for `fee_application`/`fee_kind` on the wire** | Breaking wire-shape change on an already-landed contract (`tenant.proto:191-193`, `:295-297`); forces re-regeneration and cross-language mapping for no new guarantee; a closed const set gives the same named options with zero wire churn (D4). "use enums **or consts**" — consts are the lower-risk carrier here. |
| **int32 / INTEGER column** | The pinned max `999,999,999.99` is `99,999,999,999` minor units — past int32 (C4:9); silent truncation of a legal value. |
| **DB `CHECK` constraint for the option sets or bounds** | A second enforcement authority; TKT-316f already records the no-CHECK risk and its own escalation trigger (`:190`). The enum/const is a type-level guarantee; a CHECK is a separate gated change. |
| **Editing ADR-012e in place, or editing TKT-316f to pre-empt the follow-up** | Accepted ADRs are byte-frozen; by-addition only. The ticket is another lane's open slice; this ADR names the revision, never performs it. |

## Consequences

### What becomes true

- One integer carrier for fee value; the house money representation extends to booking-fee config without a second encoding.
- The percent case is explicit and cannot be mistaken for money; `fee_kind` is the sole interpreter.
- Every option list is named and closed at each layer; off-set values are unrepresentable or refused.
- TKT-316f has a named, bounded revision to perform after acceptance — no improvisation at build time.

### What becomes harder

- One intentional wire-type change (`fee_value` `string` → `int64`) with a shipped-consumer check owed by the TKT-316f follow-up (D6.2); regeneration is mandatory, not optional.
- The admin stub's number→string conversion is replaced by an integer parse at the same seam; the fee specs must assert integer minor units, not formatted decimals.
- Two code paths (fixed display, percent display) must consult `fee_kind` before rendering; that consultation is the fail-closed point.

### Honest state at cut

- **No code, proto, schema, or ticket was changed by this file.** The landed `numeric(11,2)` column (`000062:86`) and `string` proto fields remain until the accepted follow-up lands. The gates owed at review are `gate-adr-review-integrity.mjs`, `gate-doc-integrity.mjs`, and the two session-stamp gates; none is claimed green by this author at cut. `draft` is the only status set; acceptance is the user's alone.

## Deferred

Every row carries owner, what it blocks, and trigger. Nothing is decided by omission.

| # | Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- | --- |
| D-1 | **TKT-316f implementation revision** (model int64, proto int64 wire, BIGINT migration, integer stub conversion, closed option sets) | **backend-lead** + **database-lead** (with frontend-dev for the admin seam) | The fee config path carrying the pinned representation | This ADR's `accepted` + the user's separate dispatch of the revision |
| D-2 | **Shipped-consumer check before the wire-type change** (D6.2): confirm no shipped reader of `string fee_value`; if one exists, reserve old numbers + add fresh int64 fields | **backend-lead** | Safe regeneration of the proto contract | The TKT-316f revision's design pass |
| D-3 | **Fee application at booking charge time** | **TKT-188f** (own lane) | Any actual commission/surcharge effect | TKT-188f's own dispatch — never this ADR |
| D-4 | **Currency exponent beyond two decimals; multi-currency conversion** | **product** + the TKT-093 / ADR-029 lane | Any non-USD or non-two-decimal fee | A product ruling + its own ADR |
| D-5 | **DB CHECK for option sets / bounds** | **security** + **database-lead** | A second fail-closed authority at the column | The escalation trigger recorded at `TKT-316f:190` |
| D-6 | **ADR index row status promotion** | **project-manager** | Index currency at `reviewed`/`accepted` | This ADR's promotion act (user-acceptance is user-only) |
| D-7 | **Final review + acceptance** (three half re-reads at ≥ `B−`, then the user's `accepted`) | **user** (acceptance) + the three reviewers | Everything in this ADR | The user's act, alone |

## Explicit not-decided list

1. **Exact proto mechanism for the closed option set** — a named const set in contract docs is ruled here; an in-file proto `enum` is rejected for wire-compatibility reasons (D4), not forever. Owner: **backend-lead**; trigger: a future wire-breaking release with a shipped-consumer inventory.
2. **Whether a percent value may ever be operator-editable beyond `0..10000`** — ruled bound stands at this cut. Owner: **product**; trigger: a product ruling + ADR amendment.
3. **Any change to TKT-316f's AC text, status, or dispatch** — owned by that ticket's lead and the user. Nothing here pre-empts it.

## Enforcement surfaces

Named honestly; **none of the rows below is built by this ADR** — each is an obligation of the post-acceptance TKT-316f revision.

| Surface | Check / bar | Failure direction | HEAD state |
| --- | --- | --- | --- |
| Go domain `FeeValue int64` + typed option consts | integer type at the model/service seam; `Valid()` on both option sets; no bare literals | refuse off-set / non-integer at compile or validation | **not built**; owner backend-dev; acceptance + dispatch |
| Proto `fee_value` → `int64` at 11 / 17; `fee_*` strings with named const set | generated stubs carry `int64`; no hand-edited generated byte; shipped-consumer check filed | refuse if check unmet; regenerate or reserve-and-add | **not built**; owner backend-dev + backend-lead; acceptance + dispatch |
| Migration `BIGINT` + TEXT option columns | Go-first model≡SQL regeneration; model + `.up`/`.down` + ERD in one commit | migration fails ⇒ deploy stops | **not built**; owner backend-dev + database-lead; acceptance + dispatch |
| Admin integer parse at the stub seam | fee specs assert integer minor units (`3000`, `1250`); no float artifact string | test fails on non-integer transmission | **not built**; owner frontend-dev; acceptance + dispatch |
| Percent interpretation guard | `fee_kind` checked before any render; percent never `$`/USD-formatted nor sent to a charge calculation | defect on `$`+percent coupling | **not built**; owner backend-dev + security; acceptance + dispatch |
| Contract accept gate | this ADR `accepted` before the TKT-316f revision lands | refuse revision before acceptance | **owed at review/close** |

## References

- `docs/adr/ADR-012e-enterprise-standard-cadence-artefacts.md` (accepted, byte-frozen) — minor-unit pins `:78-79`, `:190`, `:225`, `:294`; two-decimal display `:390`. Cited, never edited.
- `docs/adr/ADR-041-tenant-admin-journey-transport.md` · `docs/adr/ADR-008-payment-provider.md` · `docs/adr/ADR-029-settlement-merchant-of-record.md` — carrier, app-fee class, MoR topology. Cited, never edited.
- `docs/tickets/TKT-316f-booking-fee-schema-and-live.md` (open, dispatched) — R1 `:24`, rationale `:48`, model `:44-48`, service `:53-58`, proto `:60-61`, stub seam `:87`, decision log `:114`, `:124`, risks `:190`, `:191`. Cited, never edited.
- `proto/csprng/tenant/v1/tenant.proto` — landed fee fields `:191-193`, `:295-297`; `UNSPECIFIED` idiom `:145-146`. Measured at HEAD `a12b439a3`.
- `apps/core/migrations/000062_booking_fee.up.sql` — landed value form `:26-27`, columns `:84-86`. Measured at HEAD.
- `docs/adr/README.md` — review loop, rubric, round cap, lettered-sibling convention (`README:3`). Cited for the slots below.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades this ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade. **Cut as a draft: no grade is issued by the author — every cell below is ungraded.**

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | not yet graded | — |
| B — Goal | not yet graded | — |
| C — Substance | not yet graded | — |
| D — Alternatives | not yet graded | — |
| E — Deferred | not yet graded | — |
| F — Exposure | not yet graded | — |

**Halves and the overall grade:** `security` — security half — not yet graded; `backend-lead` — buildability half — not yet graded; `database-lead` — schema half — not yet graded. **Overall: not yet graded** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-22 | architect (author, no grade) | **NOT YET REVIEWED — full re-read required** | Cut 2026-11-22 at draft HEAD `a12b439a3`. Owed: `security` (full text — the no-float boundary, the fail-closed empty/off-set refusal, the percent-never-currency guard, no amount/PII echo introduced by the typed carriers), `backend-lead` (full text — the `string` → `int64` wire-type change at existing field numbers, the shipped-consumer check, the typed Go/TS/C# const carriers, the TKT-316f follow-up's expressibility without touching another lane's ticket), `database-lead` (full text — `BIGINT` vs the landed `numeric(11,2)`, Go-first model≡SQL regeneration with no `migrate diff` instrument, TEXT option columns with no DB CHECK). Floor `B−`; hard cap 10 rounds; acceptance is the user's alone; `Status` stays `draft`; no grade issued by this author. |

Append one row per review round. `Status: reviewed` requires ACCEPT rows here from every summoned half; `accepted` requires the user's alone.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **This ADR is cut as the lettered sibling `ADR-012f` under ADR-012e, amending by addition; it does not edit ADR-012e or any accepted ADR, and does not edit TKT-316f** | `docs/adr/README.md:3` records the convention: "Verdict-level amendments to an accepted ADR take a lettered suffix under the parent number … each with its own lifecycle (the parent stays byte-frozen …)". `ADR-011a:15` states it is "the only correct shape" for an ADR-011-class amendment; `ADR-004b:10` records the sibling-under-parent discipline with "fresh D-numbers, nothing renumbered, parents cited never rewritten". `012f` is unclaimed (`grep -rn 012f docs/` → no matches; the index goes `012e` → `012g`), so taking it disturbs no reservation, including `012g`. An in-file amendment section (the ADR-012e 2026-11-16 form) is not usable here: those were direct user rulings folded into an **already-accepted** file, while this amendment is a **draft** that must carry its own `Status` and be promoted `draft → reviewed` on dual/triple ACCEPT — a section inside a byte-frozen accepted parent has no such lifecycle. | Editing ADR-012e in place (rejected — byte-frozen, accepted); an in-file section on an accepted parent (rejected — no independent lifecycle to promote); taking `012g` (rejected — already claimed by a draft); a rider on TKT-316f (rejected — another lane's open slice; by silence). |
| 2026-11-22 | **`fee_value` is ALWAYS an int64 integer minor-unit value for BOTH modes — fixed (currency minor units) and percent (hundredths of a percent). No string/decimal form for fixed amounts; no "string for fixed, int for percent" split; one field, one wire type, one BIGINT column; `fee_kind` discriminates meaning only.** Verbatim user ruling: "wait the fee_value can be fixed amount though so use the int minor" | The clarification closes the only ambiguity the inherited decimal-string form left open; the house representation is integer minor units (`ADR-012e:78-79`, `:190`, `:225`, `:294`); the pinned fixed max needs int64, not int32 (C4:9); percent has no currency/exponent, so its carve-out is interpretation only (D3). Two encodings would reintroduce the drift and float/parse surface the string form carried. | Decimal string for fixed (rejected — clarification + house rule); a split representation (rejected — clarification); float64 (rejected — precision drift); int32 (rejected — truncates a legal value). |
| 2026-11-22 | **The fee's option sets are CLOSED AND NAMED at every layer — "enums or consts", per-layer choice with reasoning.** Verbatim user rulings: "also use enums to make the value options clear", corrected to "use enums or consts" | Proto keeps `string` + a named closed const set (wire compatibility on an already-landed contract — D4 trade-off); Go uses typed string constants + `Valid()`; TypeScript uses a literal union / `as const`; Ops C# uses a typed enum with string mapping; DB stays TEXT with the service sole validator. The user's requirement is closed, self-documenting, fail-closed options with no bare call-site literals — satisfied by consts where a wire break would be gratuitous and by typed enums where a local type is free. | Proto `enum` on the wire (rejected — breaking wire-shape change on a landed contract for no new guarantee); open `string` types (rejected — options not visible); DB CHECK (rejected — second enforcement authority; `TKT-316f:190`). |
| 2026-11-22 | **TKT-316f R1's `fee_value` decimal-string / `numeric(11,2)` / regex reading is SUPERSEDED BY ADDITION for BOTH modes once this ADR is accepted; the ticket's implementation must be revised (model → int64, proto → int64 wire, migration → BIGINT, stub → integer minor units, closed option sets), by that ticket's lead at the user's dispatch** | The ticket's string form was inherited, never ADR-ruled, and its Bun tooling pain is a symptom of the non-integer form (`TKT-316f:114`, `:124`); the user ruled the int-minor form before the code change proceeds; an accepted ADR naming the follow-up is the honest carrier, leaving the open ticket's bytes untouched. | Editing the ticket now (rejected — another lane's slice, not this ADR's); leaving R1 standing (rejected — contradicts the accepted house representation and the user's ruling); a silent in-place ADR-012e edit (rejected — byte-frozen). |
| 2026-11-22 | **Draft only; no dispatch, no status beyond `draft`, no ticket/source/schema change; acceptance is the user's alone** | The ADR review loop (`docs/adr/README.md:7-13`) runs to dual/triple ACCEPT before promotion to `reviewed`, and only the user may set `accepted`; the amendment's force attaches on acceptance, and the TKT-316f revision needs its own dispatch ruling. | Setting `accepted` on reviewer ACCEPT (rejected — user-only); revising the ticket at cut (rejected — no dispatch); claiming gates green (rejected — owed at their stages). |
