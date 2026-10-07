# Ticket: Recording appeal process — break-glass tradeoff ruling

- **Type:** research
- **Priority:** P3
- **Tags:** security, architecture, crypto
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`

## Goal

Security team ruling on whether the recording appeal process constitutes acceptable break-glass, and under what conditions.

## Background / context

The recording feature (`docs/architecture/session-recording.md`) uses a two-tier model:

- **Non-premium (Option A):** Host records, host controls distribution. Consumer must request a copy. Host can deny.
- **Premium (Option B):** Each participant records their own POV. No host veto.

The host veto is a real gap for non-premium users: the consumer paid for the session, the host recorded it, and the consumer has no path to access if the host denies sharing.

An appeal process was discussed in conversation (not yet documented). The design:

1. Consumer appeals to tenant admin
2. Consumer performs step-up auth
3. Consumer derives `recDEK` via DHKE (they have `eph_priv` + `host_pub`)
4. Consumer derives `admin_secret` via DHKE with admin's public key
5. Consumer wraps `recDEK` under `admin_secret`
6. Admin can derive the same `admin_secret` via their `dh_priv` + `consumer_pub`
7. Admin unwraps `recDEK` and decrypts the recording

The appeal is queued until a B2 (tenant) admin takes it. If no B2 admin accepts within a set time, the appeal escalates to the platform (B1). In worst cases, a B1 (platform) admin does the final call. The consumer is notified and performs the re-wrap.

**The security question:** Is this break-glass? And if so, is it acceptable?

**The tradeoff:**

- **Without appeal:** Host's denial is final. Consumer is stuck. No break-glass.
- **With appeal:** Admin gets a time-limited decryption capability. This is break-glass.

**The framing:** "No standing decryption right" applies to normal operations. Break-glass is the explicit, audited, time-limited exception for escalated situations. An appeal is an escalated situation.

**What the security team needs to rule on:**

1. Is the appeal process break-glass? (We believe yes.)
2. Is break-glass consistent with "no standing decryption right"? (We believe yes, if framed as emergency/escalated exception.)
3. Is time-limited break-glass acceptable? (We believe yes, if the time bound is enforced.)
4. What are the minimum requirements for acceptable break-glass? (Audit trail, time bound, rate limiting, notification.)

## Scope

- In scope:
  - Security ruling on the appeal process design
  - Whether break-glass is acceptable for recording appeals
  - Minimum requirements for acceptable break-glass
- Out of scope:
  - Implementation of the appeal process
  - Changes to the key hierarchy
  - Changes to the recording feature itself

## Plan

1. Security team reviews the appeal process design and break-glass tradeoff
2. Security team rules on whether the appeal process is acceptable break-glass
3. If accepted, record the ruling and minimum requirements in an ADR or this ticket
4. If rejected, record the rejection and alternative approaches

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-07 | Appeal process design proposed | Host veto is a real gap for non-premium users; appeal gives consumers a path to their recording | No appeal (rejected: consumer is stuck, no recourse); independent recDEK (rejected: consumer can't decrypt, appeal impossible) |
| 2026-10-07 | Escalation: B2 admin → B1 admin on timeout | If no B2 (tenant) admin accepts within a set time, the appeal escalates to B1 (platform) admin for final call | Admin-only selection (rejected: appeal stalls if no B2 admin is available); consumer choice (rejected: consumer could select a colluding admin) |

## Acceptance criteria

- [ ] AC1: Security team rules on whether the appeal process is break-glass
- [ ] AC2: Security team rules on whether break-glass is consistent with "no standing decryption right"
- [ ] AC3: Security team rules on whether time-limited break-glass is acceptable
- [ ] AC4: If accepted, minimum requirements for acceptable break-glass are recorded
- [ ] AC5: If rejected, alternative approaches are recorded

## AC waivers

| AC | Reason | Approver | Date |
| --- | --- | --- | --- |

## Verification

<Commands run and their evidence, e.g. `npx nx run @csprng/web:test` — output summary.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | --- |

## Risks / open questions

- The admin gets a persistent decryption capability during the appeal window. The consumer cannot revoke.
- The admin cannot verify the consumer's intent or the authenticity of the recording.
- The wrapped `recDEK` persists on the server. The admin can decrypt after the appeal window if they kept the plaintext.
- The appeal process assumes the admin is a neutral adjudicator, but they are a party with their own interests.
