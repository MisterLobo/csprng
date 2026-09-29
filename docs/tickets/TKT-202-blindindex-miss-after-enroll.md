# Ticket: Blind-index GetRecord misses just-enrolled c.consumer (S3b scope split)

- **Type:** bugfix
- **Tags:** backend, security, auth
- **Status:** open
- **Responsible agent:** backend-lead (S3b read lane; coordinate with TKT-192 DRI — absorb-or-keep-separate is their call, see below)
- **Created:** 2026-09-30
- **Linked sessions:** `docs/sessions/2026-09-30.md`
- **Refs:** TKT-192 (S3b read + demotion — seam owner), TKT-193-p2 (switch-ON negatives), TKT-141 (parent map), TKT-191 (channel transport + follow-ups 1/2), TKT-129 (gateway tenantId lane), ADR-025:111 (dual-authority ban)

## Goal

A consumer enrolled via `putrecord` (tenant `bd2e8624`, role `c.consumer`) is
findable by the blind-index `getrecord` for the same sub fingerprint — today
it dummy-misses (`not-found`, `tenant unknown`), so OPAQUE login cannot
continue and login fails generically. Fix the read/write scope split without
reintroducing a shared write.

## Background / context

Live symptom (dev venue, tenant `ggez`, three server log lines, sub
fingerprint `6735f25d…`):

1. `enrollment getrecord (blind index)` → `not-found`, tenant unknown (59ms)
2. `enrollment putrecord` → `enrolled`, tenant `bd2e8624-…`, role `c.consumer`
3. `enrollment getrecord (blind index)` → `not-found`, tenant unknown (13ms)

Live symptom (the shape to kill), in live order:

1. `enrollment putrecord` → `enrolled`, tenant `bd2e8624-…`, role `c.consumer`
2. `enrollment getrecord (blind index)` → `not-found`, tenant unknown
3. `enrollment getrecord (blind index)` → `not-found`, tenant unknown
   (same fingerprint `6735f25d…` throughout; observed latencies 59ms, 13ms
   across the two misses — per-miss attribution by timestamp, not assumed)

ASSUMPTION (discharge before close): both misses postdate the enrolled
line — needs the three log timestamps + request IDs. If either miss
predates it, the symptom shape changes and this ticket re-states it
rather than fixing on assumption.

Expected sequence (the bar the fix must meet): `putrecord enrolled` THEN
TWO succeeding channel-scoped `getrecord found` for the same fingerprint
with byte-identical verifier bytes. One hit is insufficient — repeat reads
prove the write is durable (committed and visible to the read path), not
first-read luck (uncommitted-read-your-writes, cache warmth, same-tx
visibility). The channel-less blind-index read for the same non-B1 sub
must stay `found=false`/dummy throughout (demotion holds).

Tenant `ggez` is real; identity rows exist in tenant-scoped users + public
anchor. Enrollment resolution (`AppSlug ggez` → tenant UUID) works. The
`"tenant": "unknown"` label on a miss is the empty-tenant rendering
(`enrollment_wiring.go:451-457`), NOT channel evidence — do not read it as
a channel diagnosis.

## Root cause (traced read-only 2026-09-30, no code touched)

WRITE (`authz.Enroll`, `enrollment.go:1051`): email-sub, `c.consumer` persists
the verifier TENANT-SIDE ONLY — `tenant.users` / `tenant.ident` /
`tenant.memberships` in one tx (`tenant_identity_bun.go:676-684`) — with an
explicit no-shared-write design comment (`enrollment.go:43-50`: C-side path
no longer writes `public.opaque_records`; `deps.Records`/`deps.Members` NOT
consulted). Anchor gets the blind-index tag only (`:1203-1211`).

READ (`authz.ResolveRecordBlindIndex`, `pii.go:159`): resolves the tag
against the anchor (`bun_repo.go:504-537`), then reads
`public.opaque_records` by `user_id` (`pii.go:200`) — and the S3b-demoted
serve gate (`pii.go:218-247`) serves B1/operator rows ONLY. A non-B1
subject with a tenant-scoped verifier necessarily dummy-misses
(`found=false`, `Tenant=""` → `unknown`).

DIVERGENCE: write moved tenant-side in S2; read was demoted in S3b; the
channel-scoped C-side verifier read that replaces the retired arm has not
landed. Sub-form/pepper mismatch REJECTED as primary (both sides pin
`NormalizeEmail`; anchor exists — a pepper miss would predict anchor-miss).
INTERIM-vs-Transit confusion REJECTED (INTERIM at `wiring.go:423` is the
mTLS peer rule, orthogonal to the PII switch).

## Scope

- In scope:
  - Channel-scoped C-side verifier read in authz core (`records.go` +
    Bun `TenantVerifierReader`; tenancy via the channel path, never the
    shared store on this branch).
  - Retire-or-gate the shared blind-index arm for non-B1
    (`pii.go:218-251`); B1/operator arm (`:227-237`) intact.
  - Hermetic regression test: enroll → `putrecord enrolled` AND
    channel-scoped `getrecord found` with identical bytes; channel-less
    blind-index stays dummy (demotion pin).
  - Mutation guards per ACs below.
- Out of scope / non-goals (handoffs with owners, never ACs):
  - Gateway `tenantId`/metadata threading → gateway lane (TKT-129 lane).
  - Signal `records.rs` channel seam → Signal lane (TKT-191:317).
  - RLS policies → TKT-129 (untouched). Migrations/models → none.
  - Shared-write reintroduction → FORBIDDEN (dual-authority ADR-025:111).

## Plan

1. (Authz core) Land the channel-scoped C-side verifier read per the
   `records.go:471-489` design; never touch the shared store on this branch.
2. (Authz core) Retire or fail-closed-gate the shared blind-index arm for
   non-B1; keep the B1 arm byte-identical in behavior.
3. (Handoff) Gateway + Signal thread the channel login needs (their lanes,
   their commits; core change is step 1 only).
4. (Prove) Hermetic regression + mutation guards per ACs (stub
   `BlindIndexer`, `CSPRNG_PII_READ_SWITCH=1`; model on
   `enrollment_pii_test.go` + `regime_negative_pin_test.go:797/799`).
5. Discharge the order assumption (log timestamps) before checking any box;
   absorb-or-keep-separate ruling by TKT-192 DRI recorded here.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-30 | Blind-index getrecord miss after c.consumer enroll is the S3b scope split, not a tag/sub-form bug: Enroll writes the verifier tenant-side only (tenant.ident, no public.opaque_records — enrollment.go:43-50 + tenant_identity_bun.go:676-684) while ResolveRecordBlindIndex reads the shared table and its demoted gate serves B1 only (pii.go:200/218-247), so a bd2e8624 c.consumer necessarily dummy-misses; sub-form/pepper mismatch rejected as primary because both sides pin NormalizeEmail (enrollment.go:1057/1087-1089, pii.go:174) and the anchor exists — owner TKT-192 (S3b read+demotion) with TKT-193-p2 negatives, TKT-141 parent. | Demotion-by-design (write moved in S2, read demoted in S3b, channel read not yet landed) over tag-mismatch (would predict anchor-miss, contradicted) or INTERIM/Transit confusion (INTERIM is the peer rule wiring.go:423, orthogonal to the PII switch). | Reintroducing a shared write or a shared fallback (rejected: dual-authority ADR-025:111; re-blinds the demotion). |

## Acceptance criteria

- [ ] **Channel-scoped getrecord finds what putrecord enrolled — TWICE.** Hermetic test: enroll one email-sub consumer → `putrecord enrolled` AND channel-scoped `getrecord found` with byte-identical verifier for that fingerprint, then a SECOND identical `getrecord found` (repeat reads prove durability, not first-read luck — e.g. uncommitted-read-your-writes vs committed); channel-less blind-index `getrecord` for the same non-B1 sub stays `found=false`/dummy. Pass bar: `go test ./internal/authz/ -run 'TestEnrolledConsumerChannelScopedGetRecordFinds' -count=1` → PASS (test name illustrative — actual ID recorded in Verification).
- [ ] **No shared write reintroduced.** Pass bar: `rg 'deps\.Records|deps\.Members|OpaqueRecordStore\.PutRecord' apps/core/internal/authz/enrollment.go` → zero hits (exit 1), pasted.
- [ ] **B1 arm intact + demotion pins green.** Pass bar: existing `regime_negative_pin_test.go` suite + B1 getrecord pins → all PASS, pasted; pre-demotion-restore mutation → FAIL (proves the gate, not the test).
- [ ] **Order assumption discharged.** Pass bar: the three log timestamps + request IDs pasted in Verification showing miss AFTER enrolled (or this ticket closed as unproven).
- [ ] **DRI routing recorded.** Pass bar: TKT-192 DRI's absorb-or-keep-separate ruling dated in this log; gateway/Signal handoffs acknowledged by those lanes (pointer rows, not this ticket's gates).

## Verification

<Not started — this ticket is `open`. No code touched by the trace that filed it.>

## Risks / open questions

- Order assumption (see above) — the whole ticket stands on line 3 postdating line 2.
- Pepper/key mismatch is log-indistinguishable from scope miss; guarded by the anchor-exists fact, dischargeable by direct `LookupUserIDByBlindIndex(tag)` SELECT (read-only) if doubt returns.
- TKT-192 DRI may rule "absorb into S3b" — then THIS ticket closes as duplicate-by-absorption with the SHA pointer, not as fixed here. That is a legitimate close path, recorded not assumed.
- Live-venue login proof needs a provisioned tenant + network path (prereq, undeclared until a lane schedules it); hermetic proof gates the code, venue proof gates the symptom.
