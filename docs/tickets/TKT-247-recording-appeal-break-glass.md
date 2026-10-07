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
| 2026-10-07 | Security review: NOT break-glass, consent-gated re-wrap | Admin has no standing decryption capability; consumer must actively participate in re-wrap | Break-glass (rejected: admin cannot initiate alone; consumer is key holder choosing to share access) |
| 2026-10-07 | Architecture review: B1 escalation impermissible | B1 escalation violates ADR-025 §1 (tenant is trust boundary) and account-device-continuity.md §2.6 (platform:admin denied outright) | B1 escalation (rejected: crosses tenant trust boundary); no appeal (rejected: consumer stuck with no recourse) |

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

## Review rulings

### Security review (sa-0-2b882095)

**Ruling: NOT break-glass. Consent-gated re-wrap. ACCEPT with conditions.**

The appeal process is NOT break-glass because:
- The admin has no standing decryption capability
- The consumer must actively participate in the re-wrap (derive `recDEK`, derive `admin_secret`, wrap, transmit)
- The admin cannot initiate the re-wrap alone

The process is consistent with "no standing decryption right" and "no break-glass" because:
- The admin's capability is contingent on consumer action
- The consumer is the key holder choosing to share access
- The admin's capability is time-limited and audited

**10 minimum requirements for acceptable consent-gated re-wrap:**

1. Audit trail — every appeal, re-wrap, and decryption logged
2. Time bound — wrapped `recDEK` has TTL (24-72h)
3. Rate limiting — limit appeals per consumer per time period
4. Notification — consumer notified when admin decrypts
5. Step-up auth — consumer must re-authenticate before re-wrap
6. Purpose recording — admin must state reason for decryption
7. Dual control for B1 escalation — two distinct admins co-authorize
8. Consumer explicit consent — re-wrap requires explicit consumer action
9. Wrapped blob deletion — deleted after appeal window expires
10. Admin cannot extend — cannot extend window or re-wrap to another party

### Architecture review (sa-1-f180d69d)

**Ruling: NOT SOUND as proposed. B1 escalation impermissible.**

- B2 admin appeal is **permissible** with strict conditions (new ADR, audit, time bound)
- B1 escalation is **impermissible** — violates ADR-025 §1 (tenant is trust boundary) and `account-device-continuity.md` §2.6 (platform:admin denied outright)
- The DHKE re-wrap mechanism creates a standing decryption right
- The appeal process IS break-glass and was explicitly rejected in ADR-026 §9
- Recommends: drop B1 escalation entirely, redesign crypto, cut new ADR

### Disagreement

The two reviewers disagree on the fundamental question:
- **Security:** NOT break-glass, consent-gated re-wrap
- **Architecture:** IS break-glass, B1 escalation impermissible

The architecture review's point about B1 escalation is particularly important — it's a direct violation of established architecture decisions (ADR-025 §1, account-device-continuity.md §2.6). This needs to be resolved before the appeal process can proceed.

### Ruling: B1 escalation rejected

**Decision:** B1 (platform) admin escalation is rejected per the architecture review. The appeal process must not escalate to B1 admins. If no B2 (tenant) admin accepts within the set time, the appeal expires — it does not escalate to B1.

**Reasoning:** B1 escalation violates ADR-025 §1 (tenant is the trust boundary) and `account-device-continuity.md` §2.6 (platform:admin denied outright). These are established architecture decisions that cannot be overridden by the appeal process.

**Consequence:** The appeal process is B2-only. If no B2 admin is available, the consumer has no recourse. This is a known limitation that must be documented.

## Risks / open questions

- The admin gets a persistent decryption capability during the appeal window. The consumer cannot revoke.
- The admin cannot verify the consumer's intent or the authenticity of the recording.
- The wrapped `recDEK` persists on the server. The admin can decrypt after the appeal window if they kept the plaintext.
- The appeal process assumes the admin is a neutral adjudicator, but they are a party with their own interests.
- **B1 escalation violates ADR-025 §1 and account-device-continuity.md §2.6** — must be dropped or redesigned.
- **Disagreement on whether the process is break-glass** — security says no, architecture says yes. Needs resolution.
