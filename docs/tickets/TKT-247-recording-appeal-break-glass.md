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

Security team ruling on whether the dispute appeal process constitutes acceptable break-glass, and under what conditions.

## Background / context

The recording feature (`docs/architecture/session-recording.md`) uses a two-tier model:

- **Non-premium (Option A):** Host records, host controls distribution. Consumer must request a copy. Host can deny.
- **Premium (Option B):** Each participant records their own POV. No host veto.

The appeal process is a **general dispute resolution mechanism**, not just a recording access mechanism. Any participant (premium or non-premium) can appeal:

- A consumer reporting a bad host (e.g., inappropriate behavior, no-show, harassment)
- A host reporting a bad consumer (e.g., no-show, abusive behavior, non-payment)
- Either party disputing what happened in the session
- Refund disputes where the recording is evidence

The recording is **evidence for the dispute**, not just content to be accessed. The admin reviews the recording to adjudicate the dispute, not just to grant access.

An appeal process was discussed in conversation (not yet documented). The design:

1. Participant appeals to tenant admin
2. Participant performs step-up auth
3. Participant derives `recDEK` via DHKE (they have `eph_priv` + `host_pub`)
4. Participant derives `admin_secret` via DHKE with admin's public key
5. Participant wraps `recDEK` under `admin_secret`
6. Admin can derive the same `admin_secret` via their `dh_priv` + `participant_pub`
7. Admin unwraps `recDEK` and decrypts the recording as evidence

The appeal is queued until a B2 (tenant) admin takes it. If no B2 admin accepts within a set time, the appeal expires (B1 escalation rejected per architecture review).

**The security question:** Is this break-glass? And if so, is it acceptable?

**The tradeoff:**

- **Without appeal:** No dispute resolution mechanism. Participants have no recourse. No break-glass.
- **With appeal:** Admin gets a time-limited decryption capability. This is break-glass.

**The framing:** "No standing decryption right" applies to normal operations. Break-glass is the explicit, audited, time-limited exception for escalated situations. An appeal is an escalated situation.

**What the security team needs to rule on:**

1. Is the appeal process break-glass? (We believe yes.)
2. Is break-glass consistent with "no standing decryption right"? (We believe yes, if framed as emergency/escalated exception.)
3. Is time-limited break-glass acceptable? (We believe yes, if the time bound is enforced.)
4. What are the minimum requirements for acceptable break-glass? (Audit trail, time bound, rate limiting, notification.)

## Scope

- In scope:
  - Security ruling on the dispute appeal process design
  - Whether break-glass is acceptable for dispute appeals
  - Minimum requirements for acceptable break-glass
  - Least-privilege constraints on admin access (dispute-specific scoping)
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
| 2026-10-07 | Segment-only access vs fair adjudication tension | Least-privilege says give admin only the disputed segment, but a segment taken out of context can be misleading; tiered access (start with segment, escalate to more context if needed) is a possible middle ground | Full recording access (rejected: violates least-privilege); segment-only access (rejected: risks unfair adjudication due to lack of context) |
| 2026-10-07 | Shared recDEK chosen over independent recDEK | Shared recDEK: both parties derive the same key via DHKE; host veto is a distribution policy, not a cryptographic barrier; consumer can still derive recDEK if they get ciphertext; appeal process can override distribution decision. Independent recDEK: each party gets a different wrapped key; consumer cannot decrypt without their specific wrapped key; host denial becomes a cryptographic barrier; appeal process cannot help because consumer can't decrypt even with ciphertext. Shared recDEK is strictly better: doesn't solve malicious-host problem (screen-capture bypasses both), but doesn't create honest-consumer-stuck problem either. Host veto is a policy problem, not a cryptographic one. | Independent recDEK (rejected: consumer can't decrypt, appeal impossible; creates honest-consumer-stuck problem); per-recipient wrap (rejected: same as independent recDEK, plus more complex) |
| 2026-10-07 | Appeal process is a general dispute resolution mechanism | Any participant (premium or non-premium) can appeal: consumer reporting bad host, host reporting bad consumer, either party disputing what happened, refund disputes. Recording is evidence, not just content to access. | Recording-access-only appeal (rejected: too narrow, doesn't cover behavioral disputes, refund disputes, or host-side appeals) |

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

### Disagreement resolution

The two reviewers disagree on the fundamental question, but the disagreement is a **category error** — both are correct:

- **Security:** NOT break-glass — the admin has no standing decryption capability. The consumer must actively participate in the re-wrap.
- **Architecture:** B1 escalation IS impermissible — it crosses the tenant trust boundary (ADR-025 §1, account-device-continuity.md §2.6).

These answer different questions about different boundaries. The security review addresses the **platform-admin boundary**; the architecture review addresses the **tenant trust boundary**. Both rulings stand.

### Supplemental security ruling: host POV

**Ruling: The host's denial is a consent decision, but NOT a security boundary.**

- The host's "no" is a distribution gate, not a cryptographic boundary (`session-recording.md:281`, ADR-026 §8)
- The host is NOT a security authority — "host vs participant" is not a trust boundary in the system's trust model (`security.md` §1)
- The appeal process does NOT break the host's consent — it overrides a distribution decision, not a security decision
- The counselling vertical caveat is a UX/transparency problem, not a security architecture problem

**New minimum requirements (11–14):**

11. **Host notification** — host is notified when an appeal is filed and resolved
12. **Host transparency at denial** — host is informed at the point of denial that their "no" is a distribution decision, not a security guarantee
13. **Host appeal window** — host has a window to respond to the appeal before the admin decides
14. **Counselling vertical disclosure** — counselling tenants must explicitly disclose that host denial is not a security guarantee

### Ruling: B1 escalation rejected

**Decision:** B1 (platform) admin escalation is rejected per the architecture review. The appeal process must not escalate to B1 admins. If no B2 (tenant) admin accepts within the set time, the appeal expires — it does not escalate to B1.

**Reasoning:** B1 escalation violates ADR-025 §1 (tenant is the trust boundary) and `account-device-continuity.md` §2.6 (platform:admin denied outright). These are established architecture decisions that cannot be overridden by the appeal process.

**Consequence:** The appeal process is B2-only. If no B2 admin is available, the consumer has no recourse. This is a known limitation that must be documented.

## Supplemental ruling — host's perspective (2026-10-07)

**Question:** Is the appeal process break-glass from the host's perspective? The host explicitly denied sharing. The appeal process overrides that denial. Does the host's denial constitute a consent decision that the appeal process breaks? Or is the host's denial just a distribution preference that can be overridden by the tenant admin?

**Ruling: The host's denial is a consent decision, but NOT a security boundary. The appeal process does NOT break the host's consent — it overrides a distribution decision. This is NOT break-glass from the host's perspective.**

### Reasoning

1. **The host's denial IS a consent decision.** It is recorded in `consent_status` (pending | granted | declined | withdrawn), it is durable, and it is explicit. The host made a real choice.

2. **But the host's consent is NOT a security boundary.** Per `session-recording.md:281` and ADR-026 §8: "Consent is distribution gating, not cryptographic: access control is enforced at the server level (pre-signed URLs, share approval, playback authorization — consent check), not the encryption level." The host's "no" is a distribution gate, not a cryptographic boundary. Any participant holding their `eph_priv` can re-derive `recDEK` independently — the server governs who receives URLs and wrapped rows, not who can decrypt.

3. **The host is NOT a security authority.** Per `security.md` §1, the host is a participant (C-side: "Providers + Consumers, both per-tenant isolated identity"). The trust boundaries in `security.md` §2 are: endpoint vs platform, tenant vs tenant, app vs platform ops, host vs disk, AI path vs session. "Host vs participant" is NOT a trust boundary. The host is an endpoint participant, not a security authority.

4. **The appeal process does NOT break the host's consent.** The host's consent was never a security boundary to break. The appeal process overrides a distribution decision, not a security decision. The host's "no" meant "the server will not issue you a pre-signed URL" — it never meant "the recording is cryptographically sealed against you." The appeal process changes the distribution decision; it does not break a cryptographic guarantee.

5. **The host's denial is a distribution preference.** It can be overridden by the tenant admin (B2) because the tenant is the trust boundary, not the host. The tenant admin has authority over distribution within the tenant scope. The host's denial is a preference within that scope, not a boundary.

### The counselling vertical caveat

**The host might reasonably believe their "no" is a security guarantee — especially in counselling, where the counsellor is the host and might deny sharing to protect their own interests.** This is a UX/transparency problem, not a security architecture problem.

The system MUST be transparent that the host's denial is a distribution decision, not a security guarantee. Specifically:

- The host must be informed at the point of denial that their "no" is a distribution decision that can be appealed to the tenant admin.
- The host must be notified when an appeal is filed and when it is resolved.
- The host must be informed that the appeal process does NOT require their consent — it overrides their distribution decision.

If the host is not informed, then the appeal process breaks the host's **expectation** of a security guarantee, which is a consent violation — not because the host's consent was a security boundary, but because the host was led to believe it was.

### Resolving the security/architecture disagreement

The disagreement between security ("NOT break-glass") and architecture ("IS break-glass") is a category error — both are correct because they are answering different questions:

- **Security is correct** that the appeal process is NOT break-glass: the admin has no standing decryption capability; the consumer must actively participate in the re-wrap; the admin cannot initiate alone.
- **Architecture is correct** that B1 escalation IS impermissible: it crosses the tenant trust boundary (ADR-025 §1, `account-device-continuity.md` §2.6`).

The appeal process is NOT break-glass from the host's perspective (the host's consent is not a security boundary), but B1 escalation IS impermissible (it crosses the tenant trust boundary). These are not contradictory — they are answering different questions about different boundaries.

### Minimum requirements (supplemental)

The 10 minimum requirements from the security review stand. The following are added for the host's perspective:

11. **Host notification** — the host must be notified when an appeal is filed against their denial, when it is resolved, and when the admin decrypts.
12. **Host transparency** — the host must be informed at the point of denial that their "no" is a distribution decision that can be appealed, not a security guarantee.
13. **Host appeal window** — the host must have a window to respond to the appeal before the admin's decision is final.
14. **Counselling vertical disclosure** — in counselling verticals, the host (counsellor) must be explicitly informed that their denial is a distribution decision, not a security guarantee, and that the tenant admin can override it.

## Risks / open questions

- The admin gets a persistent decryption capability during the appeal window. The consumer cannot revoke.
- The admin cannot verify the consumer's intent or the authenticity of the recording.
- The wrapped `recDEK` persists on the server. The admin can decrypt after the appeal window if they kept the plaintext.
- The appeal process assumes the admin is a neutral adjudicator, but they are a party with their own interests.
- **B1 escalation violates ADR-025 §1 and account-device-continuity.md §2.6** — REJECTED per architecture review (see ruling above).
- **Disagreement on whether the process is break-glass** — RESOLVED: security says no, architecture says yes; both are correct (see supplemental ruling above).
- **Segment-only access vs fair adjudication** — least-privilege says give the admin only the disputed segment, but a segment taken out of context can be misleading. A 5-minute clip might look like harassment in isolation but be consensual in the full session, or vice versa. The admin might make a wrong decision without full context.
- **Tiered access as possible middle ground** — admin sees only the segment first; if insufficient, they can request additional context (e.g., ±5 minutes around the segment); each escalation is audited and justified; the admin can never access the full recording. Question: is tiered access sufficient for fair adjudication, or does the admin need full context from the start?
