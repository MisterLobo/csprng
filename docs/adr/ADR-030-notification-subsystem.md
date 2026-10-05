# ADR-030: Notification subsystem — domain model, channel set, recipient resolution, and the timer home

- **Status:** draft
- **Tags:** architecture, security, backend
- **Date:** 2026-10-05
- **Author:** architect
- **Linked tickets:** `docs/tickets/TKT-229-notification-subsystem-adr.md` (this ADR's ticket, design-only)
- **Depends on (accepted, unmodified by this ADR):** ADR-002 (Temporal, history privacy), ADR-004 (RBAC/RLS), ADR-007 (booking + scheduling), ADR-009 (transactional outbox), ADR-017 (`sub` lifecycle, email-link reset refusal), ADR-024 (audit storage + JetStream mirroring), ADR-025 (tenant-isolated identity)
- **Supersedes / amends:** see [Supersedes and Amends](#supersedes-and-amends) — `ADR-007:405-407` and `ADR-007:412-435` are superseded **by reference**; `ADR-002:22` is upheld for reminders and annotated as stale for slot-hold expiry. Neither file's body is edited.
- **License posture:** **no new dependency, tool, infra, or runtime.** No vendor, SMTP provider, queue product, or client library is named. Nothing here requires a row in `docs/architecture/license-policy.md`.
- **Naming collision, defused up front:** this ADR's "notification" is a **notice about a booking lifecycle event**. It is not `TKT-103b`'s tenant-admin **verification inbox** (`docs/tickets/TKT-103b-console-inbox.md:1`), which is a queue of pending policy approvals with no user-facing notice surface; and it is not `TKT-155d`'s **display**, which is the client half of the contract this ADR defines. Three artifacts, three names — a notice row, a verification inbox row, and a rendered notification — and they are never interchangeable.

## Purpose

Give the repository its **first** notification architecture. Today no notification design exists at any lifecycle state: ADR-007 §3.5 is a code sketch, not a design, and two `accepted` ADRs contradict each other on where a reminder is scheduled. This ADR decides what a notification **is**, which channels exist, how a recipient is resolved without quietly widening the single PII decrypt site, where a reminder timer lives, and how delivery fails — and it does so additively against its accepted predecessors.

**Audience** (`docs/adr/README.md:3` — the Audience is what review routing resolves against):

| Agent | Acts on what here |
| --- | --- |
| `security` | D3 (the PII decrypt boundary ruling), D8 (tenant isolation), D10 (consent/basis), D6 (rendering and log/trace hygiene) |
| `backend-lead` | D1 (domain model and port shape), D2 (channel mechanism), D4 (timer home), D5 (failure semantics), D7 (transport), D9 (observability) |
| `backend-dev` / the build lanes | every D-ruling, as the normative contract for the build ticket cut after acceptance |
| `database-lead` | D8 (the isolation rule for any notice state) and the two-invitation-table disagreement recorded there |
| `frontend-dev` | D2 (channel set), D11/R1 (arrival is polled, not pushed — and the live-region point) |
| `devops-lead` | D9 (alerts, counters), D3 (the kill switch), D11 (what must be running before any of it is observable) |
| `product` | D2's OPEN item — which channels are in the MVP set |
| `PM` | the handoffs in D11 and the tracking debt recorded in D10 |

## Context

### Four load-bearing problems

**P1 — two `accepted` ADRs contradict on where a reminder is scheduled, and both name reminders.**

`docs/adr/ADR-002-temporal-workflows.md:22` (accepted): "Lightweight delayed actions (reminder pings, slot-hold expiry, retry backoff) use **NATS JetStream** — Temporal is not used for these." `docs/adr/ADR-007-booking-scheduling-engine.md:405` (accepted): "Reminders are scheduled as separate workflow runs triggered by **Temporal timers**," with `ADR-007:407` fixing a workflow ID of `{tenant_id}:booking:remind:{booking_id}:{reminder_type}`. ADR-007 itself records the conflict as unruled — "Temporal-vs-NATS timer home — needs architect ruling" (`ADR-007:825`) — and two build tickets are blocked on it (`docs/tickets/TKT-188-booking-crud-saga.md:40`, `docs/tickets/TKT-155d-notifications-e2e.md:74`). A third problem sits inside it: `ADR-007:407` keys on `{tenant_id}`, while ADR-007's own A6 rule says "Workflow IDs use the opaque `tid`, never the tenant slug" (`ADR-007:812`) and rejects "human-readable keys embedding emails/user-ids" (`ADR-007:813`). **The line that must be superseded is internally inconsistent with its own appendix**, independently of which timer home wins.

**P2 — the only existing notification "design" is fail-open.** ADR-007 §3.5 (`ADR-007:412-435`) builds the body as an inline Go ternary (`ADR-007:428`) and, on send error, logs and returns nil (`ADR-007:431`) — a dropped notice with a zero exit code. `docs/tickets/TKT-144-booking-notification-channel.md:48` already ruled the opposite and gave the reason: "A dropped reminder is recoverable and visible; a wrongly-sent cross-tenant notice is a disclosure incident", rejecting "Fail-open with best-effort logging".

**P3 — two `draft` tickets named "notification" specify two different subsystems, and the server half of one is unowned.** `TKT-144-booking-notification-channel.md:28-31` and `TKT-151-notification-transport-build.md:21-25` specify a single pinned **email sender**. `TKT-155d-notifications-e2e.md:26` specifies a **notification display UI** with channel-bound rendering, "read/unread + empty states", and `:61` a "live-region for new arrivals" — while `:33` disclaims the server entirely ("No backend scope: contracts consumed, not built"). The `channel` attribute, the read state, and the live-arrival surface are owned by nobody, and no existing ticket's notion of "notification" contains them.

**P4 — recipient resolution collides with the repo's single documented PII decrypt boundary.** `BookingEvent` carries "deliberately no PII field" by design (`apps/core/internal/booking/saga.go:524-529`) and its `TenantScope` is an opaque kid whose "consumers must not read the event without applying it" (`apps/core/internal/booking/saga.go:537-539`). A notification consumer must therefore resolve an address **downstream of the bus**, from `encrypted_email`. But the standing invariant is decrypt-at-the-SMTP-boundary-only: "decrypt only at the SMTP boundary, never cache or log" (`apps/core/internal/journey/service.go:129-130`), restated at `docs/architecture/signup-fields.md:147` and `docs/architecture/prod-hardening-full-stack.md:271-273`. **Is a notification worker a permitted second boundary?** That is [Q1](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1), and it is the hardest ruling in this document.

### What exists to build on (re-verified in code, not quoted from ticket prose)

| Thing | State, as verified 2026-10-05 | Evidence |
| --- | --- | --- |
| `EmailSender` | exists, **too narrow**: `Send(ctx, to, subject, body string) error` — four positional strings, no channel, no template id, no dedup key, no priority, no recipient object | `apps/core/internal/journey/email.go:53-54` |
| Its implementations | exactly two — `NoopEmailSender` (`:71-76`), `SilentEmailSender` (`:83`). **Under the prod profile the resolver returns the silent one** unless `CSPRNG_EMAIL_NOOP_FORCE=1`, and `SilentEmailSender.Send` returns `nil` unconditionally | `apps/core/internal/journey/email.go:83,92` |
| `EmailSender` call sites | **exactly one** — post-insert in `CreateInvitation`; body assembled inline at `:746-750`, recipient from a three-branch fail-closed decrypt dance, `Send` at `:767` | `apps/core/internal/journey/service.go:767` |
| Delivery semantics there | **best-effort**: send failure writes stderr and the 201 is still returned | `apps/core/internal/journey/service.go:768-770` |
| Second SMTP site | **none** — no `net/smtp`, no mail client, no mail library in any `go.mod` | probed repo-wide |
| `BookingEventSink` | a **port**, not an implementation: "notification fan-out is TKT-144/TKT-151 and the audit sink mechanism is TKT-150, and this slice owns neither" | `apps/core/internal/booking/saga.go:553-563` |
| Its six emission sites | `saga.go:488-501` (Timer-B `HELD → EXPIRED`), `saga.go:1130-1142` (Timer-A `PENDING → EXPIRED`), `saga.go:1301-1312` (system `PENDING → CANCELLED` compensation), `cancel.go:203-217` (`cancelFromPending`), `cancel.go:285-298` (`cancelFromHeld`), `service.go:848-861` (provider confirm/reject) | as cited |
| Its failure posture | at-least-once with `EventID` dedup; **errors alerted and swallowed** (`event-sink-failed` at `saga.go:1195`, `event-sink-unavailable` at `:1191`), nil sink survivable, both reported as `EventPending` | `apps/core/internal/booking/saga.go:1189-1199` |
| Notice table | **none exists** — no `notifications`/`inbox`/`messages` table in any migration | probed all `apps/core/migrations/*.up.sql` |
| Reminder emitter | **does not exist**. `service.go:643-646` defers it to TKT-144/TKT-151 by name | `apps/core/internal/booking/service.go:643-646` |
| `AUDIT` stream | configured **for audit retention**: `MaxAge` 7d default, `MaxBytes` 5GB, `Discard: DiscardOld`, `Duplicates: 2m`, subjects `audit.>` | `apps/core/internal/audit/relay/stream.go:11,15,23-38` |
| Subject roots | `audit.` and `audit.platform.` are the **only** two in the repo | `apps/core/internal/audit/relay/nats.go:95,102` |
| A running consumer | **none.** `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns `booking/timer_test.go:113,117` and a doc comment `booking/workflow.go:76-78`; `cmd/core/serve.go` is 12 lines | as cited |
| `reminder_tiers` | a **writable, allowlisted, zero-reader** config key — accepted for `org_booking_policies`, mentioned in a surface comment, read by nothing outside its own allowlist test | `apps/core/internal/bookingconfig/allowlist.go:38`, `apps/core/internal/bookingconfig/config.go:63` |
| Realtime plane | Socket.IO v5 on the Rust signal runtime exists (`docs/architecture/webrtc-sfu.md:134-137`), **but ADR-022 is `draft`** | `docs/adr/README.md:42` |
| Notification UI / API route | **none** — no inbox, toast, `EventSource`, WebSocket, or socket.io client in `apps/web`; the only polling is onboarding status at `POLL_INTERVAL_MS = 3000` (`apps/web/src/app/onboarding/complete/page.tsx:43`); no notification route in the gateway (controllers are `v1`, `v1/audit`, `v1/auth`) | as cited |

### Design consequences of that surface

Three facts drive most of what follows, and each is load-bearing:

1. **`EmailSender` cannot express a notification.** Four positional strings cannot carry a channel, a template id, a dedup key, or a recipient object, and `TKT-151:23` requires "unknown template → refuse" — which needs a template id. The interface must widen, and because a widening interface is a breaking change to every implementor, this is a `backend-lead` build item with an owner, not an implementation detail of this ADR.
2. **The landed prod posture is not merely fail-open — it is silent.** `SilentEmailSender.Send` returns `nil` for every call (`email.go:83`) and the prod profile selects it (`email.go:92`), so a notification sent through today's sender in production **succeeds, unobservably, having gone nowhere**. That is a stronger statement than "stderr only" and it is why [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) cannot adopt either landed posture unchanged.
3. **Nothing is deployed.** No Temporal worker, no `BookingEventSink` consumer, no notice store. Any ruling here is a contract for code that does not exist yet, and the design must not assume a running pipeline — nor may it assume the bus is reliable enough to be the source of truth.

## Decision

### D1 — What a notification is

**Ruling.** A notification is a **derived, tenant-scoped, recipient-addressed, template-keyed dispatch record**. It is not a copy of domain state, not an inbox, and not a workflow. Three separable layers, and only the first two exist at MVP:

| Layer | What it is | Owner | Lifetime |
| --- | --- | --- | --- |
| **Trigger** | one of the saga's six `BookingEvent` emission sites | `booking` (already landed) | instant, at-least-once, deduped on `EventID` |
| **Intent** | `(tenant, recipient-anchor, channel, template_id, fact-map)` — the notification proper | this ADR (new) | durable; the only server state MVP requires |
| **Attempt** | one delivery attempt for one (intent, channel) | this ADR (new) | durable; the reason nothing is lost silently |
| **Notice** | a user-visible stored item with a read flag | **deferred with D2's in-app channel** | — |

**Identity.** `(TenantScope, TriggerEventID, Channel, TemplateID)` — with `TriggerEventID` being the saga's existing namespaced dedup key (`booking:{id}:expired`, `booking:{id}:cancelled`; `saga.go:531-535`, `:1145-1148`). A notice row is therefore **not** a fresh UUID with a `channel` column: the event id is already the idempotency key the producer minted, and reusing it is what makes replay a no-op instead of a duplicate mail. A business key, not a surrogate.

**The design keys off the saga's emission sites, never off audit rows — and this is load-bearing.** Two of the six sites emit an event while emitting **no** audit record: `cancelFromHeld` (`apps/core/internal/booking/cancel.go:285-298`) is `HELD → CANCELLED`, the paid cancellation, and `apps/core/internal/booking/audit_seam.go:66-77` names both it and the system-driven `PENDING → CANCELLED` as edges with **no matrix row to emit into** — the seam is still *called*, so the miss is refused and alerted (`alertAuditSeamUnmapped`) rather than silently absent. **A design keyed off audit rows would silently miss every paid cancellation**, which is the single most consequential event a customer can receive. Concretely: `cancel.go:285-298` transitions the row, refunds through the payment port, and emits a `BookingCancelled` with `Refunded: true` and a `RefundID` — the exact event a customer most needs to hear about, and the exact event with no audit row behind it. The trigger layer is therefore bound to `BookingEvent`, and `emit`'s existing `EventPending` outcome (`saga.go:1184-1199`) is the designated detector for a trigger that never arrived.

**Server-side state: yes, and it is the point.** Two durable records, both keyed by the identity above. Without them the system has the one property it must not have — a notice that nobody can tell was sent, was not sent, or was sent twice. This is what replaces ADR-007 §3.5's `log.Error(...) → return nil`: that sketch leaves no way to distinguish "delivered" from "dropped", which is why it is fail-open in substance and not only in shape.

**What a notification is not.** It is not a credential and carries none. A booking reminder or confirmation may reference an authenticated surface; it must never carry a bearer capability, because a notice that grants authority is a credential-delivery channel, and `ADR-017:64` rejects exactly that shape ("email-link reset is rejected as account-takeover-by-email"). This does **not** reach invitations: a tenant-scoped, single-use, time-bounded invitation token is a separately settled class (`ADR-025:69` — tenant-bound invites live in the tenant's own `invitations` row; `apps/core/migrations/000025_tenant_identity.up.sql:117`) and is out of this ADR's scope. The line drawn here is: **booking notices carry no capability; invitation notices carry the already-accepted capability, unchanged.**

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Notification = a `BookingEvent` consumer with no state (bus in, mail out) | Nothing survives a worker crash, so a dropped notice is indistinguishable from a delivered one — the exact defect D5 exists to remove. The saga can afford this because it reports `EventPending` to a caller; a worker has no caller. |
| Notification = an audit consumer | Two of six emission sites emit no audit record (`audit_seam.go:66-77`); the design would miss every paid cancellation. Ruled out on evidence, not on preference. |
| Notification = a durable inbox row from day one | It presupposes a UI and a read-state surface that D2 defers, and it makes MVP carry the PII-storage burden of a store nobody reads. The dispatch record delivers the durability that is actually needed; the inbox is separable later. |
| Key the intent on the recipient's email address | Repeats the design that already collided once under pressure — `email_lookup` had to be re-shaped from global-unique to per-tenant-partial after live incident 23505 (`apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:1-21`). Also puts PII in a dedup key, which `ADR-007:813` rejects. |

### D2 — The channel set

**Ruling.** Channels are an **extension point behind one interface**, and the MVP set is decided here except for one OPEN product item, named as such. A channel is added by implementing one interface and declaring one purpose — never by branching inside a sender.

| Channel | Decision | Carrier today | Basis |
| --- | --- | --- | --- |
| **Email** (transactional, per-tenant sender identity) | **MVP** | `EmailSender` exists (`journey/email.go:53-54`), one call site (`journey/service.go:767`); the shape is pinned by two tickets | `TKT-144:28-31`, `TKT-151:21-25`; the only channel with landed code and a specified sender contract |
| **In-app notice store** (server half) | **deferred** — contract specified here (D1, D8), build deferred | none — no table, no route, no UI | `TKT-155d:26,51,61` presupposes it while `TKT-155d:33` disclaims the server; the mechanism is channel-agnostic so deferring costs no rework. **OPEN — see below** |
| **SMS** | **deferred** | none | `docs/architecture/mfa.md:49-50` — the only admitted second factor is a WebAuthn credential; "No TOTP, no email OTP, no SMS, no push approval" |
| **Push / mobile** | **deferred** | none | `docs/architecture/chat-messaging.md:181` — "No push. A chat client would poll." No push plane exists and [R1](#r1--adr-022-is-draft-so-the-realtime-plane-is-not-an-available-dependency) rules push out of scope |
| **WhatsApp / other IM** | **deferred** | none | No vendor, no credential posture, no license clearance — out of scope by `docs/tickets/TKT-207`'s identical exclusion (a pin is an ADR decision, a vendor is an adoption decision with a license check, `docs/architecture/license-policy.md`) |
| **Outbound webhook** | **deferred** | none | A different contract class: durable retry, backpressure, signed payloads, replay, and per-endpoint secret custody. It would need its own ADR, and `TKT-144`'s scope is the sender, not a fan-out protocol |

#### Q2 — the MVP set is a product call, presented not invented

Two coherent MVP sets exist. This ADR does **not** choose between them.

| | **Option A — email only** | **Option B — email + in-app store** |
| --- | --- | --- |
| MVP ships | transactional email for the six saga sites | the same, plus a server-held notice store with read state |
| Server state added | dispatch record only (D1) | dispatch record + notice store (both need D8's isolation rule) |
| PII surface | one decrypt boundary (D3) | unchanged — the store is keyed on `(tenant, sub)`, never an address (D3, D8) |
| What it unblocks | `TKT-144` + `TKT-151` as written | `TKT-155d:26,51,61` in full, incl. read/unread |
| What it defers | the whole display question, and `TKT-155d`'s ACs stay unimplementable | nothing on display |
| Cost of choosing it | if product later wants B, the notice store is additive to A — no rewrite | if product never wants B, the store is a PII-holding table nobody reads, and D8's rule has to hold for nothing |

**Ruling on the parts that are mine, deferral on the part that is not.** The in-app row is marked **`deferred`** because deferral is this ADR's own reversible call and it is the repo's demonstrated default: `chat-messaging.md:181` and `mfa.md:49-50` both refuse channels on exactly this reasoning, and `TKT-229`'s own decision log records that designing the union is rejected because "MVP scope is not the ADR's to invent". **What product must rule** is whether the in-app store is promoted into the MVP set. Promoting it is a **one-line amendment to this table plus a build ticket**; nothing in D1, D3, D5, D6, D7, D8, or D9 has to change, because all of them are stated per-channel rather than for a single channel. That property — the ruling is stable under either answer — is the reason the deferral is safe to record now.

**What is settled regardless of Q2**, so neither answer leaves a hole: the channel interface's required members (D1 identity, D5 attempt outcome, D6 template, D9 metrics), consent/basis per template (D10), and the isolation rule for any channel that keeps state (D8).

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Email **and** in-app, decided here | Q2 is product's. Inventing it here is the exact "ADR silently picks a side" failure `TKT-229` P3 exists to prevent. |
| Email only, stated as final | Ignores `TKT-155d`'s presuppositions and leaves two of its tickets unbuildable with no recorded reason — the status-quo defect. |
| The union of all six rows as "MVP" | Six channels means six consent bases (D10), six sets of failure semantics (D5), and six retention stories, for a product that has no notice surface at all (`apps/web` has none). |
| A generic "channel string" on one record with a per-channel JSON blob | Reintroduces the ambiguity D1 removes: the blob is where tenant isolation, dedup, and read state go to become unenforced. Each channel gets a typed port; the union lives in the code, not in a JSON column. |

### D3 — Recipient resolution and the second PII decrypt boundary (Q1)

**The plain answer to Q1.** **Yes — a notification worker may resolve and decrypt a recipient, and it is permitted to do so precisely because doing so does not make it a second boundary. There is exactly one PII decrypt boundary in this system, and the notification worker's SMTP handoff _is_ it.** The invariant is not "one component may decrypt"; it is "plaintext email exists only at the SMTP socket, and nowhere else" (`apps/core/internal/journey/service.go:129-130`). A worker whose only plaintext operation is handing an address to the SMTP transport satisfies that invariant exactly as the invitation path already does at `apps/core/internal/journey/service.go:767`. **The worker gets its own kill switch** — `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED`, default off under the prod profile, fail-closed when off — and does **not** inherit `CSPRNG_PII_SMTP_DECRYPT_ENABLED` ([why](#why-the-switch-is-its-own-and-not-inherited)).

#### What the invariant actually protects, read rather than assumed

`journey/service.go:129-130` says "decrypt only at the SMTP boundary, never cache or log", and the surrounding fail-closed reasoning at `docs/architecture/prod-hardening-full-stack.md:271-273` records the two rejected alternatives — "skip" (masks a real operational gap behind a false success) and "`inv.Email` fallback" (couples SMTP to the legacy plaintext column and "retains plaintext retention site"). Both rejections are about **retention and false success**, not about component count. So the boundary is a property of the *dataflow shape*, and the test a design must pass is:

> Does any plaintext address outlive the call that passes it to the transport, reach a struct field, a log line, a metric label, an error message, a trace attribute, or a durable row? If no, the decrypt happened at the boundary.

The notification design passes that test by construction ([the shape below](#the-shape-that-keeps-it-one-boundary)), and fails it in every design where a recipient address or a rendered body is stored, logged, or handed to the caller. That is why the alternative "no second boundary at all" was rejected as the *default* rather than accepted as the *rule*: it is stricter, and it is the correct answer **only** if product declines email as well as in-app — which is not this ADR's to decide (Q2). Both readings are recorded below so the choice is visible rather than assumed.

#### The shape that keeps it one boundary

Four rules, and the build ticket's tests are written against them:

1. **Recipient resolution yields an opaque handle, never an address.** The handle is `(TenantScope, subject-ref)` for a booking notice and `(TenantScope, row-id)` for a pre-identity notice. An email address is not a value any caller of the resolver receives.
2. **One function owns the decrypt, and its return type is the transport, not a string.** It resolves `encrypted_email` *inside the tenant scope*, decrypts through the L3 `pii-email` Transit key (`apps/core/internal/journey/service.go:121`), and passes the plaintext directly to the transport. The plaintext's live range is one call. It is never returned to the caller, never assigned to a struct field, never cached, and never logged.
3. **Errors never carry the address.** Failures propagate as closed reason codes (`decrypt-failed`, `ciphertext-null`, `recipient-absent`), never as a wrapped value that could format the address into a string. `journey/service.go:756-759` is the precedent: a NULL `encrypted_email` is a **fail-closed skip with a stderr note that names the invite id and not the address**, and the row remains the source of truth so delivery converges when the backfill does.
4. **A tenant-boundary violation aborts, alerts, and does not retry.** If resolution would cross a tenant scope, the send is refused — never "best effort in the wrong scope". This is the mis-delivery that `TKT-144:48` ranks above a dropped reminder, and it is the one error class D5 treats as terminal rather than retryable.

#### Why the switch is its own and not inherited

`CSPRNG_PII_SMTP_DECRYPT_ENABLED` is documented with a specific, narrow blast radius: "SMTP stops sending invitation emails; invitation creation (`201`) continues" (`docs/architecture/prod-hardening-full-stack.md:361-362`). A booking notification is not an invitation. Inheriting the bit would fuse two independent rollback actions onto one switch: an emergency PII incident (which wants **every** decrypt off) and a mail-transport outage (which wants **only one channel** off, without touching the PII posture or stopping tenant onboarding). One bit that can only turn two unrelated subsystems on or off together is not an incident control. So: **own switch, default off under the prod profile, fail-closed when off** — the same posture as `NewNoopEmailSenderFromEnv` selecting the silent sender unless forced (`apps/core/internal/journey/email.go:92`), except fail-closed means *no send plus an alert plus a dispatch record in FAILED*, not a silent success (D5).

#### Recipient identity semantics

The recipient anchor is `(TenantScope, subject-ref)`, and it rests on three accepted facts:

- **`sub` is stable and never recycled** (`docs/adr/ADR-017-auth-constructions.md:49,69`), which makes `(tenant, sub)` a durable, non-recyclable anchor — the right property for dedup, and precisely what an email address is not.
- **It is tenant-scoped, so two tenants enrolling the same human get two unlinkable rows.** `ADR-025`'s per-tenant B2/C-side posture is the authority; a global `sub` as a notice key would be the cross-tenant join this repo refuses to make.
- **No notice carries a bearer capability.** ADR-017:64 rejects email-link credential reset as account-takeover-by-email, so a booking notice references an authenticated surface and never grants one. The invitation class keeps its already-accepted capability (`ADR-025:69`, `apps/core/migrations/000025_tenant_identity.up.sql:117`) and is out of scope.

For a pre-identity notice — an invite, before any `sub` exists (`apps/core/internal/models/tenant_identity.go:166`, "No code populates this table yet") — the anchor is the row id, which is why [R10](#r10--publicpendingadmininvites-has-no-consumed-state-columns) matters: a row that is **destroyed at accept** (`apps/core/migrations/000026_pending_admin_invites.up.sql:49-50`) leaves no anchor to de-duplicate against.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| **No second boundary — the worker may not decrypt at all** | Correct *only* if no channel ever reaches a human outside an authenticated in-app session. That forecloses email, which two tickets specify and which has landed code, before Q2 is answered. Retained as the recorded fallback if Q2 resolves to in-app-only; then this ADR is amended and the SMTP-only invariant stands alone. |
| Decrypt in the saga / widen `BookingEvent` to carry an address | `saga.go:524-529` states the no-PII field as a **design decision** ("an event is not the place to anticipate them"). Widening it to make a downstream job convenient reverses that decision for a convenience, and it would put an address in a message that `ADR-002:26` and `:30` constrain histories against. |
| Broad decrypt in the worker; hydrate the recipient into the notice record | Makes a durable notice store a PII store. That is the "plaintext retention site" `prod-hardening-full-stack.md:271-273` refuses, re-introduces the `email_lookup` collision class (R4), and inverts `ADR-001:133,167`'s no-plaintext-in-headers posture for a record that does not need it. |
| Inherit `CSPRNG_PII_SMTP_DECRYPT_ENABLED` | Fuses two rollback actions with different blast radii onto one bit ([above](#why-the-switch-is-its-own-and-not-inherited)); a PII incident response could not disable notification decrypt without also stopping invitations, and vice versa. |
| One decrypt, but pass the address up to the worker and let it send | Two components hold plaintext, which is a second boundary by any honest reading, and it is the shape that makes the next feature request ("let the notice store show the address") incremental instead of architectural. |

**For `security`'s review specifically:** the load-bearing claim is that rule 2's "return type is the transport, not a string" is what makes this one boundary rather than two. If `security` judges that a decrypt helper returning a `string` cannot be structurally prevented from leaking (log call, error wrap, debugger, heap capture) at the discipline this repo enforces by convention rather than by type system, then the ruling inverts: the notification path is **denied** a decrypt, email is deferred with it, and Q2 is forced to in-app-only. That is a legitimate outcome of this review and it is recorded here as the branch to take rather than a reason to hedge.

### D4 — Timer home: NATS JetStream for reminders; Temporal stays for saga-step timers

**Ruling.** Two timer classes, one test between them:

> **A timer belongs to Temporal iff its firing drives a state transition carrying money or compensation, or its lifetime is a saga's lifetime. Otherwise it belongs to JetStream.**

| Class | Instances | Home | Authority |
| --- | --- | --- | --- |
| **Saga-step timer** | Timer-A (`PENDING → EXPIRED`, releases a slot), Timer-B (`HELD → EXPIRED`, refunds through the payment port), compensation | **Temporal** — unchanged | ADR-002:18 reserves Temporal for saga-with-compensation; `TKT-188b:93` already built and tested these there |
| **Reminder timer** | ADR-007 §3.5 / §8.4 reminder pings | **NATS JetStream delayed delivery** — `ADR-007:405-407` superseded by reference | `ADR-002:22` (upheld); this section |
| **Retry backoff inside a saga step** | activity retry | **Temporal SDK retry** | `ADR-002:22`'s `retry backoff` example, read (not superseded) |
| **Retry backoff outside a saga** | — | unclassified | left open; no consumer exists to classify it |

**Why the reminder is JetStream, on the merits:**

1. **It is not a saga step.** A reminder has no compensation, no child workflow, and no human-in-the-loop; it reads a booking that already exists and acts on what it finds. `ADR-002:18` reserves Temporal for "Saga with compensation" and `ADR-002:22` for nothing — which is what makes the two accepted lines a genuine contradiction rather than a compatible reading.
2. **A Temporal reminder buys durable history it does not need.** Histories persist payloads, retries, and sleeps and must never carry plaintext PII (`ADR-002:26,30`). A reminder produces one fire per (booking, tier) whose history outlives the notice's usefulness, for a job whose correctness D4 makes independent of the timer anyway ([level-triggered](#level-triggered-reminders-the-source-of-truth-is-a-query-not-a-message)).
3. **JetStream is the substrate that exists.** `ADR-002:22` is accepted and its stream-config path has landed (`apps/core/internal/audit/relay/stream.go:23-38`, adapted per D7), and ADR-009's outbox→publish chain is `accepted`. Temporal has **no deployed worker at all** — `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns only `apps/core/internal/booking/timer_test.go:113,117` and the doc comment at `apps/core/internal/booking/workflow.go:76-78`, and `cmd/core/serve.go` is 12 lines. Ruling reminders to Temporal means standing up a production worker fleet before the first mail; ruling them to JetStream does not.
4. **The reminder has no need for a workflow identity at all.** `ADR-007:407`'s `{tenant_id}:booking:remind:{booking_id}:{reminder_type}` is superseded, and it is superseded for a reason independent of the transport: it keys on `{tenant_id}` while `ADR-007:812` requires "the opaque `tid`, never the tenant slug", and `ADR-007:813` rejects human-readable keys outright. The replacement identity is `(TenantScope, booking_id, template_id)`, resolved inside the tenant scope — a business key, no slug, no PII, nothing that needs a workflow ID to be unique.

#### Level-triggered reminders: the source of truth is a query, not a message

This is what makes the ruling cheap to be wrong about, and it is the design's main contribution:

> A reminder timer exists only to make a **due** reminder visible at the right moment. It is never the source of truth. The source of truth is the query — *CONFIRMED bookings with a due tier and no dispatch row for `(booking, template)`* — run periodically.

So a lost timer, a message purged by stream retention, a crashed worker, or a deploy that skipped the schedule all degrade to **late**, never to **absent**: the reconciliation query finds the missing `(booking, template)` pair and produces the dispatch row. `notification_reconcile_gap_total` (D9) is the alert that fires when the query finds work, so the gap is visible rather than inferred. This is why D7's stream-retention objection is survivable and why D4 does not have to be right about delivery guarantees.

**What this ruling does NOT do.** It does not overturn Timer-A/Timer-B. They fire transitions — one of them refunds money — and `TKT-188b:93` is landed, tested, and explicitly conditioned on "§3's design (Temporal) governs **until an architect rules**". Ruling for them now would be a rewrite of working code for no security or correctness gain, so this ADR ratifies the landed position and records `ADR-002:22`'s `slot-hold expiry` example as stale **by landed code** rather than by this decision ([Supersedes and Amends](#amends--adr-00222)). The cost of that choice is stated: a repo reader comparing `ADR-002:22` to `TKT-188b:93` finds a disagreement, and this section is where the disagreement is resolved.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| **Temporal for everything** (ADR-007:405 as written) | Pays durable-history cost and a worker-fleet dependency for a job with no compensation, and leaves a key (`{tenant_id}`) that its own appendix forbids. Would also invalidate landed, tested Timer-A/Timer-B code. |
| **JetStream for everything** (ADR-002:22 read literally, including slot-hold expiry) | Moves a **money-bearing, transition-firing** timer off the engine that already runs it and whose compensation semantics the saga relies on, for no gain. Literal maximalism is not the class test. |
| Temporal for reminders, deferred until a worker exists | Leaves P1 open, leaves `TKT-188:40` and `TKT-155d:74` blocked, and buys nothing: with level-triggered reconciliation the choice is reversible and cheap, whereas leaving it open is the status quo this ADR exists to end. |
| Schedule reminders with the saga as a child workflow | Makes a reminder's lifetime the booking saga's lifetime, so an open saga accumulates a reminder history per tier per booking, and a workflow that outlives its own purpose is the retention problem `ADR-002:26` exists to prevent. |
| An in-process ticker, no bus | Per-pod timers with no shared state: two pods schedule the same reminder and the dedup window is a race, not a guarantee. Rejected — and it is also `TKT-188b:93`'s recorded rejection for the same reason. |
| Store the scheduled instant in the booking row and let a reader compute "due" | That **is** level-triggering, and it is the reconciliation half of this ruling rather than an alternative to it. Recorded because it is the cheapest possible implementation and the one a builder should recognise as already-ruled. |

### D5 — Failure semantics: fail-closed at the notice, fail-open at the domain

**Ruling.** Two postures, deliberately split, and they replace `ADR-007:412-435`'s `log.Error` → `return nil`:

| Concern | Posture | Why |
| --- | --- | --- |
| **The booking transition** | **never rolls back.** A notification failure must not un-expire a booking, un-refund a deposit, or release a slot again | The saga already has this right and it is upheld: `emit` alerts and reports `EventPending`, and the expiry still completes (`saga.go:1184-1199`; the port contract at `saga.go:556-560`: "a slot must not be held because a notification bus is down") |
| **The notice** | **fail-closed.** Every attempt ends in exactly one of `DELIVERED` · `FAILED` · `SUPPRESSED`, durably, and every non-`DELIVERED` outcome alerts and increments a counter | Without a terminal per-attempt state there is no way to tell delivered from dropped — `ADR-007:430-435` conflates them, which is why P2 is a substance defect and not a style one |

**Every attempt terminates in a recorded state.** `FAILED` is retried with bounded backoff; on exhausting the bound it becomes `FAILED_TERMINAL` and stays queryable rather than disappearing. `SUPPRESSED` is the intentional no-send: consent withdrawn (D10), recipient absent, or the kill switch off (D3). `SUPPRESSED` exists so that "we deliberately did not mail this" is a **distinguishable, countable state** rather than a `FAILED` that pages someone or a success that lies.

#### Reconciling the two landed postures

`TKT-229` R6 records two outward-facing channels with different failure observability. Both are inspected, and **neither is adopted**:

| Landed posture | Where | Verdict |
| --- | --- | --- |
| `BookingEventSink` — alert on error, swallow, report `EventPending` | `apps/core/internal/booking/saga.go:1189-1199` | **Adopted as the shape, extended.** It is the better of the two because the failure is *observable and correlated to a caller-visible outcome*. What it lacks is durability: `EventPending` is an in-memory struct field, so it dies with the process |
| `EmailSender.Send` — write stderr, keep the 201 | `apps/core/internal/journey/service.go:768-770` | **Rejected as a notification posture.** Stderr is not an alert, not a counter, and not correlated with a notice identity |
| `SilentEmailSender.Send` — return `nil` for everything, selected under the prod profile | `apps/core/internal/journey/email.go:83,92` | **Rejected outright, and this is the strongest single argument for D5.** Under the prod profile every send **succeeds, unobservably, having gone nowhere**. That is fail-open *and* silent: no error to alert, no counter to move, and a caller that checked the return value would conclude delivery happened |

**The one posture reconciled onto: alerted, counted, durable, retried.** The saga's alert vocabulary (`event-sink-failed`, `event-sink-unavailable`) is the precedent for how this repo names an outward-channel failure, and the notice path uses the same shape with a notice-scoped vocabulary.

**Fail-closed applies to the two mis-delivery classes specifically, and they are terminal, not retryable:**

1. **Cross-tenant resolution** — abort, alert, never retry. `TKT-144:48`'s reasoning governs: "A dropped reminder is recoverable and visible; a wrongly-sent cross-tenant notice is a disclosure incident."
2. **Template resolution failure** — refuse the send, alert, never retry. An unknown or undeclared template is a build defect, and retrying it produces a repeated alert storm rather than a mail (`TKT-151:23`: "unknown template → refuse").

**Retryable:** transient transport failures, which is what `TKT-144:31` means by "send failure → logged + retried per policy, never a silent state change".

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Adopt ADR-007 §3.5 fail-open (log and return nil) | Already decided against by `TKT-144:48`, and the reason is sound: a dropped reminder is recoverable, a mis-sent notice is a disclosure incident, and fail-open is the posture that makes the first one invisible. |
| Adopt the saga's posture unchanged — alert and swallow | `EventPending` is an in-memory field, so after a crash the record that a notice was pending is gone. Alerts are not state. |
| Adopt `journey/service.go:768` (stderr only) | Not an alert, not a counter, not correlatable to a notice. Kept only for the **invitation** path, where its documented constraint is real and narrow: no idempotency outcome is stored yet, so failing there would push the client to retry into a duplicate row (`journey/service.go:739-743`). That constraint is a property of the invitation flow and does not transfer to reminders. |
| Adopt `SilentEmailSender` semantics as the prod default | It is a *delivery-off* switch (`email.go:79`: "delivery off, issuance unaffected"). As a notification posture it is fail-open **and** unobservable — see the table above. If delivery must be off in prod, the correct expression is `SUPPRESSED` (a counted, alerted state), not `nil`. |
| Fail closed at the domain too — refuse to complete a booking whose notice failed | Couples a money path to a mail provider. `saga.go:556-560` already names why that is wrong: "a slot must not be held because a notification bus is down". |
| Retry everything, bounded | Mis-delivery and template defects are deterministic; retrying them converts a single alert into an unbounded one and, in the mis-delivery case, widens the exposure. The two classes are terminal. |
| Queue indefinitely until delivered | An unbounded queue for a notice about an expired booking is a store of stale mail; bounded attempts plus a queryable `FAILED_TERMINAL` is the honest outcome, and the row is what an operator replays from deliberately. |

### D6 — Template and rendering ownership: server-owned, closed vocabulary

**Ruling.** A notification carries a `template_id` and a **fact map**, never a rendered message. Rendering is server-side, at the delivery adapter, downstream of the bus. The template vocabulary is closed, server-owned, and per-tenant-resolvable; a `template_id` with no entry is **refused**, never rendered from a default.

This replaces ADR-007:428's inline ternary (`req.ReminderType == "24h" ? "Your session is in 24 hours" : "Your session starts in 1 hour"`), which hard-codes presentation at the call site and puts the message body in a workflow argument — the class `ADR-002:26,30` constrains histories against and the class `ADR-007:813` rejects.

**Four rules:**

1. **Closed, enumerated vocabulary.** Every template is registered with an id, a per-tenant sender binding (D2's email row; `TKT-144:30`), a declared **purpose** (D10), and a fact schema. `TKT-144:29`'s rule — "every booking template enumerated; no inline/custom templates at send time" — is adopted verbatim.
2. **Refuse on unknown.** `TKT-151:23`: "Template allowlist enforcement at send time (unknown template → refuse)". Refusal is terminal (D5), not a fallback render.
3. **No body on the bus.** `docs/architecture/architecture.md:130` — "NATS carries events and signals, not domain data" — and a rendered body is domain data that carries a person's booking facts. Only `template_id` and the fact map cross the bus; rendering happens inside the tenant scope at the adapter.
4. **Per-tenant sender identity, never per-tenant template bodies.** Templates are server-owned; the tenant controls the **sender identity** it sends as (`TKT-144:30`), not the message text. That asymmetry is deliberate: `bookingconfig`'s mass-assignment allowlist already rejects unknown keys 422 rather than dropping them (`apps/core/internal/bookingconfig/allowlist.go:129-173`), so a per-tenant `reminder_templates` key does not exist and would be a deliberate widening of that allowlist — which is an allowlist change for its own ticket, not something an ADR grants by implication. Today the only reminder-adjacent key accepted on `org_booking_policies` is `reminder_tiers` (`bookingconfig/allowlist.go:38`), and it is read by nothing (D11's R9).

**Log and trace hygiene.** No rendered body, no address, and no template-substituted string appears in any log, metric, trace, span, or error. Labels are `kid` + scope only, per `docs/architecture/signup-fields.md:147`. This is the D3 rule restated for the rendering layer, because a render is the most likely place for a name or a time to escape into a log line.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Keep ADR-007:428's inline ternary | Presentation decided at the call site; the body becomes a workflow argument, colliding with `ADR-002:26,30`; and it is exactly the "inline/custom template at send time" `TKT-144:29` forbids. |
| Render client-side from the fact map | Moves the message into the client, which then holds a rendered booking notice — a plaintext copy outside every control D3 establishes. Rejected for the same reason `ADR-001:20`'s session-metadata posture is not extended to message bodies. |
| Per-tenant authorable templates | An allowlist widening plus a stored-template PII surface plus a cross-tenant rendering path, for zero product value at MVP. `bookingconfig/allowlist.go:129-173` already treats unknown keys as 422-and-refuse, so this is a deliberate exception, not a default. |
| One generic template with a slot map | Slot maps are templates with the audit trail removed: the fact map becomes the vocabulary, and an unlisted fact silently disappears or silently ships. A closed per-template fact schema is the same discipline applied per template. |
| Fall back to a default template on lookup failure | Recreates fail-open at the presentation layer: a typo'd or un-migrated `template_id` mails a real person the wrong message, and `FAILED` is the correct outcome. |

### D7 — Transport: a `notify.` root and its own stream, never `audit.`

**Ruling.** The notification intent rides a **new subject root `notify.`** on **its own JetStream stream**. It does not ride `audit.` and does not ride the `AUDIT` stream. The saga keeps calling the `BookingEventSink` port unchanged (`saga.go:553-563`); the notification worker is that port's first real implementation, which is the layering `apps/core/internal/booking/audit_seam.go:22-42` already argues for ("This package CALLS, TKT-150 SIGNS") — `booking` must not learn what a bus subject is.

**Why `AUDIT` is the wrong stream, item by item.** `apps/core/internal/audit/relay/stream.go:23-38` is configured for audit retention and every one of its parameters is wrong for a user-facing notice:

| `AUDIT` config | Value | Why it is wrong for a notice |
| --- | --- | --- |
| `Duplicates: 2 * time.Minute` | `:36` | The dedup window is shorter than any plausible retry horizon, and it is shorter than a reminder's lead time. A re-published notice is re-delivered — the mail the customer receives twice — while a real retry at +5 min is treated as a distinct message |
| `MaxAge` (7d default) | `:24-26,32` | A notice whose delivery is pending across a weekend is purged before anyone retries it. Correct for a rolling audit window, wrong for a queue |
| `MaxBytes` 5GB + `Discard: DiscardOld` | `:33,35` | Under pressure the stream **silently drops the oldest** — a silent-loss path, which R6 exists to eliminate. An audit record losing a race is tolerable; a customer's refund notice losing one is not |
| `Subjects: audit.>` | `:15` | Reusing the root makes every `audit.`-scoped consumer, ACL, dashboard, and cross-tenant mirror ingest notices. ADR-024's storage decision is per-tenant audit tables with JetStream **cross-tenant mirroring** — a user-facing notice must not inherit that retention and mirroring posture |
| `StreamName = "AUDIT"` | `:11` | The stream is named for its purpose. A notice in a stream called `AUDIT` is a lie an operator will read six months later |

`audit.` and `audit.platform.` are the only subject roots in the repo (`apps/core/internal/audit/relay/nats.go:95,102`), so a new root is genuinely new — and it is a **companion root in the sense the gate means**, not a fork: same NATS server, same mTLS posture, same outbox→publish chain from ADR-009, same JetStream. New in name, retention, and authorization only.

**What crosses the bus, and what does not.** Across: `TenantScope` (opaque kid), `TriggerEventID`, `BookingID`, `Type`, `From`, `To`, `At`, `Reason`, `SlotReleased`, `Refunded`, `RefundID` — i.e. `BookingEvent` as landed, plus the notification's own `(channel, template_id, recipient-anchor)`. Never across: a recipient address, a rendered body, or any PII. This inherits `BookingEvent`'s own discipline (`saga.go:524-529`) rather than widening it.

**Delivery guarantees.** JetStream with **explicit ack**, so an unacknowledged message is redelivered after the worker's ack wait; at-least-once, deduplicated by D1's identity on the consumer side, never by the stream's 2-minute window. Retention for the `notify.` stream is set to exceed the longest retry horizon — and because D4 makes reconciliation the correctness mechanism, a purge is a **latency** event and not a loss event. That is the whole reason retention tuning here is a configuration detail rather than a correctness argument.

**The saga's direct sink call is acknowledged as a bounded gap.** `emit` calls the sink inline and reports `EventPending` in memory (`saga.go:1184-1199`); there is no outbox row for a `BookingEvent` today. So between the saga's emit and the worker's durable dispatch row there is a window in which a crash loses the trigger. It is **bounded and detected** rather than closed here: `EventPending` is the detector, `notification_reconcile_gap_total` is the backstop, and closing the window properly means an outbox row in the booking transaction — which is ADR-009's pattern applied to the saga, and that is a **build-ticket** item for `backend-lead`, named here rather than quietly assumed.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Publish under `audit.` on the `AUDIT` stream | Inherits a 2m dedup window, a 7d purge, and `DiscardOld` silent-drop, and puts a user-facing notice into an audit retention and cross-tenant-mirroring posture. See the table above. |
| Publish under `audit.<tenant>.` with a new stream | Keeps the misleading root. A subject root is a namespace boundary an operator and an ACL both read; reusing `audit.` means every audit-scoped grant now reaches notices. |
| No bus — the saga calls the sender directly | Recreates ADR-007 §3.5's coupling, makes the booking package depend on mail, and gives nowhere to put retry or the per-attempt record D1 requires. It also breaks `docs/architecture/architecture.md:130`'s separation, which keeps events off the transactional path. |
| Temporal as the notification transport | Rejected by D4 for reminders; for the *delivery* leg specifically, a workflow per notice is durable history per mail (D4 reason 2). |
| At-most-once (ack before send) | Loses a notice on a crash mid-send with no record. The landed repo posture is already at-least-once with `EventID` dedup (`saga.go:531-535`); keeping at-least-once and making the **consumer** idempotent is the consistent choice. |
| Reuse `AUDIT` with a longer `MaxAge` and no `DiscardOld` | "Fixing" the audit stream for a second purpose couples audit retention to notice retention, and `relay/EnsureStream` (`stream.go:41-43`) is idempotent — so the next audit config change would silently revert the notice tuning. |

### D8 — Tenant isolation: schema-scoped, not column-scoped, not RLS

**Ruling.** Any notice state — the dispatch record (D1) and, if Q2 promotes it, the notice store — is a **`TenantModels()` member in a `tenant_{tid}` schema**. It carries **no `tenant_id` column** and **no RLS policy**. The subject row is addressed by its opaque kid inside the tenant schema, and tenant isolation is the schema boundary.

**The rule, and the three sources that already state it:**

1. "Tenant isolation is enforced by Postgres schemas, not by a `tenant_id` column on tenant-scoped tables … the application sets `search_path` on the connection so that queries resolve against that schema only" — `apps/core/internal/models/doc.go:5-9`.
2. `SchemaName` composes `tenant_{tid}` and is "the single source of truth for the mapping" — `apps/core/internal/models/tenant.go:244-249`.
3. The rule is **test-enforced**: any column literally called `tenant_id` on a tenant model fails the build — `apps/core/internal/models/models_test.go:69-71`.

**Why notices are tenant-scoped and not platform-global.** A notice is addressed to a subject *within* a tenant and read-marked per `(tenant, subject)`. Compare the one table that **is** platform-global by construction: `public.pending_admin_invites`, justified at `apps/core/migrations/000026_pending_admin_invites.up.sql:40-42` because "the row is addressed to a tenant that may not exist yet, and a UUID would dangle". A notice never has that condition — the tenant it belongs to exists by definition, because a booking in it exists. So the 000026 exception does not transfer, and a notice is not a `PublicModels()` member.

**Why not column-scoped + RLS, when one existing table does exactly that.** `public.invitations` is column-scoped with a `tenant_id` column (`apps/core/migrations/000003_rbac_membership.up.sql:275`) and a retrofitted RLS policy (`apps/core/migrations/000011_rls_enforcement.up.sql:94-95`). That is a **migration-era artifact**, not the strategy: `tenant_template.invitations` (`apps/core/migrations/000025_tenant_identity.up.sql:117`) deliberately carries **no** policy, because "the schema IS the boundary" (`000025:15-16`). Having two tables that each pick one of the two strategies is the defect; adding a third table that picks a third way would triple it. One mechanism, and the mechanism the data-layer model enforces.

**And R4 makes the column-scoped route actively hazardous here.** `email_lookup` already had to be re-shaped from global-unique to a per-tenant partial unique index after live incident 23505 — two tenants inviting the same email collided (`apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:1-21`). R4's generalizable lesson is that an email-derived column on a shared table invites collisions under exactly the pressure a multi-tenant system applies. **A notice row therefore carries no email-derived column at all** — the recipient is `(tenant, subject-ref)`, so there is nothing for `email_lookup`-style uniqueness to collide over.

**What this ADR does NOT settle.** The disagreement between the two existing invitation tables is **not** resolved here. `apps/core/internal/models/tenant_identity.go:166` records that "No code populates this table yet", so the tenant-scoped table has no runtime behaviour to compare, and choosing between them is a data-layer question about two tables this ADR does not own. **Handoff, owner `database-lead`:** converge `public.invitations` and `tenant_template.invitations` on one strategy, or record why both must persist. ADR-030 applies its own rule to notice state and takes no position on theirs.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| `public.notices` column-scoped + RLS (copying `public.invitations`) | Copies a migration-era artifact and adds a `tenant_id` column that the data-layer model test forbids on tenant models (`models_test.go:69-71`). Two isolation mechanisms doing one job is what produced the `email_lookup` incident class. |
| Platform-global `public.notices` with `tenant_id` | The recipient is a `(tenant, subject)` pair; a global table makes every read a cross-tenant filter, and the "one row, read by everyone with a tenant predicate" shape is the one R4 says already broke under collision. |
| Tenant-scoped **plus** an RLS policy as defence in depth | `000025` shows the schema already *is* the boundary and the policy was not added. Adding one is a third mechanism for a job two already do, and an RLS policy on a per-tenant schema is a no-op that reads like a control. |
| Reuse `public.invitations` to carry notice state | Invitations are a different class (`ADR-025:69`, email-only pre-identity rows) with a token lifecycle; notice state has a delivery lifecycle and a read flag. One table, two lifecycles, and a token column on a notice row is a credential on a read-marked record. |
| Per-tenant notification *schema*, not table | Rejected: the schema is the tenant, so a per-notification schema is a third isolation axis nobody has a model for. `models/tenant.go:244-249` composes exactly one schema per tenant. |
| A notice store keyed on `(tenant, email)` | R4, twice over — the collision class and PII-in-a-key. |

### D9 — Observability and the no-silent-loss rule

**Ruling.** Every notice is countable, and a notice nobody knows was lost is a defect of the subsystem, not an operational surprise. Five named signals, each on `kid` + scope labels only — never a rendered body, never an address, never a template-substituted string (`docs/architecture/signup-fields.md:147`).

| Signal | Shape | Answers |
| --- | --- | --- |
| `notification_attempt_total{channel, template_id, outcome}` | counter, `kid` label | how many sends happened, and how they ended |
| `notification_failure_total{channel, reason}` | counter, closed `reason` vocabulary | *why* they ended badly — the only way a burst is triaged |
| `notification_pending_gauge{channel}` | gauge | is a worker stuck? A backlog with no counter move is invisible otherwise |
| `notification_reconcile_gap_total` | counter | **the only signal that catches a purged bus message.** D4's reconciliation query finds a due, undispatched `(booking, template)`; if this counter is ever non-zero, the timer path lost something and the work is being recovered. Non-zero is an alert, not a curiosity |
| `notification_suppressed_total{reason}` | counter | consent-withdrawn and kill-switch-off sends are visible instead of silent |

**The rule, stated as one sentence:** *no attempt may terminate without incrementing exactly one of the counters above.* That is the mechanical form of R6, and it is testable — an attempt record whose outcome is not represented in a counter is a defect.

**The posture inherited, and the one rejected.** Alert names follow the saga's existing outward-channel vocabulary (`event-sink-failed`, `event-sink-unavailable`; `saga.go:1191,1195`) with notice-scoped names. `journey/service.go:768`'s stderr write is **not** observability: it is unstructured, uncounted, uncorrelated to a notice identity, and absent from every dashboard. D5 already rules it out as a posture; D9 records why it cannot be the observability story either.

**On retention of the observability surface.** Counters are the durable record; the dispatch row is the per-notice record (D1). Neither carries PII, so neither participates in R4's collision class. What *is* recorded as a cost: `notification_reconcile_gap_total` is the load-bearing signal of the whole design (D4), and it is a **query-side** observation — if the reconciliation job is the thing that breaks, the counter that reports the break is downstream of the break. That asymmetry is why the job's own liveness is also on the pending gauge rather than trusted to its own query.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Structured logs only, no counters | Log volume is not a control. "Can an operator see that 40 notices were suppressed last hour" needs a counter, not grep. |
| Alert on every failure attempt | Every transient blip becomes an alert, and alert fatigue is how the one real cross-tenant abort gets missed. Counters carry volume; alerts carry the classes that are terminal (D5) and a non-zero reconcile gap. |
| No `reconcile_gap` counter because "the timer works" | The timer is the one component whose failure the system is designed to absorb (D4), which is exactly why its failure must be visible. A counter that only fires when things work is not an observability signal. |
| Reuse the saga's `EventPending` as the signal | In-memory, per-process, dies with the crash it would report on (D5). |
| Metrics labelled by template id and tenant | `template_id` is safe (a closed server-owned vocabulary). Tenant via `kid` is safe (a scope label). Anything finer is an enumeration surface, and the repo's rule is `kid` + scope only. |

### D10 — Consent and basis: consent gates the promotional class only

**Ruling.** Two classes, and the distinction is not a convenience — it is the repo's own already-ratified position:

| Class | Examples | Basis | Consent gate |
| --- | --- | --- | --- |
| **Transactional / operational** | booking confirmation, reminder, expiry, cancellation, refund notice | **contract, by necessity** — the notice is about an operation the subject initiated | **none**, and a notice in this class that is suppressed for lack of consent is a *bug*, not a policy |
| **Promotional / non-transactional** | anything the tenant sends that is not about a specific operation the subject took | **consent, per recipient** | **required**, per tenant and per purpose, recorded and queryable |

**The authority for the first row is tracked, and it is the repo's own words.** `docs/architecture/tenancy-data.md:89`: "Opt-in storage applies to L1 artifacts (recordings, transcripts, AI prompts, confidential docs) with owner-set scope and retention under L2 envelope once consented; **L2 operational PII (bookings, directories) is stored by necessity under tenant keys, NOT by opt-in.**" A booking notice is an L2 operational artifact about a booking the subject already created, so it is stored and sent by necessity, on contract — and it is **not** consent-gated. Two further tracked sources say the same thing in the same register: `docs/architecture/rating-and-reviews.md:273` classifies an opinion record as "stored by necessity and not by opt-in", and `docs/architecture/content-moderation.md:983` states that "basis attaches to the processing, not the readability" and that contract basis is "Already settled and **must not be reopened** as a consent question" for accounts and bookings.

#### R5's evidence-status caution, answered by construction

`TKT-229` R5 records that `docs/research/compliance-readiness.md` is cited for launch-blocking email-notification consent rules but is **untracked**. Verified in this pass, and it is a real disclosure, not a formality:

```
$ git ls-files --error-unmatch docs/research/compliance-readiness.md
error: pathspec 'docs/research/compliance-readiness.md' did not match any file(s) known to git
$ git ls-files docs/research/
docs/research/session-durations.md
```

So: **no ruling in this ADR rests on that document.** D10's binding rule comes from `tenancy-data.md:89`, `rating-and-reviews.md:273`, and `content-moderation.md:983` — all tracked — and the untracked document's "launch-blocking" framing is recorded as **unverified input**, not as authority. `ADR-001:206` already discloses the same three-file untracked set including this one, so this is a known debt, not a new discovery. **Owed:** track it, or re-cite its consent content from a tracked home. **Owner: PM**, the same debt `ADR-001:206` names.

The right response to an uncitable compliance claim is not to drop the concern and not to lean on it. It is to make the design **consent-ready** while the classification question is open: the consent record for the promotional class is a first-class artifact of the tenant schema (D8), and every template **declares its purpose**, because a template with no declared purpose cannot be classified into either row of the table above.

#### The gate itself

- **Every template declares a purpose**; a template with no declared purpose is **refused at registration** — the same refuse-unknown discipline as D6, applied to the classification instead of the id. A template whose purpose is not one of the closed vocabulary is refused at send time (`TKT-151:23`'s discipline, D5's terminal class).
- **Promotional sends require a per-`(tenant, subject)` consent record**, stored in the tenant schema, tenant-scoped so a tenant can never see or set another tenant's consent state (D8). The tenant admin is the controller for promotional sends to their own tenant's subjects.
- **Transactional sends carry no consent requirement** — and the practical consequence is recorded, because it is the thing a reviewer will otherwise assume is missing: a booking notice cannot be suppressed by a "do not email me" preference without breaking a payment and refund path. If product wants transactional notices suppressible, that is a **product** decision with a cost (a suppressed cancellation notice is a support incident), and it needs its own ruling. **Not decided here.**
- **Suppression is visible, never silent** (D9): `notification_suppressed_total{reason}` exists precisely so a promotional suppression is a countable fact rather than a mystery.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Gate ALL notifications on consent | Contradicts a tracked, already-ratified posture (`tenancy-data.md:89`; `content-moderation.md:983` calls it settled and "must not be reopened"), and it would make a refund notice suppressible — a support and liability outcome, not a privacy improvement. |
| Gate none of them, "email is not personal data processing" | A tenant's promotional mail to a named subject is processing about a person, and the tracked sources treat contract basis as a real basis rather than as an exemption. The refusal to gate transactional notices rests on their classification, not on a claim that consent is irrelevant. |
| Lean on `compliance-readiness.md` as launch-blocking authority | It is untracked (`git ls-files --error-unmatch` fails; `git ls-files docs/research/` returns only `session-durations.md`). `ADR-001:206` records the same disclosure. Citing it as authority would put a load-bearing claim on non-committed state. |
| Consent as a boolean on the user row | One boolean cannot express per-purpose, per-tenant state, and it would need a `tenant_id`-bearing consent table — which is exactly the column D8 and R4 rule out for a shared table. |
| Let the tenant set consent for its own subjects by default-on | A default-on consent record is not consent. `content-moderation.md:576` rejects the per-tenant-flag version of exactly this ("a per-tenant flag makes 'your recording is private' a setting, and the claim unverifiable per tenant") and the reasoning transfers unchanged. |

### D11 — Explicit deferrals, their owners, and the meta-fact that nothing runs

#### The meta-fact, stated first

**No consumer of `BookingEvent` exists anywhere in this repository, no Temporal worker is deployed, and `cmd/core/serve.go` is 12 lines.** `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns exactly four hits — `apps/core/internal/booking/timer_test.go:113,117` and the doc comment at `apps/core/internal/booking/workflow.go:76-78`. Every ruling in this ADR is therefore a **contract for code that does not exist**, and none of them may be read as describing a running pipeline. Two consequences the build tickets inherit:

- **The dispatch record, the `notify.` stream, and the reconciliation query must be landed and *running* together.** A partial landing has no correctness property: without the reconciliation query the level-triggered design (D4) degrades to edge-triggered, which is the fragility this ADR exists to avoid.
- **Timer- and e2e-dependent evidence stays backend-gated until then**, on `TKT-155d:74`'s own disposition ("may require explicit backend-gated skip with follow-up, per TKT-108 precedent"). This ADR does not unblock that; it removes the *architectural* blocker that `TKT-155d:74` was waiting on.

#### R1 — ADR-022 is `draft`, so the realtime plane is not an available dependency

**Ruling: arrival is polled, not pushed.** If and when the in-app channel is built (Q2), new notices reach the client by **polling the notice store over the existing authenticated API** — not over Socket.IO, not over `EventSource`.

Two reasons, and the second one is the useful finding:

1. Socket.IO on the Rust signal runtime exists (`docs/architecture/webrtc-sfu.md:134-137`) but **ADR-022 is `draft`** (`docs/adr/README.md:42`), so it is not an accepted dependency. Ruling for socket delivery would mean ruling against a draft ADR, and this ADR will not do that. `docs/architecture/chat-messaging.md:181` already records the repo's own position on the same question: "No push. A chat client would poll."
2. **`TKT-155d:61`'s "live-region for new arrivals" is an a11y affordance, not a transport.** A live region is satisfied by any re-render that moves a new notice into the DOM — which a poll does. So `TKT-155d`'s a11y AC does **not** create a dependency on a realtime plane, and `frontend-dev` does not need to wait for ADR-022 to satisfy it. Recorded because the natural reading of "live-region" implies push, and that reading would stall a ticket on an ADR that has nothing to do with a11y.

**Owner if this ever changes:** ADR-022's author, then `architect` to amend D11. **Trigger:** ADR-022 reaching `accepted`.

#### R9 — `reminder_tiers` has zero readers, and the verified state is stronger than "reserved"

`TKT-229` R9 describes the key as "already reserved with zero readers". Re-verified, and the state is **worse than reserved**: it is a **writable, allowlisted key with no consumer**. It is in the `org_booking_policies` writable set (`apps/core/internal/bookingconfig/allowlist.go:38`), it is named in the S3 surface comment (`apps/core/internal/bookingconfig/config.go:63`), and `rg -n 'reminder_tiers' --glob '*.go' apps/core` returns **only those two lines plus two test fixtures** — nothing reads the value. So a tenant admin can today write a `reminder_tiers` value that is accepted (200), persisted, and then **silently ignored by every reminder path**.

**Owner assignment (values remain out of scope, per `TKT-144:34` and `TKT-151:27`):**

| | |
| --- | --- |
| **DRI (owns the vocabulary and the values)** | `product` — the tiers a vertical needs is a product judgement, and ADR-007 §8.4's tier table (`ADR-007:721-737`) is a proposal, not a decision |
| **Acceptor** | `architect` (structure and its relation to D1's identity and D4's level-triggering) |
| **Implementer** | `backend-lead` |
| **Evidence required before the vocabulary is pinned** | at least one vertical's actual reminder needs, and the reconciliation query's read of the key (D4) — not a guess |
| **Rule** | the key's meaning is derived from what the reminder *is*, never the reverse; a value shape is accepted only once D4's reconciliation query can consume it, because a shape nothing consumes is exactly today's defect |

#### R10 — `public.pending_admin_invites` has no consumed-state columns

`apps/core/migrations/000026_pending_admin_invites.up.sql:49-50`: "NO `accepted_at` / `accepted_by`: the row is DESTROYED at accept, so there is no consumed-state column to keep in sync." A notification about such an invite therefore has **no durable anchor row** to de-duplicate against, and none to reconcile against.

**Ruling.** A notice about a platform-global, pre-identity invite is **out of ADR-030's scope**, and it is the one case that **cannot** use D4's level-triggering: there is no row to re-derive it from, because the row is destroyed on accept. It is therefore a one-shot at issuance and must carry its **own** durable dispatch row — which is D1's attempt record doing the job the anchor row cannot.

**Owner:** the invite lane that owns `pending_admin_invites` (not this ADR's), with `architect` consulted on the dispatch-row shape because D1's identity tuple is what it must use. **Trigger for revisiting:** if Q2 promotes in-app and a notice must survive the invite's destruction, the notice store's anchor has to change — a larger question than this ADR answers.

#### Remaining deferrals, with owners

| # | Deferred | Owner | Trigger / note |
| --- | --- | --- | --- |
| R2 | The six audit-matrix gaps (`HELD → CANCELLED`, system `PENDING → CANCELLED`; `audit_seam.go:66-77`) | `backend-lead` + `architect` (matrix/ADR lane) | **Not deferred by this ADR — designed around.** D1 keys notifications off `BookingEvent`, so the gap cannot cause a missed notice. Closing the *audit* gap is separate work this ADR does not own |
| R3 | The `public.invitations` vs `tenant_template.invitations` convergence | `database-lead` | D8 applies its own rule to notice state and takes no position on theirs |
| R4 | An index on `bookings` to make D4's reconciliation query cheap | `database-lead` | Already recorded as an open residual in `ADR-028` D8; this ADR makes it load-bearing for notifications |
| R5 | Tracking `docs/research/compliance-readiness.md` (or re-citing its consent content) | `PM` | Same debt `ADR-001:206` names; D10 does not depend on it |
| R7 | Retention values for the `notify.` stream | `devops-lead` | Configuration, not architecture; it must exceed the longest retry horizon and D4 makes a purge a latency event |
| R8 | `apps/signal` declares `async-nats = { version = "0.50.0", features = ["jetstream"] }` (`apps/signal/Cargo.toml:36`) and never imports it | `devops-lead` + `security` | Recorded so no one assumes a Rust-side consumer exists. If a later slice wires the Rust runtime to the bus it becomes a second publisher with no contract to conform to — it must conform to D7's root, not invent one |
| — | An outbox row for `BookingEvent` in the booking transaction | `backend-lead` | D7 names the bounded window; closing it is ADR-009's pattern applied to the saga |
| — | The `EmailSender` widening + the test that enumerates every decrypt site and fails on a third | `backend-lead` | Named in Consequences; it is the mechanical check on D3's "one boundary" claim |
| — | `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` landing | `backend-lead` | **A precondition, not a nice-to-have**: until it exists and defaults off, the notification path is not permitted to decrypt (Consequences, Negative) |
| — | MVP channel-set membership (Q2) | `product` | One-line amendment to D2's table; no D-ruling changes either way |
| — | Whether transactional notices are suppressible by preference | `product` | D10 declines to decide; a suppressed cancellation notice is a support incident, not a privacy win |
| — | `TKT-144` / `TKT-151` / `TKT-155d` re-cut or close | `backend-lead` / `frontend-dev` | **Not this ticket's** (`TKT-229` Out of scope). Recorded as handoffs below |

#### Recorded relationship to the three `draft` tickets — handoffs, not edits

| Ticket | Owner | Status | Relationship to ADR-030 |
| --- | --- | --- | --- |
| `TKT-144-booking-notification-channel.md` | `backend-lead` | `draft`, not modified by this slice | **Amended by reference.** Its transport pin (`:28`), template allowlist (`:29`), per-tenant sender identity (`:30`), fail-closed semantics (`:31`), and its fail-open rejection (`:48`) are all adopted into D5/D6 unchanged and are now backed by an accepted-or-at-least-reviewed ADR. It gains D1's widened-port obligation and D3's kill switch. **Handoff: `backend-lead` re-cuts it against ADR-030 once the ADR is `reviewed`.** |
| `TKT-151-notification-transport-build.md` | `backend-lead` | `draft`, not modified by this slice | **Amended by reference.** Its send-time allowlist refusal (`:23`) becomes D5's terminal class and D6's refusal rule. It gains the widened `EmailSender` implementation, the unlinkability tests, and the decrypt-site enumeration test. **Handoff: `backend-lead` re-cuts it against ADR-030.** |
| `TKT-155d-notifications-e2e.md` | `frontend-dev` | `draft`, not modified by this slice | **Named, and its server half is now specified rather than unowned.** Its channel-bound rendering (`:26`) and per-tenant sender display (`:51`) are satisfied by D2's per-channel contract; its read/unread states (`:26`) and live-region (`:61`) depend on the in-app channel, which D2 defers — so its ACs stay unimplementable until Q2 is answered, and **nothing about its a11y AC requires a realtime plane** (R1). **Handoff: `frontend-dev` + `product`** — the ACs stay as written; they become buildable when Q2 is ruled. |

## Consequences

**Positive**

- The P1 contradiction is closed with a supersession that names the stale line, and the supersession is narrow: booking-saga lifecycle timers are untouched, so no landed code is invalidated ([D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers)).
- The channel mechanism is channel-agnostic, so the Q2 product answer changes scope and nothing else.
- The design keys off `BookingEvent`, so it cannot miss a paid cancellation (D1), and it is **level-triggered**, so a lost timer or a purged message degrades to *late*, never to *absent* (D4).
- The PII boundary stays exactly one boundary with its own kill switch, and the blast radius of each rollback is separable (D3).
- Every non-delivered notice is countable and alertable, and the landed silent-sender posture is ruled out rather than inherited (D5).
- The P4 collision is resolved **without** widening the decrypt surface: one boundary, one function, an opaque handle instead of an address, and a switch an incident responder can pull on the notification path alone (D3).
- Reminder correctness does not depend on the bus being reliable. A lost timer or a purged message becomes *late*, not *absent* (D4), which is why the P1 ruling is cheap and reversible.

**Negative / accepted cost**

- Two durable records and a widened `EmailSender` interface land before any mail is sent. The widening is a breaking change to both implementors (`journey/email.go:68,83`) and to the one call site (`journey/service.go:767`) — owned by the build ticket, named here so it is not discovered late.
- Level-triggered reconciliation adds a periodic query over due reminders, against the missing `bookings` index already recorded in `ADR-028` D8's residual ("no provider-leading index"; `apps/core/internal/models/tenant.go:59-75` declares no index on `Booking`). Accepted: the query is bounded by the tenant's own CONFIRMED bookings, and it is the price of not depending on the bus for correctness.
- D8's isolation rule means any notice state is a `TenantModels()` member, which excludes the `public.*` + RLS route some readers will expect from the two existing invitation tables. Justified per-channel in [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls) and recorded as a disagreement the ADR does not settle repo-wide.
- Deferring in-app leaves `TKT-155d`'s display ACs unimplementable until Q2 is answered. That is the deferral's honest cost and it is recorded rather than absorbed.
- **The notification path must ship its own kill switch before it ships.** Until `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` exists and defaults off in prod, D3's boundary is a code convention rather than an operable control, and the honest reading is that the notification worker is **not yet permitted to decrypt**. Recorded as a precondition on the build ticket, not a nice-to-have.
- **A second email capability now exists alongside the invitation one.** Today there is exactly one `Send` call site and no second SMTP client; D3 requires a second decrypt site. Both are behind the same L3 key, but "one decrypt boundary" is a claim a reviewer must be able to check by grep, and after the build it is a claim about two code paths — so the build ticket owes a test that enumerates them and fails if a third appears.
- **Failure semantics change the shape of every downstream question.** A durable `FAILED_TERMINAL` row is a new artifact an operator must be able to replay from and a support surface `TKT-155d`'s display contract does not yet model. Accepted: it is the price of D5, and it is the first thing the build ticket's admin surface should cover.
- **A `notify.` root means a new subject namespace, so every bus-scoped grant, ACL, and dashboard that currently assumes `audit.>` is the whole bus must be revisited.** This is `devops-lead` work the ADR creates and names rather than hides — the root is the point (D7's rejected-alternatives table is the reasoning for why sharing the root was not cheaper).
- **D8's rule forecloses `public.*` + RLS for notice state**, which is the shape a reader arriving from `public.invitations` will expect. That friction is the ruling working as intended — one isolation mechanism, test-enforced — and the two-invitation-table convergence it implies is handed to `database-lead` rather than absorbed here.

## Appendix A — alternatives rejected, indexed by ruling

Every ruling carries its own rejected-alternatives table inline at the point of the decision, because a rejected alternative separated from its ruling is a rejected alternative nobody re-reads. This appendix is the index and the cross-cutting set.

| Ruling | Alternatives rejected, summarised | Where the full table is |
| --- | --- | --- |
| **D1** domain model | state-less bus consumer · audit-keyed · inbox-from-day-one · email-keyed | [D1](#d1--what-a-notification-is) |
| **D2** channel set | the union of all six · email-only as final · unstated · generic `channel` string + JSON blob | [D2](#d2--the-channel-set) |
| **D2 / Q2** MVP membership | invent the answer · leave the table undecided · ask the user inside the ticket | [D2](#d2--the-channel-set) |
| **D3** PII boundary (Q1) | no second boundary at all · decrypt in the saga / widen `BookingEvent` · broad decrypt into the notice record · inherit the SMTP switch · decrypt once and pass the address up | [D3](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1) |
| **D3** recipient identity | global `sub` · email-derived anchor · notice carries a token · `sub` with no tenant | [D3](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1) |
| **D4** timer home | Temporal for everything · JetStream read literally · defer until a worker exists · saga child workflow · in-process ticker · "store the instant and read it" (that **is** level-triggering) | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers) |
| **D5** failure semantics | ADR-007 fail-open · saga posture unchanged · stderr-only · `SilentEmailSender` as prod default · fail closed at the domain · retry everything · queue indefinitely | [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) |
| **D5** terminal classes | retry mis-delivery · fail-open template fallback | [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) |
| **D6** templates | inline ternary · client-side rendering · per-tenant authorable templates · one generic slot-mapped template · default-template fallback | [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary) |
| **D7** transport | `audit.` on `AUDIT` · `audit.<tenant>.` · no bus, direct send · Temporal transport · at-most-once · reuse `AUDIT` with tuned retention | [D7](#d7--transport-a-notify-root-and-its-own-stream-never-audit) |
| **D8** tenant isolation | `public.*` + RLS · platform-global + `tenant_id` · tenant-scoped plus RLS · reuse `public.invitations` · per-notification schema · `(tenant, email)` key | [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls) |
| **D8** the two invitation tables | rule `public.invitations` must migrate · rule RLS is the general strategy · leave it silent | [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls) |
| **D9** observability | logs only · alert on every attempt · no reconcile-gap counter · `EventPending` as the signal · fine-grained metric labels | [D9](#d9--observability-and-the-no-silent-loss-rule) |
| **D10** consent/basis | consent-gate everything · consent-gate nothing · lean on the untracked compliance document · boolean on the user row · per-tenant default-on | [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only) |

### Cross-cutting alternatives — the ones that would have avoided writing this ADR

| Alternative | Why rejected |
| --- | --- |
| Amend ADR-007 §3.5 in place and leave the timer contradiction to TKT-188 | ADR-007's body is byte-frozen and cited by line from five places; editing it breaks every one of those citations. The append-only amendment method is the repo's recorded precedent (`docs/adr/README.md:52,54`). |
| Ship email first and design the notification subsystem after something breaks | No live consumer and no live sender path exist, so nothing is "broken" — but the P4 decrypt question would then be decided by whichever component happened to be written first, which is the inversion `TKT-229`'s third decision-log row exists to prevent. |
| Key notifications off the audit pipeline to reuse ADR-009 + ADR-024 | Ruled out on evidence: two of six emission sites emit no audit record (`audit_seam.go:66-77`). |
| Treat the P4 question as an implementation detail of TKT-151 | It is a security-posture decision with tenant-isolation and unlinkability consequences — the class ADR-024/ADR-025 exist to govern. Deferring it makes the code the de-facto decision. |
| One ADR per channel, so each can be accepted independently | Rejected after weighing it: it re-creates the P3 ambiguity (a reader of one channel ADR cannot see the identity, isolation, or boundary rules the others depend on), and it multiplies the supersession surface across byte-frozen ADRs. The channel mechanism here is stated per-channel precisely so a channel ADR can be cut later without re-opening D1, D3, D5, D6, D7, D8, or D9. |
| Make this a `docs/architecture/` document instead of an ADR | An architecture doc "authorize[s] nothing by existing" (`docs/adr/README.md:15`) and carries no acceptance gate. P1 is a contradiction between two `accepted` ADRs; only an ADR can amend one, by reference. |

## Supersedes and Amends

Append-only and by reference. **Neither `docs/adr/ADR-007-booking-scheduling-engine.md` nor `docs/adr/ADR-002-temporal-workflows.md` is edited**; both are byte-frozen and cited by line across the corpus (`TKT-188b:93`, `TKT-142`, `TKT-143`, `docs/architecture/crypto-layers.md:345`, `docs/architecture/rating-and-reviews.md:79,111`). A reader of a stale line discovers the supersession through three paths: this section, the note appended to `docs/adr/README.md`, and the index row's status.

### Supersedes — `ADR-007:405-407`

| Stale line | Stale because | Replaced by |
| --- | --- | --- |
| `ADR-007:405` — "Reminders are scheduled as separate workflow runs triggered by Temporal timers." | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers) rules the reminder timer home to NATS JetStream | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers)'s class test + JetStream delayed delivery |
| `ADR-007:407` — "**Workflow ID:** `{tenant_id}:booking:remind:{booking_id}:{reminder_type}`" | Superseded, **and** internally inconsistent with its own appendix: `ADR-007:812` requires "the opaque `tid`, never the tenant slug", so `{tenant_id}` in a workflow-ID key is already the slug ADR-007's A6 forbids | reminder identity `(TenantScope, booking_id, template_id)` resolved inside the tenant scope; no workflow ID, no slug, no PII in any key |
| `ADR-007:412-435` — the whole §3.5 sketch | Its body construction ([D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary)) is an inline ternary (`:428`) and its failure path is `log.Error` → `return nil` (`:430-435`), i.e. fail-open | [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) + [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary) |

The Go sketch in `ADR-007:412-435` stays in the file as the historical record of what was believed on 2026-09-xx; it authorizes nothing after this ADR reaches `reviewed`.

### Amends — `ADR-002:22`

| Line | Disposition | Why |
| --- | --- | --- |
| `ADR-002:22` "Lightweight delayed actions (**reminder pings**, slot-hold expiry, retry backoff) use NATS JetStream — Temporal is not used for these" | **UPHELD for reminder pings.** This ADR adopts it rather than superseding it | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers) finds this the correct rule on the merits; the cheaper fact that ADR-002 got it right does not enter the argument |
| the same line's **`slot-hold expiry`** example | **ANNOTATED as stale — by landed code, not by this ADR.** `TKT-188b:93` built Timer-A and Timer-B on Temporal's in-process test environment, conditioned on "the Temporal-vs-NATS timer-home ruling is outstanding … §3's design (Temporal) governs **until an architect rules**" | Timer-A/Timer-B fire **transitions with money** (`HELD → EXPIRED` refunds via the payment port; `cancel.go:285-298` shares that idempotency key), so [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers)'s class test puts them in Temporal. This ADR **declines to overturn landed, tested code** for a rule with no security or correctness gain, and records the residual disagreement instead |
| the same line's `retry backoff` example | **READ, not superseded** — read as backoff *inside* a saga step, where Temporal's SDK retry is native. Backoff outside a saga is unclassified and remains open | avoids superseding more of an accepted line than the evidence requires |

### Does not touch

`ADR-007 §4` and its 2026-10-04 amendment (single-winner slot booking, `ADR-007:831`); ADR-007's §8.4 tiered-reminder **values** (`ADR-007:721-737`, out of scope per `TKT-144:34` and `TKT-151:27`); ADR-009's outbox **tables** (this ADR reuses the *pattern*, per `TKT-229`'s own constraint); `docs/architecture/*`, which "authorize nothing by existing" (`docs/adr/README.md:15`).

## Reviewers summoned by these tags

`docs/adr/README.md:10` routes `security`/`crypto` to `security`, structural decisions to `architect`, and a domain's own decisions to that domain's lead. This ADR's tags are `architecture`, `security`, `backend`, which summons:

- **`security`** — required. Owns the interrogation of [D3](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1) (Q1), [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls), [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only), and the log/trace hygiene in [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary). Verdict recorded as `security: ACCEPT (YYYY-MM-DD)`.
- **`backend-lead`** — required. Owns buildability against the live surface: the six emission sites, the widened `EmailSender`, the two-invitation-table disagreement, [D7](#d7--transport-a-notify-root-and-its-own-stream-never-audit)'s stream, and the fact that **no consumer is deployed anywhere**. Verdict recorded as `backend-lead: ACCEPT (YYYY-MM-DD)`.
- **`architect`** (this author) — structural review performed by the author per explicit user ruling recorded in `ADR-028:3`, so the author is **not** the sole reviewer of this ADR.

No agent sets `accepted` (`docs/adr/README.md:13`); the user does, out of band.

## Evidence and references

Every load-bearing claim in this ADR resolves to a `path:line` or an accepted-ADR line. The load-bearing set:

**Notification source of truth and its emissions**

| Claim | Citation |
| --- | --- |
| `BookingEvent` carries no PII by design | `apps/core/internal/booking/saga.go:524-529` |
| `TenantScope` must be applied by consumers | `apps/core/internal/booking/saga.go:537-539` |
| `EventID` is the consumer's dedup key; delivery is at-least-once | `apps/core/internal/booking/saga.go:531-535` |
| The sink is a port; notification fan-out is TKT-144/TKT-151 and owned by neither | `apps/core/internal/booking/saga.go:553-560` |
| Sink errors are alerted and swallowed, and nil is survivable | `apps/core/internal/booking/saga.go:1189-1199` (`event-sink-unavailable` `:1191`, `event-sink-failed` `:1195`) |
| `cancelFromHeld` is `HELD → CANCELLED`, refunds, and emits with no audit row | `apps/core/internal/booking/cancel.go:285-298` |
| The two unmapped audit edges are named in the code itself | `apps/core/internal/booking/audit_seam.go:66-77` |
| `confirm` explicitly defers the reminders to TKT-144/TKT-151 | `apps/core/internal/booking/service.go:643-646` |
| No consumer is deployed anywhere | `apps/core/internal/booking/timer_test.go:113,117`; `apps/core/internal/booking/workflow.go:76-78` (doc comment) |

**PII boundary and recipient identity**

| Claim | Citation |
| --- | --- |
| Decrypt at the SMTP boundary only; never cached or logged | `apps/core/internal/journey/service.go:129-130` |
| The one landed `Send` call site and its fail-closed decrypt dance | `apps/core/internal/journey/service.go:767` (body `:746-750`, stderr-only failure `:768`) |
| `SilentEmailSender.Send` returns nil unconditionally | `apps/core/internal/journey/email.go:83` |
| The prod profile selects the silent sender | `apps/core/internal/journey/email.go:92` |
| `EmailSender`'s four-positional-string shape | `apps/core/internal/journey/email.go:53-54`; its two implementors at `:68,83` |
| The SMTP decrypt kill switch and its documented blast radius | `docs/architecture/prod-hardening-full-stack.md:361-362` |
| The fail-closed reasoning over skip and over `inv.Email` fallback | `docs/architecture/prod-hardening-full-stack.md:271-273` |
| `kid` + scope labels only; never plaintext PII in logs/metrics/traces | `docs/architecture/signup-fields.md:147` |
| `sub` is stable and never reassigned or recycled | `docs/adr/ADR-017-auth-constructions.md:49,69` |
| Email-link reset is rejected as account-takeover-by-email | `docs/adr/ADR-017-auth-constructions.md:64` |
| Invitations are a separately settled tenant-bound class | `docs/adr/ADR-025-tenant-isolated-identity.md:69` |
| No plaintext/AAD PII in envelope headers | `docs/adr/ADR-001-e2ee-key-hierarchy.md:133,167` |
| Session metadata is outside E2EE — the server sees it | `docs/adr/ADR-001-e2ee-key-hierarchy.md:20` |

**Timer home**

| Claim | Citation |
| --- | --- |
| Lightweight delayed actions (reminder pings, …) use JetStream | `docs/adr/ADR-002-temporal-workflows.md:22` |
| Temporal is reserved for saga-with-compensation | `docs/adr/ADR-002-temporal-workflows.md:18` |
| Histories must never contain plaintext PII or session content | `docs/adr/ADR-002-temporal-workflows.md:26` |
| Only opaque envelopes in workflow arguments/results | `docs/adr/ADR-002-temporal-workflows.md:30` |
| Reminders as Temporal timer workflow runs — the superseded line | `docs/adr/ADR-007-booking-scheduling-engine.md:405` |
| The superseded workflow-ID key, and its slug/`tid` inconsistency | `docs/adr/ADR-007-booking-scheduling-engine.md:407` vs `:812` |
| Human-readable keys embedding emails/user-ids are rejected | `docs/adr/ADR-007-booking-scheduling-engine.md:813` |
| ADR-007 records the timer-home conflict as unruled | `docs/adr/ADR-007-booking-scheduling-engine.md:825` |
| Build lanes are blocked on the ruling | `docs/tickets/TKT-188-booking-crud-saga.md:40`; `docs/tickets/TKT-155d-notifications-e2e.md:74` |
| TKT-188b's landed Temporal timers, conditioned on the ruling | `docs/tickets/TKT-188b-creation-saga-timers.md:93` |

**Transport, tenant isolation, consent**

| Claim | Citation |
| --- | --- |
| `AUDIT` stream config: 7d `MaxAge`, 5GB, `DiscardOld`, 2m dedup, `audit.>` | `apps/core/internal/audit/relay/stream.go:11,15,23-38` |
| `audit.` and `audit.platform.` are the only subject roots | `apps/core/internal/audit/relay/nats.go:95,102` |
| NATS carries events and signals, not domain data | `docs/architecture/architecture.md:130` |
| Tenant isolation is by schema, not a `tenant_id` column | `apps/core/internal/models/doc.go:5-9` |
| `SchemaName` composes `tenant_{tid}` | `apps/core/internal/models/tenant.go:244-249` |
| Tenant-scoped tables must not carry `tenant_id` (enforced by test) | `apps/core/internal/models/models_test.go:69-71` |
| `public.invitations` is column-scoped, retrofitted with RLS | `apps/core/migrations/000003_rbac_membership.up.sql:275`; `apps/core/migrations/000011_rls_enforcement.up.sql:94-95` |
| `tenant_template.invitations` is schema-scoped with **no** policy by design | `apps/core/migrations/000025_tenant_identity.up.sql:15-16,117` |
| Nothing populates the tenant invitations table yet | `apps/core/internal/models/tenant_identity.go:166` |
| `email_lookup` collided once and was re-shaped | `apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:1-21` |
| `pending_admin_invites` is destroyed at accept — no consumed-state columns | `apps/core/migrations/000026_pending_admin_invites.up.sql:49-50` |
| L2 operational PII is stored by necessity, **not by opt-in** | `docs/architecture/tenancy-data.md:89` |
| Precedent: an opinion record is "stored by necessity and not by opt-in" | `docs/architecture/rating-and-reviews.md:273` |
| Basis attaches to the processing, not the readability | `docs/architecture/content-moderation.md:983` |
| The channel restraint this ADR follows | `docs/architecture/chat-messaging.md:181`; `docs/architecture/mfa.md:49-50` |
| ADR-022 is `draft`, so the realtime plane is not a dependency | `docs/adr/README.md:42`; `docs/architecture/webrtc-sfu.md:134-137` |

**Governance**

| Claim | Citation |
| --- | --- |
| `accepted` is user-only; no agent may set it | `docs/adr/README.md:13` |
| Architecture docs authorize nothing by existing | `docs/adr/README.md:15` |
| The review loop and who reviews which tag | `docs/adr/README.md:10` |
| The append-only amendment precedent for ADR-007 and ADR-023 | `docs/adr/README.md:52,54` |
| Hand-written dev SQL is forbidden; Go-first + `migrate diff` | `docs/architecture/migration-policy.md:9,24` |
| TKT-155d disclaims the server half it presupposes | `docs/tickets/TKT-155d-notifications-e2e.md:26,33,51,61` |
| TKT-144's fail-closed ruling and its reasoning | `docs/tickets/TKT-144-booking-notification-channel.md:29,31,48` |
| TKT-151's send-time allowlist refusal | `docs/tickets/TKT-151-notification-transport-build.md:23` |
| ADR-030 is the next free ADR number | `docs/adr/README.md:21-49` (`001`–`029` taken) |

**Evidence-status disclosure — one cited source is untracked.** `docs/research/compliance-readiness.md` exists in this working tree but is **not committed**: `git ls-files --error-unmatch docs/research/compliance-readiness.md` → "did not match any file(s) known to git", and `git ls-files docs/research/` returns only `session-durations.md`. `ADR-001:206` already records the same three-file disclosure, including this one. [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only) therefore rests its binding rule on **tracked** sources (`tenancy-data.md:89`, `rating-and-reviews.md:273`, `content-moderation.md:983`) and does not rest any ruling on the untracked document's claims. **Owed:** track it, or re-cite its consent content from a tracked home. Owner: PM — the same debt `ADR-001:206` names.