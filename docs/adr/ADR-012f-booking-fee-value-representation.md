<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-012f: Booking-fee value representation — one int64 minor-unit value for fixed and percent alike, closed option consts, percent as an interpretation carve-out (lettered sibling of ADR-012e, by addition)

- **Status:** accepted (user, 2026-11-22, verbatim "accept ADR-012f"; bases: round-2 all-half ACCEPT at grade A — backend-lead/buildability A, security A, database-lead/schema A — at review HEAD `64f62bfcd`, promoted `reviewed` at `77636ae3`; full-corpus `gate-adr-review-integrity.mjs` REGRESSION=0 at acceptance)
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

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades this ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade. **Final grades filed 2026-11-22 (round 2, review HEAD `64f62bfcd`): all three halves returned ACCEPT at grade A; the author issues no grade of its own.**

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | **A** | All three halves: every tree-state reason cited from the record (ADR-012e minor-unit pins, TKT-316f R1, TKT-293k's `*int32` precedent, TKT-316ab stub, TKT-188f ownership); forcing problem named. Dated 2026-11-22 verdicts in §Review record. |
| **B — Goal** | **A** | All three halves: the decision is bounded and complete across D1–D12 + F1–F4 — one int64 minor-unit representation, fee-only percent carve-out, per-value widths with reasoning, three-class scope fence. |
| **C — Substance** | **A** | All three halves: every rule correct, reachable and expressible — `optional int64` presence carrier, service bounds, `(v*100)::bigint` conversion with a fail-closed guard, typed const carriers, named follow-ups with mechanical checks. |
| **D — Alternatives** | **A** | All three halves: every rejection carries a reason, including bare ALTER with executed evidence, proto3 scalar without presence, and one-global-width rejection grounded in `TKT-293k:174`. |
| **E — Deferred** | **A** | All three halves: every open item carries owner, what it blocks and trigger — TKT-316f revision, TKT-188f charge, TKT-293k carrier, product bounds, promotion gate dependency. |
| **F — Exposure** | **A** | All three halves: every failure direction fails closed — no float, presence-based absent-unchanged, bounds refusal, migration guard, percent-never-currency bar; whole-decision exposure stated. |

**Halves and the overall grade:** `security` — security half — **ACCEPT, A** · `backend-lead` — buildability half — **ACCEPT, A** · `database-lead` — schema half — **ACCEPT, A**. **Overall: A** (lowest half grade; the floor `B−` is cleared). Verdicts dated 2026-11-22 at review HEAD `64f62bfcd`; see §Review record.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-22 | architect (author, no grade) | **NOT YET REVIEWED — full re-read required** | Cut 2026-11-22 at draft HEAD `a12b439a3`. Owed: `security` (full text — the no-float boundary, the fail-closed empty/off-set refusal, the percent-never-currency guard, no amount/PII echo introduced by the typed carriers), `backend-lead` (full text — the `string` → `int64` wire-type change at existing field numbers, the shipped-consumer check, the typed Go/TS/C# const carriers, the TKT-316f follow-up's expressibility without touching another lane's ticket), `database-lead` (full text — `BIGINT` vs the landed `numeric(11,2)`, Go-first model≡SQL regeneration with no `migrate diff` instrument, TEXT option columns with no DB CHECK). Floor `B−`; hard cap 10 rounds; acceptance is the user's alone; `Status` stays `draft`; no grade issued by this author. |
| 2026-11-22 | `backend-lead` | **ACCEPT — buildability half, grade A (house floor B−, cleared)** | NONE ×0 — round 2, review HEAD `64f62bfcd`, re-delivered unprimed over D1–D12 + F1–F4; all six criteria graded A with executed evidence; no blockers. Informational: the foreign gate REGRESSION noted at round 2 has since cleared; scratch-venue cast evidence was done arithmetically. |
| 2026-11-22 | `security` | **ACCEPT — security half, grade A (house floor B−, cleared)** | NONE ×0 — round 2, review HEAD `64f62bfcd`, re-delivered unprimed over D1–D12 + F1–F4; all six criteria graded A with executed evidence; no blockers. Noted the foreign TKT-051k gate finding (now cleared) and that the named enforcement instruments (`fee-ac-minor-literals`, `fee-wire-consumer-inventory`) are owed follow-ups, correct for a draft. |
| 2026-11-22 | `database-lead` | **ACCEPT — schema half, grade A (house floor B−, cleared)** | NONE ×0 — round 2, review HEAD `64f62bfcd`, re-delivered unprimed over D1–D12 + F1–F4; all six criteria graded A with executed evidence; no blockers. Verified `(v*100)::bigint` exact and the down inverse on real PostgreSQL; noted a stale comment in the landed `000062` header, not this ADR's claim. |

Append one row per review round. `Status: reviewed` requires ACCEPT rows here from every summoned half; `accepted` requires the user's alone. The three round-2 ACCEPT rows above discharge the step-4 bar; the ADR now awaits the user's `accepted` decision.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **This ADR is cut as the lettered sibling `ADR-012f` under ADR-012e, amending by addition; it does not edit ADR-012e or any accepted ADR, and does not edit TKT-316f** | `docs/adr/README.md:3` records the convention: "Verdict-level amendments to an accepted ADR take a lettered suffix under the parent number … each with its own lifecycle (the parent stays byte-frozen …)". `ADR-011a:15` states it is "the only correct shape" for an ADR-011-class amendment; `ADR-004b:10` records the sibling-under-parent discipline with "fresh D-numbers, nothing renumbered, parents cited never rewritten". `012f` is unclaimed (`grep -rn 012f docs/` → no matches; the index goes `012e` → `012g`), so taking it disturbs no reservation, including `012g`. An in-file amendment section (the ADR-012e 2026-11-16 form) is not usable here: those were direct user rulings folded into an **already-accepted** file, while this amendment is a **draft** that must carry its own `Status` and be promoted `draft → reviewed` on dual/triple ACCEPT — a section inside a byte-frozen accepted parent has no such lifecycle. | Editing ADR-012e in place (rejected — byte-frozen, accepted); an in-file section on an accepted parent (rejected — no independent lifecycle to promote); taking `012g` (rejected — already claimed by a draft); a rider on TKT-316f (rejected — another lane's open slice; by silence). |
| 2026-11-22 | **`fee_value` is ALWAYS an int64 integer minor-unit value for BOTH modes — fixed (currency minor units) and percent (hundredths of a percent). No string/decimal form for fixed amounts; no "string for fixed, int for percent" split; one field, one wire type, one BIGINT column; `fee_kind` discriminates meaning only.** Verbatim user ruling: "wait the fee_value can be fixed amount though so use the int minor" | The clarification closes the only ambiguity the inherited decimal-string form left open; the house representation is integer minor units (`ADR-012e:78-79`, `:190`, `:225`, `:294`); the pinned fixed max needs int64, not int32 (C4:9); percent has no currency/exponent, so its carve-out is interpretation only (D3). Two encodings would reintroduce the drift and float/parse surface the string form carried. | Decimal string for fixed (rejected — clarification + house rule); a split representation (rejected — clarification); float64 (rejected — precision drift); int32 (rejected — truncates a legal value). |
| 2026-11-22 | **The fee's option sets are CLOSED AND NAMED at every layer — "enums or consts", per-layer choice with reasoning.** Verbatim user rulings: "also use enums to make the value options clear", corrected to "use enums or consts" | Proto keeps `string` + a named closed const set (wire compatibility on an already-landed contract — D4 trade-off); Go uses typed string constants + `Valid()`; TypeScript uses a literal union / `as const`; Ops C# uses a typed enum with string mapping; DB stays TEXT with the service sole validator. The user's requirement is closed, self-documenting, fail-closed options with no bare call-site literals — satisfied by consts where a wire break would be gratuitous and by typed enums where a local type is free. | Proto `enum` on the wire (rejected — breaking wire-shape change on a landed contract for no new guarantee); open `string` types (rejected — options not visible); DB CHECK (rejected — second enforcement authority; `TKT-316f:190`). |
| 2026-11-22 | **TKT-316f R1's `fee_value` decimal-string / `numeric(11,2)` / regex reading is SUPERSEDED BY ADDITION for BOTH modes once this ADR is accepted; the ticket's implementation must be revised (model → int64, proto → int64 wire, migration → BIGINT, stub → integer minor units, closed option sets), by that ticket's lead at the user's dispatch** | The ticket's string form was inherited, never ADR-ruled, and its Bun tooling pain is a symptom of the non-integer form (`TKT-316f:114`, `:124`); the user ruled the int-minor form before the code change proceeds; an accepted ADR naming the follow-up is the honest carrier, leaving the open ticket's bytes untouched. | Editing the ticket now (rejected — another lane's slice, not this ADR's); leaving R1 standing (rejected — contradicts the accepted house representation and the user's ruling); a silent in-place ADR-012e edit (rejected — byte-frozen). |
| 2026-11-22 | **Draft only; no dispatch, no status beyond `draft`, no ticket/source/schema change; acceptance is the user's alone** | The ADR review loop (`docs/adr/README.md:7-13`) runs to dual/triple ACCEPT before promotion to `reviewed`, and only the user may set `accepted`; the amendment's force attaches on acceptance, and the TKT-316f revision needs its own dispatch ruling. | Setting `accepted` on reviewer ACCEPT (rejected — user-only); revising the ticket at cut (rejected — no dispatch); claiming gates green (rejected — owed at their stages). |

## Amendment (2026-11-22) — scope expansion BY ADDITION: one money representation for booking fee, booking deposit, and provider session price

- **Authority and effect.** The user ruled 2026-11-22, verbatim: **"ADR-012f also accounts for deposit and session price"**. This section is appended at EOF under that ruling and **edits no byte above** — the H1, D1–D8, the original Context rows, the original scope fence, the rubric, the Review record and every original decision-log row stand as landed record. Where the expansion changes reach, it binds as an **overlay by addition**, cited through this section; the ADR's title is **not** rewritten, and the umbrella scope it now carries is stated here instead: **booking fee value · booking deposit amount · provider session price**. No ticket, source, proto or schema byte is changed by this section; `Status` stays `draft`; **no review verdict is issued by this author**.

- **The three value classes now under the umbrella (new scope row, by addition).**

  | Value class | Owns representation here | Carrier / owner of the rest | Current representation at HEAD |
  | ----------- | ------------------------ | --------------------------- | ------------------------------ |
  | **Booking fee value** | yes — D1–D7, superseded into integer form by D6 on acceptance | TKT-316f (config), TKT-188f (charge-time application) | TKT-316f R1 decimal string / `numeric(11,2)` (`TKT-316f:24`, `000062:86`) — superseded by addition, not yet revised |
  | **Booking deposit amount** | yes — new D9/D10/D11 below | TKT-316ab R9/AC7 owns the **stub home** (`TKT-316ab:31`, `:82`, `:91`); ADR-007 owns booking deposits (`:126`, `:128`, `:513-520`, `:778`); the real charge rides a future sibling under TKT-188, TKT-188f cut 2026-11-22 (`draft`, `TKT-188f:8`, `:15`) | **no amount column or wire field exists** (`TKT-316ab:59`, `:82`) — representation pinned here before one is minted |
  | **Provider session price** | recognized and conformed, **not re-ruled** — new D10 below | TKT-293k owns the full carrier (`TKT-293k:17`, `:24-25`, `:85`, `:91`, `:105`) | **already integer minor units**: `session_price_minor *int32` / `INTEGER` / `optional int32` / JSON number, NULL = unset, 0 = free (`TKT-293k:24-25`, `:85`, `:89`) |

**D9 — One money representation for all three classes: integer minor units, no float, currency-major display at read time.**

> All three onboarding-bound config values — booking fee `fixed` value, booking deposit amount, and provider session price — are **integer minor units** on every wire and DB leg, with no `float64`, fractional value, or decimal-point string crossing any boundary (D7 applies to all three, not just the fee). For **deposit amount** and **session price**, the integer is **currency minor units** of the tenant's currency, displayed as major units by division by 100 with the two-decimal rule of `ADR-012e:390` and the exponent-2 assumption already disclosed by TKT-293k (`:25`, `:87`) — no exponent beyond two is opened here. The **hundredths-of-a-percent carve-out (D3) applies ONLY to `fee_kind = percent`**; deposits and session prices are currency amounts with **no percent mode** and no hundredths interpretation.

- Reasoning: the house representation is integer minor units (`ADR-012e:78-79`, `:190`, `:225`, `:294`); TKT-293k already independently chose it for session price ("integer minor units + currency exponent assumption", `TKT-293k:40`, `:171`), so this ADR **recognizes that precedent** and conforms the two not-yet-pinned classes to it — it does not invent a fourth encoding.
- Fail direction: a decimal string, `float64`, or percent-style interpretation on any of the three is a defect; a `percent` reading of a deposit or session price is refused, never inferred.

**D10 — Width per value, with the tension ruled explicitly: fee and deposit int64; session price keeps int32 and is NOT superseded.**

> A single **representation** does not imply a single **integer width**; width is a per-value capacity property. The ruling is therefore:
>
> 1. **Booking fee — `int64` / `BIGINT` (D2 stands, unchanged).** The fee's own pinned max `999,999,999.99` is `99,999,999,999` minor units, past int32 (`ADR-012f:76`, D2). No change by this expansion.
> 2. **Booking deposit amount — `int64` / `BIGINT` (new, no prior pin to preserve).** The deposit has no amount column at HEAD (`TKT-316ab:59`, `:82`); there is no migration cost to preserve and no wider prior pin to override. Consistency with the fee config it is "similar shape to" (`TKT-316ab:31`, `:91`) argues for the same carrier width, and int64 leaves headroom for any deposit bound product later rules. **No deposit bound figure is invented here** — TKT-316ab reserves every amount figure to product (`:70`); this rule pins the carrier width only.
> 3. **Provider session price — stays `*int32` / `INTEGER` / proto `optional int32` (TKT-293k is NOT superseded).** This is not an inconsistency but a capacity decision already on the record: TKT-293k R2/R3/P1 pin `*int32` with NULL = unset and 0 = free (`TKT-293k:24-25`, `:85`), its gateway enforces `0 <= v <= 2147483647` before encoding (`:89`, `:105`), and its own decision log **explicitly rejected `bigint`** with the reason "no precedent need — int32 max ≈ 21.47M major units at exponent 2 is beyond any session price" (`:174`), matching the landed minor-unit precedents it cites (`:50`). Widening it now would invalidate a pre-flighted, in-flight ticket's 15 ACs and every generated stub for no correctness gain — the fee needs int64 because of its *explicitly pinned* max, which session price does not carry.

- Reasoning: representation uniformity (integer minor units, no float, exponent 2, tenant currency) holds across all three; the width divergence is justified by capacity and by the recorded migration cost. The rule is fail-closed for the future: **if any class is ever ruled a bound above int32, that class must be widened to int64 by its own by-addition amendment** — no silent widening and no 32-bit truncation of a legal value.
- Fail direction: a 32-bit carrier for fee or deposit, or an unamended 64-bit rewrite of session price by an implementer, is contract drift; a value above a carrier's max is refused, never wrapped (TKT-293k's protobufjs wrap hazard at `:106` is the standing evidence).

**D11 — Closed option sets remain a FEE-ONLY mode concern; deposit and session price have no mode.**

> D4's closed, named option sets govern `fee_application` (`commission`/`surcharge`) and `fee_kind` (`fixed`/`percent`) only. **Booking deposit amount and provider session price are single-mode currency values** — no application axis, no kind axis, no enum or const set is required for them, and inventing one would be an invented mode. The `NULL = not set` vs `0 = free` distinction on session price (`TKT-293k:24`, `:89`, `:116`) is a **carrier state already owned by TKT-293k R9**, not a mode enum; this ADR recognizes it and adds nothing to it.

- Reasoning: "enums or consts" applies where a value has options; a single-mode value has none, so the fail-closed obligation is the integer/no-float/negative-refusal discipline instead (D9, D10).
- Fail direction: introducing a percent or application mode for deposit/session price, or a fabricated default that erases unset from free, is a defect.

**D12 — Scope fence update and supersession precision (by addition).**

> **Scope fence, restated for the expanded umbrella:** this ADR rules **representation only** for all three classes. It does **not** own the deposit **charge** mechanics (ADR-007 booking-deposit ownership; real charge in the future TKT-188 sibling, TKT-188f cut 2026-11-22 — `TKT-316ab:31`, `:59`, `TKT-188f:15`), the deposit **amount stub** (TKT-316ab R9/AC7 — `TKT-316ab:31`, `:82`), the session-price **carrier** (TKT-293k — `TKT-293k:17`, `:64-66`), or the fee's charge-time application (TKT-188f — `ADR-012f:136` D8).
>
> **Supersession precision:** the only supersession this ADR effects remains **TKT-316f R1's decimal-string form for the booking fee, both modes** (D6, `ADR-012f:113`). This expansion **does not newly supersede TKT-293k** (session price stays int32 per D10 — no follow-up is owed to that ticket) **or TKT-316ab** (its deposit stub pins no column or wire form to supersede — `TKT-316ab:59`, `:82`). TKT-188f R1 quotes the fee's pre-supersession decimal string (`TKT-188f:24`); its revision rides the **already-ruled** TKT-316f follow-up (D6) under that ticket's own lead — this expansion creates no new obligation on TKT-188f beyond that inherited one.
>
> **Review coordination:** the three half-reviews (`security`, `backend-lead`, `database-lead`) were dispatched against the pre-expansion HEAD at the user's ruling of 2026-11-22. **Any verdict returned against that HEAD does not cover this amendment**; all three halves must **re-run at the expansion HEAD** (class: `PROPAGATE` — the ADR is right, the in-flight review is bound to an older text). No verdict is folded from the pre-expansion HEAD, and no `draft → reviewed` promotion may happen until the re-run returns all-half ACCEPT on the expanded text.

> **Gate interaction, disclosed by addition (2026-11-22):** citing TKT-293k as the session-price authority makes it a *bound ticket* of this in-loop ADR, so the full-corpus `gate-adr-review-integrity.mjs` now checks its acceptance bars and reports **six pre-existing F3 findings** — AC1, AC4, AC5, AC6, AC7 and AC13 each select a `-run` test with no matching `-list` existence assertion. Those are defects of **that ticket's AC text**, not of this ADR; this ADR is forbidden to edit tickets and does not do so. They are surfaced here rather than hidden: owner **TKT-293k's lane**, trigger **this citation** (the gate was not checking that ticket before it became bound). The pre-commit hook runs the gate with `--staged`, which scopes it to staged ADRs/tickets, so this slice's commit is green; a full-corpus gate run stays red until the owning lane repairs those ACs. The seventh full-corpus finding (TKT-051k AC3) is unrelated and pre-existing.

- Reasoning: the user's scope expansion adds value classes, not charge mechanics; the precise supersession line protects two in-flight tickets from an unrequested rewrite; the re-review note prevents a silent invalidation of an in-flight review lane.
- Fail direction: an implementer treating this ADR as authority to change TKT-293k's width or TKT-316ab's stub, or a reviewer treating a pre-expansion ACCEPT as covering this section, is a defect.

### Decision log addition (for the 2026-11-22 scope expansion, by addition)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **The ADR-012f umbrella now covers THREE value classes — booking fee value, booking deposit amount, provider session price — by addition.** Verbatim user ruling: "ADR-012f also accounts for deposit and session price" | The user expanded the scope after the draft entered review; an appended section with new D9–D12 and a new scope row is the only form that preserves D1–D8 bytes while giving the expansion its own reviewable rules. The H1 is not rewritten; the umbrella scope is stated in the amendment. | Rewriting D1/D2/D8 in place (rejected — existing bytes stand; by addition only); editing the H1 (rejected — by-addition note carries the scope instead); a new top-level ADR (rejected — the user named ADR-012f). |
| 2026-11-22 | **D9 — integer minor units for all three classes; no float; two-decimal currency display; the percent hundredths carve-out applies ONLY to `fee_kind = percent`** | TKT-293k already chose integer minor units for session price (`TKT-293k:40`, `:171`), so the ADR recognizes that precedent and conforms fee and deposit to it; ADR-012e pins the house form and two-decimal display (`:78-79`, `:390`). Deposits and session prices are currency amounts with no mode, so a percent reading is a semantic error. | A fourth encoding per class (rejected — drift); percent-style interpretation for deposit/session price (rejected — no currency/exponent for a hundredths reading); decimal string for the new classes (rejected — same drift the fee form is being superseded for). |
| 2026-11-22 | **D10 — per-value width: fee and deposit int64/BIGINT; session price KEEPS int32 and TKT-293k is NOT superseded** | Fee max `999,999,999.99` = `99,999,999,999` minor units > int32 (D2); deposit has no existing pin or migration cost (`TKT-316ab:59`, `:82`) and matches the fee's config shape (`TKT-316ab:31`, `:91`); session price's int32 is already ruled with an explicit `bigint` rejection and the "≈ 21.47M major units is beyond any session price" reason (`TKT-293k:85`, `:174`), backed by 15 in-flight ACs. Representation uniformity does not require width uniformity; a future over-int32 bound triggers its own by-addition widening amendment. | One global int64 width (rejected — silently supersedes TKT-293k and invalidates its pre-flighted ACs and stubs for no correctness gain); int32 for fee/deposit (rejected — truncates the fee's explicitly legal max); inventing a deposit bound (rejected — product owns every figure, `TKT-316ab:70`). |
| 2026-11-22 | **D11 — closed option sets are fee-only; deposit and session price are single-mode; session price NULL-vs-0 stays TKT-293k R9's carrier state, not a mode enum** | D4's "enums or consts" applies where a value has options; a single-mode currency value has none. TKT-293k R9 already pins unset-vs-free (`TKT-293k:24`, `:116`); inventing a mode would be an invented contract. | Adding a kind/application axis to deposit or session price (rejected — invented mode); erasing unset into a 0 default (rejected — the TKT-208b nullzero lesson cited at `TKT-293k:24`). |
| 2026-11-22 | **D12 — representation-only fence restated; no new supersession of TKT-293k or TKT-316ab; TKT-188f's inherited fee-form revision is the only downstream effect; all three reviews must re-run at the expansion HEAD** | The expansion adds value classes, not charge mechanics; the deposit stub and charge belong to TKT-316ab / the TKT-188 family and the session carrier to TKT-293k. A review bound to the pre-expansion text cannot cover new D9–D12, so treating an earlier ACCEPT as sufficient would be a silent invalidation (`PROPAGATE` class). | Superseding TKT-293k (rejected — D10 rules int32 stands); superseding TKT-316ab (rejected — no column/wire form exists there to supersede); folding a pre-expansion verdict (rejected — does not cover this amendment); promoting `draft → reviewed` before the re-run (rejected — the review loop's step-4 bar is unmet). |

## Fold (2026-11-22) — round-1 review blockers, by addition

> **Authority and form.** Round-1 verdicts were returned against the **pre-expansion HEAD `51918433e`**; the file now at `e767e5ba` carries D9–D12. This section is appended under the review loop's step 3 (`docs/adr/README.md:11`). It rewrites **no byte** of D1–D12, the rubric cells, the Review record's verdict rows, or any earlier decision-log row. Where a rule below refines an earlier rule, it names what it refines and binds **by addition**. **`Status` stays `draft`; no verdict is issued here; no grade is filled; no promotion is performed.** Reviewer line citations below are their pre-expansion anchors; the rules are named, so the fold does not depend on drifted line numbers.

### F1 — Presence carrier for `fee_value` (S-B1, `EXPRESS`, security — blocker)

> **Fix (refines D6.2's bare `int64` reading and carries out D5 for the wire, without editing either):**
>
> 1. `PatchTenantRequest` pins **`optional int64 fee_value = 11;`** — generated Go **`*int64`** with oneof presence, exactly the presence shape the landed `optional string fee_value = 11` has today (`apps/core/internal/grpc/pb/csprng/tenant/v1/tenant.pb.go:857`, source `proto/csprng/tenant/v1/tenant.proto:297`). The service carrier is likewise **`*int64`**. `TenantDetail.fee_value = 17` stays a **non-optional `int64`** (the response always carries the value); D6.2's field numbers 11/17 are unchanged, only the optionality and type are pinned here.
> 2. Reason: proto3 scalar `int64` has **no presence** — an omitted field decodes to `0`, so a partial PATCH would silently overwrite a persisted money value with zero. `optional` makes "absent ⇒ unchanged" (D5) representable; "present `0` ⇒ set to zero" remains distinct.
> 3. Ops C# DTO pins a nullable integral (`long?`) with the **landed presence check preserved** (`apps/ops/TenantJourney/TenantJourneyGrpcBackend.cs:279` already gates on `body.FeeValue is not null`); the admin `patchTenant` body omits the key when absent (`api.ts:103`, `:116` are the current string-typed hits). The gateway imports `TenantDetail` (`apps/gateway/src/tenant-journey/backends.ts:32`) but exposes no fee fields in its REST DTO — **unaffected**.
> 4. **Reserve-and-add overlap branch** (the D6.2 fallback, folding backend-lead note 2): fresh int64 fields MUST also be `optional int64` on the request. During overlap the **new int64 field is the sole authoritative carrier**; old string fields 11/17 are **frozen — no writer may set them**, and a PATCH carrying an old string fee field is a validation refusal (`validation_failed` → 400). "Absent ⇒ unchanged" applies to the authoritative int64 field only; an absent authoritative field never copies from the frozen string field. Old numbers are reserved in the `.proto` only after the shipped-consumer check clears.

- Fail direction: a non-optional `int64` wire field, a service carrier without presence, or an overlap merge that reads the frozen string field is a defect; the negative test is named in the Enforcement addition below.

### F2 — Bound enforcement and AC propagation (S-B2, `PROPAGATE`, security — blocker)

> **Fix (new D6 step, by addition):**
>
> 1. The **service validator** enforces the integer bounds at the core, in minor units: `0 ≤ v ≤ 99999999999` when `fee_kind = fixed`; `0 ≤ v ≤ 10000` when `fee_kind = percent`. Negative values refuse at every write seam (D7/no-float discipline and the TKT-293k wrap hazard are the standing evidence). Max values (`99999999999`, `10000`) and `0` are **accepted**; `10001` with percent ⇒ 400; `100000000000` with fixed ⇒ 400.
> 2. The old literal `101` **is not a refusal under this ADR** — in hundredths it is `1.01%`, a legal percent value. This is why the bound ticket's AC text goes stale on supersession.
> 3. **Propagation follow-up (named, not performed here):** the TKT-316f lead must revise AC4's `101 → 10001` and AC7's `999999999.99 → 99999999999`, and convert every other decimal-string literal in those ACs by the same rule (e.g. fixed `2.50 → 250`, percent `25 → 2500`), plus the R1/regex prose that still says decimal string. **This ADR does not edit that ticket.**
> 4. **Mechanical check required** (`PROPAGATE` class — fix the propagation, then check mechanically): the revision must add and run a scoped bar over TKT-316f's acceptance-criteria section asserting the new integer literals are present and the superseded decimal-string forms are absent in the fee AC lines — a named `fee-ac-minor-literals` check (scoped grep or gate, built by that lane), with verbatim output filed in that ticket's `## Verification`. An eyeball AC read is not sufficient.

- Fail direction: an out-of-bound integer accepted, or a bound ticket closing green with a stale decimal-string literal, is contract drift; the check blocks rather than warns.

### F3 — Encoding conversion of the landed `numeric(11,2)` column (DB-B1, `DESIGN`, database-lead — blocker)

> **Fix (refines D6.3's BIGINT pin by addition):**
>
> 1. The follow-up migration MUST convert with **`USING (fee_value * 100)::bigint`**. The reviewer's executed evidence is recorded here: a bare `ALTER COLUMN … TYPE bigint` **rounds** — `2.50 → 3`, `12.50 → 13`, `999999999.99 → 1000000000` (a 100× corruption); `v*100` is exact — `250`, `1250`, `99999999999`. `99999999999 < 9223372036854775807`, so BIGINT holds the result.
> 2. **Pre-migration guard, fail-closed:** the migration MUST exit non-zero and stop the deploy if any existing row is NULL, negative, above `999999999.99`, or above `100.00` where `fee_kind = 'percent'`. No silent coercion, no clamp, no warn-and-continue — the no-DB-CHECK posture (D4) and the recorded second-writer risk (`TKT-316f:190`) make malformed rows possible, so the guard is where they are refused.
> 3. **Down migration, explicit:** restore with `USING (fee_value::numeric / 100)`, re-apply `numeric(11,2)`, and `SET DEFAULT '0.00'` — the inverse of the integer-literal `0` default pinned in D6.3.
> 4. **C4:10 qualified, by addition:** the "never divide by 100 at storage/wire" rule governs **steady state** (D7); this **one-time encoding change** is the named exception — `*100` on migration up and `/100` on migration down are conversion, not the value of record's representation.
> 5. **Post-migration read rule:** any row outside the bound for its kind (a second writer, no DB CHECK) is refused at the service read/next validation — owned by the TKT-316f revision, escalation per `TKT-316f:190`.

- Fail direction: a bare type change, a guard that coerces, or a down migration that leaves integer values in a `numeric(11,2)` column is a defect.

### F4 — Non-blocking quality notes folded (by addition)

- **backend-lead note 1 — shipped-consumer inventory and instrument.** The D6.2 shipped-consumer check is named: a **`fee-wire-consumer-inventory`** scoped grep over the landed generated and edge types, executed at the TKT-316f revision's design pass with verbatim output filed in that ticket's `## Verification`. Inventory measured at `e767e5ba`: core `tenant.pb.go:138-140` (`TenantDetail`, non-optional strings) and `:855-857` (`PatchTenantRequest`, oneof `*string`); ops `TenantJourneyDtos.cs:121-123`, `:161-163`, `:440-442` and `TenantJourneyGrpcBackend.cs:277-279`, `:553-555`; admin `api.ts:103`, `:116`; gateway `backends.ts:32` imports `TenantDetail` but exposes no fee fields in its REST DTO — **unaffected**. This inventory is evidence, not an authorization to edit any of those files here.
- **backend-lead note 2 — overlap authority.** Folded in **F1.4** above: new int64 fields authoritative, old string fields frozen and refused, absent-unchanged applies to the authoritative field only.
- **security N1 — JS-number input exactness.** The admin stub's JS number is an **input/render-edge value only**, never the value of record (D7 stands): convert major units with `Math.round(major * 100)`, require `Number.isSafeInteger(minor)` and `0 ≤ minor ≤ bound`, and put the resulting **integer** on the wire (proto `int64` or the D7 integer-string fallback). No `'0.00'`-style string and no fractional value may cross the wire boundary; a naive `String(n)` float artifact is a defect caught by the fee spec.
- **security N2 — percent-never-`$` is a named, non-vacuous bar.** The render seams are the admin fee value formatter (TKT-316f revision) and TKT-188f's charge composition. A spec must render an actual `fee_kind = percent` value and assert output is `X%` with **no `$` / `USD`** and **no currency-division call**; the current page displaying no `$` does not satisfy the bar — the percent value must be present in the assertion.
- **security N3 — scope wording (by addition).** D5's "no off-enum value at any seam" is refined to: **no off-set value is accepted to persist or be acted on**. The proto wire remains a `string` with a named const set (D4); the guarantee is enforced by the Go service validator and the typed client/DTO layers, **not** by the protobuf encoder. Nothing in this refinement reopens D4's wire-compatibility choice.

### Alternatives rejected (addition to §Alternatives rejected)

| Rejected option | Why rejected |
| --- | --- |
| **Bare `ALTER COLUMN fee_value TYPE bigint` (no `USING` conversion)** | Rejected by the database-lead's executed evidence: implicit numeric→bigint **rounds** (`2.50 → 3`, `12.50 → 13`, `999999999.99 → 1000000000`) — a 100× corruption of every fee row. `USING (fee_value * 100)::bigint` is exact. |
| **proto3 scalar `int64 fee_value = 11` (no `optional`)** | Rejected: no presence; an omitted field decodes to `0`, silently overwriting a persisted money value on a partial PATCH. Violates D5. |
| **Reading the frozen old string field during an int64 overlap** | Rejected: two authoritative sources for one money value; the new int64 field is sole authority and old-field writes are refused (F1.4). |
| **Warn-and-continue / clamp on malformed pre-migration rows** | Rejected: fail-closed guard required (F3.2) — no DB CHECK exists to catch a second writer's bad row. |

### Enforcement surfaces (addition)

| Surface | Check / bar | Failure direction | Owner / trigger |
| --- | --- | --- | --- |
| Presence: `optional int64 fee_value = 11` | negative test — omit `fee_value` on a partial PATCH ⇒ persisted value **unchanged**; present `0` ⇒ set to zero; generated Go carrier is `*int64` | refuse/defect on a non-optional carrier or a zeroed omission | TKT-316f revision, backend-dev + security |
| Bounds | `10001` percent ⇒ 400; `100000000000` fixed ⇒ 400; `10000` and `99999999999` accepted; `101` percent accepted | refuse out-of-bound | TKT-316f revision, backend-dev |
| AC propagation | `fee-ac-minor-literals` check — new literals present, decimal-string forms absent in fee AC lines | block | TKT-316f revision, backend-lead + security |
| Migration encoding | `USING (fee_value * 100)::bigint`; guard exits non-zero on NULL/negative/out-of-bound; down `USING (fee_value::numeric / 100)` + `SET DEFAULT '0.00'` | deploy stops | TKT-316f revision, database-lead |
| Percent render | percent spec renders a real value as `X%`, no `$`/`USD`, no money division | defect | TKT-316f revision (frontend-dev) + TKT-188f (backend-dev) |
| Wire consumer inventory | `fee-wire-consumer-inventory` output filed with the six named sites above | refuse if a shipped consumer is unaccounted | TKT-316f revision, backend-lead |

### Review coordination and gate dependency (by addition)

- **Re-review scope:** round 1 (`backend-lead` ACCEPT B+, `security` REQUEST-CHANGES B, `database-lead` REQUEST-CHANGES B) was measured at the **pre-expansion HEAD `51918433e`** and **does not cover D9–D12**. All three halves must re-run **unprimed at the post-fold HEAD** over **D1–D12 plus F1–F4 and this fold**; no pre-expansion verdict is folded into the rubric or Review record. TheSupervisor re-dispatches; this author issues no verdict.
- **Gate dependency:** full-corpus `node scripts/gate-adr-review-integrity.mjs` currently reports `REGRESSION=7` — six pre-existing F3 AC-assertion gaps in TKT-293k (AC1/4/5/6/7/13) plus the unrelated pre-existing TKT-051k AC3. A **parallel PM lane is repairing TKT-293k's AC bars and stale line pins**; this ADR does not edit tickets. The **promotion gate must be re-run after that lane lands**, and promotion stays blocked while any REGRESSION names a bound ticket. Recorded as a dependency, not as a defect of this fold.

### Decision log addition (fold, by addition)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **Round-1 fold: all three blockers accepted and fixed by addition — S-B1 (`EXPRESS`, security): `optional int64 fee_value = 11` / `*int64` carrier / non-optional `TenantDetail = 17` + presence negative tests (F1); S-B2 (`PROPAGATE`, security): service bounds fixed `0..99999999999`, percent `0..10000`, negative tests `10001→400` / `100000000000→400`, max accepted, plus the named TKT-316f AC4/AC7 literal revision under a mechanical `fee-ac-minor-literals` check (F2); DB-B1 (`DESIGN`, database-lead): `USING (fee_value * 100)::bigint`, fail-closed pre-migration guard, explicit down migration `USING (fee_value::numeric / 100)` + `SET DEFAULT '0.00'`, C4:10 steady-state qualification, bare-ALTER rejection with executed evidence (F3). Non-blocking notes folded at F4: shipped-consumer inventory + overlap authority (backend-lead), JS-number exactness, non-vacuous percent render bar, D5 wording refinement (security).** | Each fix closes the named blocker without rewriting a single existing byte; the `optional` pin is the only way D5's absent-unchanged survives a proto3 int64 wire; the bounds pin both enforces the ruled maxima and prevents the stale AC literals from closing green; the `USING` conversion is the only one of the measured options that does not corrupt 100×. All propagation stays as a named follow-up — the ticket is not edited by this lane. | Leaving D6.2 as a bare `int64` (rejected — silent zero-overwrite); relying on AC prose alone (rejected — stale literals close green, `PROPAGATE`); bare `ALTER … TYPE bigint` (rejected — executed 100× corruption); warning on malformed rows (rejected — no DB CHECK, fail-closed required); folding the ACCEPT before D9–D12 were in scope (rejected — re-review required). |
| 2026-11-22 | **Re-review coordination: round 1 was measured pre-expansion; all three halves re-run unprimed at the post-fold HEAD over D1–D12 + F1–F4; no verdict issued and `Status` stays `draft`** | `docs/adr/README.md:11-12` requires every requested change be addressed and resubmitted until ACCEPT; a verdict against `51918433e` cannot measure D9–D12. The author may not be the sole reviewer (`README:9`), so the Supervisor re-dispatches. | Folding a pre-expansion ACCEPT (rejected — does not cover the amendment); promoting on this fold (rejected — step-4 bar unmet); setting `accepted` (rejected — user-only). |
| 2026-11-22 | **Gate dependency recorded: promotion gate re-run after the parallel PM lane repairs TKT-293k's AC bars and stale line pins; no ticket edited by this lane** | Citing TKT-293k binds it to this in-loop ADR and surfaces six pre-existing F3 gaps plus the unrelated TKT-051k finding (`REGRESSION=7` full-corpus). Those belong to the owning lanes; an ADR fold that silently repaired ticket text would be another lane's scope. The staged hook is green, but the promotion gate is the bar that must be re-run. | Editing TKT-293k/TKT-051k here (rejected — other lanes' tickets); promoting with a red bound-ticket gate (rejected — mechanical half fails); hiding the finding (rejected — honest record required). |

### Decision log addition (acceptance, 2026-11-22 — by addition)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **ACCEPTANCE — the user, verbatim "accept ADR-012f", flips ADR-012f `reviewed → accepted`.** Bases: round-2 all-half ACCEPT at grade A (backend-lead/buildability A, security A, database-lead/schema A) at review HEAD `64f62bfcd`; promoted `reviewed` at `77636ae3`; full-corpus `gate-adr-review-integrity.mjs` `REGRESSION=0` at acceptance. Consequences: TKT-316f R1's `fee_value` decimal-string form is **now SUPERSEDED for both fixed and percent modes**; the implementation revision is **unlocked** — model int64/BIGINT, proto `optional int64 fee_value = 11` / `int64 fee_value = 17`, migration `USING (fee_value * 100)::bigint` + fail-closed guard, closed const sets, bounds `0..99999999999` fixed and `0..10000` percent, `fee-ac-minor-literals` mechanical check, TKT-316f AC literal revisions `101 → 10001` and `999999999.99 → 99999999999`; deposit int64/BIGINT; session price keeps int32 (TKT-293k NOT superseded). Charge-time application stays TKT-188f, deposit stub TKT-316ab, session carrier TKT-293k. **Acceptance unlocks implementation but does NOT itself dispatch it — dispatch remains the user's separate word.** | The user is the sole authority for `accepted` (`docs/adr/README.md:13`); this line records the user's word, it does not decide it. The step-4 bar was discharged by three dated ACCEPT rows at grade A (overall A, floor `B−` cleared), and the mechanical half is green at acceptance. The ruled contract now binds the named follow-ups, but acceptance alone opens no lane. | Setting `accepted` on reviewer ACCEPT (rejected — user-only); editing TKT-316f, TKT-293k or TKT-316ab here (rejected — another lane's slice; the revision is a named follow-up); dispatching implementation on this flip (rejected — dispatch is the user's separate word); widening session price to int64 (rejected — D10 keeps TKT-293k int32). |

## Amendment (2026-11-22) — by addition: Go-first data transform + generated DDL supersedes F3's raw-SQL carrier

- **Status and form.** This ADR remains **`accepted`** — this is a **by-addition amendment to an accepted ADR**, not a lifecycle change and not a new verdict. `docs/adr/README.md:3` routes *verdict-level* amendments to lettered siblings with their own lifecycle; this amendment changes no verdict, no bound and no status — it only moves the **carrier** of an already-accepted ruling under a later user ruling — so it is recorded in-file by addition, following the accepted-ADR precedent at `ADR-012e:375` (`## Amendment (2026-11-16) — … by addition`) and its addendum at `ADR-012e:414`. **No byte of F1–F4, D1–D12, the rubric, the Review record, or any earlier decision-log row is rewritten.** If a future reader finds this amendment to be verdict-level rather than carrier-level, the lettered-sibling convention governs that future act — this one does not pre-empt it.

- **Authority (verbatim user rulings).** **"Go-first data transform, generated DDL"** and the earlier standing ruling **"DO NOT HANDWRITE RAW SQL MIGRATIONS"**. Both are user words; this section records them, it does not decide them.

> **Clarification by addition (2026-11-22) — framing corrected.** The two phrases above are **restatements of the standing migration policy**, not novel user decisions. `docs/architecture/migration-policy.md:7` puts "seed/backfill writes that change stored shape" inside the policy's scope; `:11` rules "All schema changes start as Go Bun model structs, never as raw SQL" (the in-session `:9` pointer lands on the §1 heading; the rule itself is at `:11`); and `:24` rules "SQL migrations are autogenerated, never handwritten. Use `migrate diff` so the generated SQL reflects the model." The Authority line above stands as written and is **superseded at its line** by this clarification and by the framing-correction row in this amendment's decision log. The genuine defect corrected by this amendment was **F3's own raw-SQL pin**, which was in tension with standing policy from the moment it was authored; nothing technical changes here.

- **The conflict being resolved.** Accepted F3 (`:344`) pins the numeric→bigint re-encoding as migration SQL text: `USING (fee_value * 100)::bigint` plus an SQL-side fail-closed guard, with a down migration using `USING (fee_value::numeric / 100)`. The no-hand-written-SQL ruling forbids typing that text into a migration file; the Bun generator cannot emit it. Both rulings stand; only the carrier moves.

- **Verified generator limitation (measured in the local module cache, not re-derived):** `github.com/uptrace/bun@v1.2.18/migrate/operations.go:255-260` defines `ChangeColumnTypeOp` with **only** `TableName`, `Column`, `From`, `To` — no `USING` expression and no raw-SQL field. `github.com/uptrace/bun/dialect/pgdialect@v1.2.18/alter_table.go:229-280` (`changeColumnType`) emits only `SET DATA TYPE`, `SET NOT NULL` / `DROP NOT NULL`, identity clauses and `SET DEFAULT` / `DROP DEFAULT`. The registered operation set (`operations.go:33-312`) contains no raw-SQL operation. **Therefore `CreateSQLMigrations` cannot emit F3's `USING` clause or its SQL guard by construction** — a hand-written SQL file was the only way to satisfy F3 literally, and that path is forbidden.

### A1 — Supersession of F3's carrier (by addition)

**F3's "migration MUST use `USING (fee_value * 100)::bigint` / guard in SQL" reading is SUPERSEDED BY ADDITION.** The **tool is unchanged** — exact ×100 conversion, fail-closed refusal of bad rows, and reversibility all remain binding exactly as F3 ruled — only its **carrier moves** from hand-typed SQL text to a **Go-first data transform plus generated DDL**. F3's executed evidence (bare `ALTER … TYPE bigint` rounds `2.50 → 3`, `12.50 → 13`, `999999999.99 → 1000000000`; `v*100` is exact `250`, `1250`, `99999999999`) remains the reason the conversion must exist; nothing in that evidence is withdrawn. The alternatives row at `:364` and the enforcement row at `:376` stand as record, read through this amendment's carrier.

### A2 — The new carrier: Go-first transform, generated DDL

> The `numeric(11,2)` → `BIGINT` re-encoding is performed by a **Go-first data transform** in the Go-first chain — a Bun-ORM port/seam step that, for each existing `fee_value` row:
> 1. reads the stored `numeric(11,2)` value;
> 2. verifies it is **non-NULL, non-negative**, within **`0..999999999.99`**, and within **`0..100.00`** where `fee_kind = 'percent'`;
> 3. multiplies by 100 using **exact integer/decimal arithmetic — never `float64`** (parse the two-decimal representation into integer minor units) to produce the int64 value of record;
> 4. writes the integer minor value back.
>
> **Fail-closed:** any bad row (NULL, negative, out-of-bound, percent above 100, or unparseable) aborts the transform with a **non-zero exit; the deploy stops**. No clamp, no warn-and-continue, no silent coercion.
>
> The `.up.sql` / `.down.sql` pair is produced **ONLY** by `migrate.NewAutoMigrator(...).CreateSQLMigrations(ctx)`. Its emitted `SET DATA TYPE bigint, SET DEFAULT 0` is accepted as the **schema step**; the down emission `SET DATA TYPE numeric, SET DEFAULT 0.00` is accepted likewise. **No human types SQL into the migration files.** The transform is code; the DDL is generated.

### A3 — Ordering and atomicity (pinned)

1. **(a)** The Go-first data transform runs and verifies **on the scratch venue (port 15432)** — the values are checked and converted there before any schema change is applied.
2. **(b)** The generated schema migration applies (BIGINT / default `0`).
3. **(c)** **Model + generated `.up.sql` / `.down.sql` + `docs/architecture/schema-erd.md` refresh land in one commit**, per the migration policy and D6.3/D10.
4. **(d)** **Down path = generated DDL + Go-first inverse transform**: the generated `SET DATA TYPE numeric` returns the column to the numeric shape, and the Go-first inverse divides by 100 (exact integer → two-decimal representation) — with `'0.00'` default semantics restored through the model's numeric tag, not by hand-editing SQL.

### A4 — Why this satisfies the F3 floor

- **Exactness:** `v * 100` runs in Go integer/decimal arithmetic on the two-decimal source; no float ever participates, so the database-lead's rounding corruption cannot occur.
- **Fail-closed:** the transform refuses every bad row with a non-zero exit and stops the deploy; no DB CHECK exists to hedge this, so the transform is the authority (F3.2's intent preserved).
- **Reversibility:** the generated down DDL plus the Go-first ÷100 inverse restores the landed `numeric(11,2)` shape and `'0.00'` default semantics.
- **No hand-written SQL:** every DDL byte comes from `CreateSQLMigrations`; the only authored artifact is Go code.
- **Value of record:** int64 integer minor units, unchanged (D1/D2/D7). Nothing here reopens the wire, bound, percent carve-out, or the three-class scope.

### Venue reconciliation note (recorded, not performed)

The scratch-venue `15432` migration ledger currently carries a **`000063`** row left by the **withdrawn hand-written migration's verification run**. That row must be **reconciled — venue reset or ledger cleanup — before the regenerated migration is applied**; otherwise the ledger will claim the slot is consumed and the generated pair cannot be verified cleanly. **No code lane should touch that row blindly.** This is an environment/ledger task for the venue owner, not a source, ticket or schema edit authorized by this amendment; it is recorded here so the implementation lane does not mistake the stale row for a landed migration.

### Decision log addition (amendment, by addition)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **F3's SQL-text carrier is superseded by addition: the numeric→bigint re-encoding moves to a Go-first data transform (verify → ×100 exact → write back, fail-closed on any bad row) plus a `.up`/`.down` pair generated ONLY by `migrate.NewAutoMigrator(...).CreateSQLMigrations(ctx)`.** Verbatim user rulings: "Go-first data transform, generated DDL" and "DO NOT HANDWRITE RAW SQL MIGRATIONS" | `ChangeColumnTypeOp` (`bun@v1.2.18/migrate/operations.go:255-260`) has only TableName/Column/From/To and the pgdialect emitter (`pgdialect@v1.2.18/alter_table.go:229-280`) emits only SET DATA TYPE / nullability / identity / DEFAULT — neither can express `USING` or a guard, and the op set has no raw-SQL operation. F3's tool requirements (exact ×100, fail-closed, reversible) are preserved; only the carrier moves from forbidden hand-typed SQL to code + generated DDL. | Hand-writing the `USING` migration (rejected — user ruling forbids raw SQL); dropping the conversion and letting bare `ALTER` round (rejected — F3's executed 100× corruption evidence); putting the guard only in a SQL comment (rejected — not fail-closed); generating the transform as DDL (rejected — generator provably cannot express it). |
| 2026-11-22 | **Ordering pinned: transform+verify on scratch 15432 → generated schema migration → model+generated pair+ERD in one commit → down = generated DDL + Go-first ÷100 inverse; no human types SQL** | Keeps the Go-first chain authoritative (model → generated SQL), makes the data change verifiable before the type change, and keeps the down path reversible without hand-edited DDL. | Reversing the order (rejected — type change before data conversion reintroduces rounding); a hand-edited down file (rejected — no hand-written SQL); omitting the ERD refresh (rejected — same-commit model≡SQL discipline). |
| 2026-11-22 | **The stale `000063` ledger row on venue 15432 is recorded as needing reconciliation (venue reset or ledger cleanup) before the regenerated migration is applied; no code lane touches it blindly** | The row came from the verification run of the now-withdrawn hand-written migration; leaving it would make the generated pair unverifiable or mislead a lane into thinking the slot landed. It is an environment task, not a source change. | Deleting the row inline from an implementation lane (rejected — venue state may be owned by another lane); ignoring it (rejected — silent ledger drift on the money path). |

### Framing correction (2026-11-22, by addition)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **Framing correction — the in-session phrases "Go-first data transform, generated DDL" and "DO NOT HANDWRITE RAW SQL MIGRATIONS" are RESTATEMENTS of the standing `docs/architecture/migration-policy.md` (`:7` scope includes "seed/backfill writes that change stored shape"; `:11` "All schema changes start as Go Bun model structs, never as raw SQL"; `:24` "SQL migrations are autogenerated, never handwritten. Use `migrate diff` so the generated SQL reflects the model"), NOT novel user rulings. This amendment's authority is that standing policy plus the user's in-session confirmation, not a new decision.** The genuine defect corrected was **F3's own raw-SQL pin** (`USING (fee_value * 100)::bigint` plus an SQL guard typed into the migration), which was in tension with policy **from authoring**, not a later policy change. **This row supersedes the amendment's earlier "Authority (verbatim user rulings)" framing**, which stands as record and is read through this row and the clarifying note appended at that line. No technical ruling, bound, scope, status or lifecycle changes: A1–A4 and the three amendment decision rows remain operative exactly as written; status stays `accepted`. | The user corrected the framing: the policy predates this ADR and already governs the chain; treating its restatement as a new ruling misattributes authority and misdates the defect. F3 was authored against a policy that already forbade hand-written SQL, so the correction is a record-accuracy fix, not a change of engineering decision. The in-session words matter only as confirmation that the standing policy applies to this money-path re-encoding. | Treating the phrases as new rulings (rejected — the policy predates them); rewriting the Authority line or F3 bytes (rejected — by addition only); reopening A1–A4 (rejected — no technical ruling changes); changing status (rejected — accepted ADR amended by addition, no lifecycle step). |

## Amendment (2026-11-22) — by addition: `FeeValue` nullable `nullzero` shape supersedes the integer-literal default

- **Status and form.** The ADR remains **`accepted`**; this is a by-addition amendment to an accepted ADR, not a lifecycle step and not a new verdict. No byte of D1–D12, F1–F4, the rubric, the Review record, or any earlier decision-log row is rewritten. The user's ruling is recorded as governing; the author does not decide it.

- **User ruling (verbatim):** **"replace notnull,default:0 with just nullzero"**. **Reasoning is the user's**: the user ruled **without stated rationale; this is recorded as the governing choice**. The author invents no rationale and gives none on the user's behalf.

### N1 — Supersession of the default/NOT NULL reading (by addition)

**The persisted shape of `fee_value` is now a nullable `BIGINT` with no DB default.** The Bun model tag is **`bun:"fee_value,nullzero,type:bigint"`**: the column is nullable, carries **no default**, and Bun's `nullzero` writes a zero Go `int64` as SQL `NULL` on INSERT. This **supersedes, by addition**, the "integer-literal `0` default / NOT NULL" reading at D6.3 (`:119`) and at A2 (`:425`), and the generated `000063` up DDL's `SET DEFAULT 0`. D2's **width** ruling (`int64` / `BIGINT`, never int32) is **unchanged**; only nullability and default move. Every earlier row that spells a `0` default stands as record and is read through this amendment.

### N2 — Value of record and the NULL semantics (by addition)

> The value of record is **still int64 integer minor units** (D1 unchanged) for both `fixed` and `percent`, with the fee-only hundredths carve-out of D3 unchanged. **SQL `NULL` denotes an unset / zero fee** under this ruling — the `nullzero` tag is the INSERT-side carrier of that meaning.

- **Verification obligation (named, not resolved here):** confirm with the implementer that scanning a SQL `NULL` back into the Go `int64` yields the zero value, **or** that the service handles it fail-closed — whichever the implementation proves. This ADR does **not** resolve the scan behavior by invention; the implementer must record the measured outcome and the chosen handling in the ticket's evidence.

### N3 — Downstream consequences (named, not fixed)

1. **Migration regeneration:** the generated `000063` `.up.sql` / `.down.sql` must be regenerated to reflect a **nullable BIGINT with no default**, produced **only** by `migrate.NewAutoMigrator(...).CreateSQLMigrations(ctx)` under the standing policy — **no hand-written SQL**. A2's ordering (Go-first transform + verify → generated schema migration → model + generated pair + ERD in one commit) is unchanged.
2. **Go-first transform guard:** the guard must account for **NULL rows**. A pre-existing NULL means *unset*, **not a bad row** — this is a semantic ambiguity against F3's "NULL ⇒ abort" guard. The deterministic rule for distinguishing an unset NULL from a malformed value is **required at implementation** and is **not invented by this amendment**; the implementer must name it and record it with the ticket.
3. **Unchanged by this ruling:** proto `optional int64 fee_value = 11` presence (F1) and the ops `long?` presence gate remain exactly as pinned; `TenantDetail = 17` stays non-optional int64.
4. **Venue ledger:** the earlier `000063` reconciliation note stands — the stale ledger row from the withdrawn hand-written migration's verification run still needs venue-owner reconciliation before the regenerated pair is applied.

### Decision log addition (nullable shape, by addition)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **`fee_value` persisted shape becomes nullable `BIGINT` with no DB default; model tag `bun:"fee_value,nullzero,type:bigint"`; Bun `nullzero` writes a zero Go `int64` as SQL NULL on INSERT.** Verbatim user ruling: **"replace notnull,default:0 with just nullzero"**. Supersedes the integer-literal `0` default / NOT NULL reading at D6.3 (`:119`) and A2 (`:425`) and the generated `000063` `SET DEFAULT 0`, by addition. D2's int64/BIGINT width and D1's integer-minor value of record are unchanged; SQL NULL denotes an unset / zero fee. | The user is the decision owner for this shape and ruled **without stated rationale; recorded as the governing choice** — no rationale is attributed or invented. The `nullzero` tag is the named mechanism that carries the user's choice into Bun's INSERT behavior. Downstream consequences are named, not fixed: regenerate `000063` via `CreateSQLMigrations` (no hand-written SQL), resolve the pre-existing-NULL guard ambiguity at implementation with a deterministic rule, verify the NULL→int64 scan behavior or fail closed, and leave F1 / ops presence and the venue reconciliation note untouched. | Keeping `NOT NULL DEFAULT 0` (rejected — superseded by the user's explicit ruling); hand-editing the generated DDL (rejected — standing policy forbids it); treating a pre-existing NULL as a bad row without a deterministic rule (rejected — the user's NULL-as-unset meaning makes that ambiguous; resolution belongs to implementation); silently resolving the NULL scan behavior here (rejected — it is an implementation measurement, not an ADR invention). |

### Zero-equivalent semantics clarification (2026-11-22, by addition)

- **Further user ruling (verbatim): "nullzero defaults to zero".** This corrects the framing in the rows above; it does not change the persisted shape or the generated-DDL ruling.

- **What is superseded, by name and line (all stand as record, read through this clarification):** **N2** at `:470-474` — its "SQL NULL denotes an unset / zero fee" wording and its "Verification obligation" bullet asking the implementer to resolve NULL→int64 scan behavior or fail closed; **N3 item 2** at `:479` — its "pre-existing NULL means unset, not a bad row" and "semantic ambiguity / deterministic rule required at implementation" wording; and the corresponding clauses of the decision-log row at `:487` ("SQL NULL denotes an unset / zero fee", the NULL-guard ambiguity, and the NULL-scan verification obligation). Those rows are **not rewritten**; their default/NOT-NULL supersession and their non-NULL downstream items remain operative.

- **The corrected semantics (governing):** `fee_value,nullzero,type:bigint` writes a zero Go `int64` as SQL `NULL` on INSERT and scans that `NULL` back into `int64` as the **zero value**. **NULL ≡ 0 on read; there is no distinct "unset" state to rule on.** The field **still behaves as if it defaults to zero** — `nullzero` is simply the mechanism that makes zero the effective default **without a DB-level `DEFAULT 0` clause**. D2's supersession therefore removes the **clause** and the NOT NULL pin, **not the behavioral default**: zero remains the default value exactly as before. The Go-first transform and service validation continue to treat zero as zero; **no new null-state semantics are introduced**. The implementer owes no ambiguity resolution on this point — the user has ruled the equivalence.

- **Unchanged:** verbatim ruling "replace notnull,default:0 with just nullzero"; generated DDL only via `migrate.NewAutoMigrator(...).CreateSQLMigrations(ctx)` (no hand-written SQL); the `000063` regeneration to a nullable BIGINT with no DB default; proto `optional int64 fee_value = 11` (F1) presence and ops `long?` presence; D1's int64 minor-unit value of record; and the venue-ledger reconciliation note. Status stays `accepted`; no lifecycle change.

## Cross-reference (by addition, 2026-11-23) — TKT-188f D-F1

Product ruling **D-F1** in `docs/tickets/TKT-188f-booking-fee-charge.md` (draft; a recommendation to the user) consumes this ADR's representation pins unchanged — D1/D2 (one int64 integer-minor-unit `fee_value`, BIGINT width), D3/F2 (percent = hundredths of a percent, `0..10000`), D7 (no float), and D9/D10 (the booking deposit base is integer minor units). Charge-time fee is `V` for `fixed`, or `(B×V + 5000)/10000` (integer round-half-up, overflow-safe, refuse on overflow) for `percent`, with `B` the booking deposit base per TKT-316e:19; surcharge charges `B + fee`, commission charges `B`. No representation, width, bound, scope or status is changed by that ruling. This is a cross-reference only — no byte of this ADR's decisions, amendments, status, or lifecycle is amended; `Status` stays `accepted`.
