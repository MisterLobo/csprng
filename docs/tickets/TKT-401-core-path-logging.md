<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-401 — Root-cause logging on Core's critical, hot and expected-to-fail paths

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, security, dx
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-24
- **Linked sessions:** `docs/sessions/2026-11-24.md` (Supervisor owns that section; this ticket-doc cut does not edit it)

## Goal

A live failure on any classified Core request path is diagnosable from logs alone: every terminal exit of every in-scope handler emits one structured record carrying a stable reason code, a closed cause class naming the failing predicate, and safe context — while every wire envelope, status code, fail-closed refusal and byte on the wire stays identical to today. The classification is explicit on the record (critical / hot / expected-to-fail), so a missed path is a review-blocking finding rather than an unbounded "we logged everything" claim.

## Requirements

- **R1 — Classified-set coverage.** The implementer enumerates every registered gRPC handler under `apps/core/internal/server` **plus** the pinned Core-side payment support paths named in `## Implementation details`, records an in-scope/excluded classification with a one-line reason for each against the rule "critical user journey OR hot read path OR expected failure/denial branch", and proves every in-scope path has exit logging at its handler or verified boundary exit. The pinned minimum classified set is the 51 tokens in `## Implementation details`; a missed qualifying path is a review-blocking finding. Supersedes: none
- **R2 — Root-cause detail at every terminal exit.** Every terminal exit (success, validation failure, denial, not-found/conflict, backend outage) of an in-scope handler emits exactly one structured log line with a `reason_code` from the closed six-code vocabulary, a `cause_class` naming the failing predicate, and safe context (`rpc`, gRPC status or error class, role name, fingerprint only where identity is needed). Logging sits at the handler exit, not scattered through domain code; the one explicit exception is the 15 named Core-side payment boundary exits, which are handler-equivalent exits and emit at their own boundary. Supersedes: none
- **R3 — No sensitive value in logs.** No log record may contain a raw bearer/JWT/token, email, display name, consumer/provider/user/tenant UUID or ID, Stripe reference/client secret/payment-method reference, idempotency key, SQL text or raw external error prose. Identity, where needed, is carried only as `authz.TokenFingerprint`-class output; cause class is a closed token. Supersedes: none
- **R4 — Wire and behavior byte-identity.** All gRPC statuses, refusal messages, response bodies, HTTP mappings and fail-closed gates remain byte-identical; no new wire field, no new status class, no existence oracle and no behavior change on any path. Supersedes: none
- **R5 — Hermetic proof with disclosed env baselines.** New fixtures run with no database, no service and no credentials through the package's nil-safe `*zap.Logger` seam (no env var gates the logger); the full `go test ./internal/server` run is disclosed against the pinned four-test pre-existing baseline and adds no new failure. Supersedes: none
- **R6 — Toolchain clean for touched paths.** `cd apps/core && go build ./... && go vet ./...` exit 0; `gofmt -l` over touched `.go` files prints nothing; `bash scripts/gate-go-deprecated.sh` reports `NEW=0`. Supersedes: none
- **R7 — Documentation integrity.** `node scripts/gate-doc-integrity.mjs` exits 0 with `REGRESSION=0`; appended history is never rewritten. Supersedes: none
- **R8 — Mandatory A-floor code review.** A non-author team lead grades the delivered code on the seven criteria, `A` minimum, and files the grade with per-criterion evidence in `## Audit`; this ticket touches auth/PII-adjacent paths and exceeds the 5-line bugfix exemption, so the narrow path is not available. Supersedes: none
- **R9 — No substrate change.** No schema, Bun model, migration, `.proto`, generated wire stub, gateway/web binary or new environment variable; no service restart or live-venue mutation by any lane. Supersedes: none

## Background / context

The user ruled on 2026-11-24: "must log the root cause"; "logging should be in every path of the server so debugging and troubleshooting is easier"; "all paths in core need to be logged"; "no this is new ticket". Two narrower amendments to that ruling bind this ticket: (1) full-server logging was rejected as too broad — only **critical, hot and expected-to-fail** paths are in scope; (2) **onboarding and discovery paths** were added explicitly because they are on the live user journey and are hot or failure-prone.

Live reproduction (2026-11-24): `POST /api/v1/bookings/<id>/payment/setup-intent` returned 403 `{"code":"payment_unavailable","message":"Payment is not available for this booking"}`. The gateway catch at `apps/gateway/src/booking/booking-payment.controller.ts:98-101` discards the gRPC error, and Core's `consumerCaller` at `apps/core/internal/server/consumer_payment_grpc.go:125-165` collapses eight distinct refusal predicates into one `errConsumerPaymentClaim` (`consumer_payment_grpc.go:42`) with no log. The root cause of the live 403 was not determinable from responses or logs. The earlier attempt at this ticket was aborted before any commit: no TKT-401 file, README row, commit or logging code exists from that work (verified at cut: `git log --all --grep='TKT-401'` empty; no `docs/tickets/TKT-401*` before this cut).

Relevant landed seams, which this ticket **reuses and does not reinvent**: package logger `var log *zap.Logger` at `apps/core/internal/server/server.go:72`; nil-safe warn helper `authLogWarn` at `apps/core/internal/server/handlers.go:268`; nil-safe fallback idiom at `apps/core/internal/server/passport_grpc.go:58-62` and `apps/core/internal/server/recovery.go:31-35`; fingerprint primitive `authz.TokenFingerprint` at `apps/core/internal/authz/mint.go:975`; the existing closed booking cause taxonomy at `apps/core/internal/server/booking_failure_log.go` (landed under [TKT-394](TKT-394-booking-read-identity-tenant-uuid.md) — pre-existing history, not part of the aborted work). The gateway catch and the generic refusal are deliberately byte-frozen here.

Explicitly **not** this ticket: [TKT-396](TKT-396-auto-release-enrollment-user-id.md) (auto-release identity convergence) and [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) and its lettered children (duplicate tenant user rows). Those tickets own their defects and close bars; this ticket only makes their live failure paths diagnosable and touches none of their code.

## Scope

- **In scope** — every terminal exit of the classified set below (51 pinned minimum tokens), grouped by journey:
  - **Consumer payment (live repro):** `consumerpayment.CreatePaymentSetupIntent`, `consumerpayment.SavePaymentMethod`.
  - **Booking and bookings paths (user addition):** the full registered `BookingJourneyService` set — `booking.CreateBooking`, `booking.GetBooking`, `booking.ListBookings`, `booking.ConfirmBooking`, `booking.RejectBooking`, `booking.CancelBooking`, `booking.ApplyPaymentSignal`. Verified against HEAD (`proto/csprng/booking/v1/booking.proto:220-246`, `booking_grpc.go:129/252/357/641/674/707/740`, `RegisterBookingJourneyServiceServer` at `server.go:1841`): these seven are the only registered booking-named gRPC handlers — there is **no** options/slot/hold/release/cancel-by-id/list-variant RPC at this HEAD, so none is invented. Booking-adjacent reads `availability.QuerySlots` and `provider.ListAvailability` are pinned in the Discovery group and remain shared cross-journey pins.
  - **Payments paths (user addition):** beyond the two consumer-payment RPCs above, the platform/first-admin payment RPCs `tenant.CreatePaymentSetupIntent` (`journey_grpc.go:984`), `tenant.SavePaymentMethod` (`journey_grpc.go:1005`), `tenant.UpdateCustomerDetails` (`journey_grpc.go:1028`), and webhook ingress `webhook.HandleStripeWebhookIngress` (`webhooks_grpc.go:32`); plus Core-side payment support paths at their verified boundary exits — platform Stripe wiring/credentialing `stripe.WireStripe` (`stripe_wiring.go:140`) and `payments.GetOrCreateCustomer`/`payments.CreateSetupIntent` (`credentialing_port.go:245/321`); subscription/plan-confirm `payments.CreateSubscription`/`payments.UpdateSubscriptionPlan` (`subscription_port.go:385/508`) and `journey.ConfirmPlan` (`plan_confirm_saas.go:84`); payment signal/application `journey.ApplyPaymentCapturedStatus` (`payment_capture_finalize.go:44`) and `booking.ApplyPaymentFailure` (`booking/payment.go:496`); refund bridge/ingress `stripe.StripeRefundBridge` (`stripe_wiring.go:299`) and `payments.RefundPayment` (`stripe_adapter.go:329`); webhook event ingress `payments.IngestWebhook` (`stripe_adapter.go:430`). Gateway/web payment surfaces stay out of scope; every payment log record carries only reason codes, closed error classes and fingerprints — never Stripe refs, client secrets, pm refs, idempotency keys, amounts or PII.
  - **Enrollment / verifier read:** `opaque.GetRecord`, `opaque.PutRecord`, `auth.ReadCallerIdentity`.
  - **Login / assertion / mint:** `auth.ExchangeAssertion`, `auth.IssueSessionTicket`.
  - **Tenant resolution / default slug:** `tenant.GetTenant`, `tenant.GetStatus`, `tenant.SlugAvailable` (slug conflict is an expected outcome); the default-slug decision itself lives in `apps/core/internal/server/enrollment_wiring.go:66-126` and is observed at its handler exits, not modified.
  - **Onboarding (user addition):** tenant/founder onboarding and invite acceptance — `tenant.CreateTenant`, `tenant.PatchTenant`, `tenant.ValidateBootstrap`, `tenant.Complete`, `tenant.Retry`, `tenant.CreateInvitation`, `tenant.AcceptInvitation`, `tenant.DeclineInvitation`, `tenant.ResolvePendingInvite`; provider intake/journey — `provider.SubmitEvidence` (includes the auto-release branch), `provider.GetIntakeRequirements`, `provider.AcceptRedemption`; seed/first-admin where it is user-facing — `auth.MintBootstrapCredential` and `tenant.ValidateBootstrap` are already reached through the live onboarding handlers above and are logged at those exits (no new CLI surface). Justification: these legitimately produce denials, conflicts and invite misses on the live provider/founder journey.
  - **Discovery (user addition):** `search.Search`, `search.Retrieve`, `search.FilterByAvailability`, `provider.GetPublicProviderProfile`, `availability.QuerySlots`, `provider.ListAvailability`, `provider.GetProviderSettings`. Justification: hot read paths backing discovery/ranked listing and the booking page, with expected denial/degradation branches (rate limit, visibility denial, downstream unavailable).
- **Out of scope / non-goals:** quiet/infrastructure-only handlers (`grpc_health_v1`, catalog admin config CRUD, market-wrap storage, passport lifecycle, pending-admin listing, wrapped-key storage, service-identity mint). **Webhook ingress is now IN scope** — `webhook.HandleStripeWebhookIngress` and `payments.IngestWebhook` are pinned in the Payments paths (user addition) group; only unrelated webhook plumbing stays excluded. Domain-internal packages are untouched except a safe error-class constant where a handler needs one and the named Core-side payment boundary exits above; gateway/web/Signal/Rust runtimes; schema, models, migrations, `.proto`, generated stubs, wire formats; credentials/config and env vars; service restarts or live-venue mutation; [TKT-396](TKT-396-auto-release-enrollment-user-id.md) and [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md).

### Scope boundary table — interfaces this ticket consumes

| Interface consumed | This ticket's half | Owning ticket / lane half |
| --- | --- | --- |
| `log *zap.Logger` (`server.go:72`) and `authLogWarn` (`handlers.go:268`) | Call the existing seam at handler exits; add a nil-safe info path for `success`; no logger reconfiguration | Server composition root unchanged; no other lane's log config edited |
| `authz.TokenFingerprint` (`authz/mint.go:975`) | Pass raw subject/bearer straight to the primitive; emit only its output | `authz` implementation untouched |
| gRPC handler registration (`server.go:1362-1862`) | Read it to enumerate; add logging inside existing handler methods | Registration order, service set and proto contracts untouched |
| Gateway HTTP catch (`booking-payment.controller.ts:98-101`) | Nothing — byte-frozen evidence of why Core must log | Gateway lane owns any future error pass-through; no change here |
| `booking_failure_log.go` (TKT-394 landed taxonomy) | Reuse vocabulary style and `cause_class` field convention; no edit to that file | TKT-394 owns that file and its closed taxonomy |
| Core-side payment boundary exits (`stripe_wiring.go:140,299`, `credentialing_port.go:245,321`, `stripe_adapter.go:329,430`, `subscription_port.go:385,508`, `journey/plan_confirm_saas.go:84`, `journey/payment_capture_finalize.go:44`, `booking/payment.go:496`) | Emit one `logCoreExit` record at each named boundary's terminal exit; only reason codes, closed error classes and fingerprints — never Stripe refs, client secrets, pm refs, idempotency keys, amounts or PII | Deeper payment/booking domain internals stay byte-identical; Stripe SDK, subscription logic and ledger code are untouched |
| TKT-396 / TKT-347 code paths | Observe refusals at the handler exit only | Those tickets own the identity convergence and row-duplication fixes |

## Reproduction

**Steps to reproduce**

1. On the live dev venue (2026-11-24), as a consumer whose booking is not in the eligible state (or with a second/B-side role present), `POST /api/v1/bookings/<id>/payment/setup-intent`.
2. Read the HTTP response and the Core logs for that request.

**Expected:** the log states which predicate refused — missing/foreign claim, tenant resolve failure, identity resolve failure, empty consumer id, booking not found, or booking not pending — with a stable reason code and safe context.
**Actual:** HTTP 403 `{"code":"payment_unavailable","message":"Payment is not available for this booking"}`; gateway catch discards the gRPC error; Core emits no log at all for any of the eight collapse points (`consumer_payment_grpc.go:131-168`). Root cause not determinable from response or logs.
**Reproduces on:** live 2026-11-24 evidence; cut HEAD `87e3c2a779b0362c8d3bcab015dcca016e695b1e` (no logging code exists at this HEAD).

**The fix** — not landed at cut; the implementer will: (a) add a closed reason-code/cause-class constant table in `apps/core/internal/server/critical_path_logging.go` and a nil-safe `logCoreExit(ctx, rpc, reason_code, cause_class, fields...)` helper that routes to `authLogWarn` for refusals/outages and to a nil-safe `log.Info` for `success`, using `authz.TokenFingerprint` for any identity context; (b) call it once at each terminal exit of the 51 classified paths — starting with the eight collapse points in `consumerCaller` at `apps/core/internal/server/consumer_payment_grpc.go:125-165`, and at each named Core-side payment boundary exit with reason codes/classes/fingerprints only — without changing the returned error, status or response; (c) add `apps/core/scripts/check-critical-path-logging.sh` with `--enumerate`/`--classify`/`--cover` modes and the hermetic fixtures named in `## Implementation details`. No domain logic, envelope, proto, schema or env var changes. Because the production change is far above 5 lines and touches auth/PII-adjacent paths, the full A-floor review (R8) applies.

## Implementation details

### Reason-code vocabulary (closed — one constant table in `critical_path_logging.go`)

| `reason_code` | Firing predicate / terminal exit | Example `cause_class` tokens |
| --- | --- | --- |
| `validation_failed` | request validation or domain predicate rejection | `invalid_request`, `slot_off_schedule`, `invalid_uuid`, `out_of_window` |
| `auth_claim_denied` | missing/expired bearer, wrong role, audience/channel refusal | `missing_claim`, `role_denied`, `token_invalid`, `membership_denied` |
| `identity_resolution_failed` | tenant/slug/user/provider/consumer resolution failure | `tenant_resolve_failed`, `identity_not_found`, `default_slug_refused` |
| `not_found_conflict` | not-found, duplicate, illegal transition, invite miss | `not_found`, `already_exists`, `illegal_transition`, `invite_missing` |
| `backend_outage` | downstream unavailable, deadline exceeded, store/Stripe/Temporal failure | `grpc_downstream_unavailable`, `store_unavailable`, `stripe_unavailable` |
| `success` | terminal success exit | `ok` |

Log field contract (space-delimited rendering consistent with the pinned `cause_class=` form in [TKT-394](TKT-394-booking-read-identity-tenant-uuid.md)): `rpc`, `reason_code`, `cause_class`, `status` (gRPC code or error class), and — only where identity is needed — `fingerprint` from `authz.TokenFingerprint`; `role` carries a role *name* (e.g. `consumer`), never an ID. Unknown causes map to the closed `other` class; raw error prose is never a field value. Each classified handler emits exactly one record per terminal exit; the same record is emitted in prod and in tests (tests install a `zapcore` observer/core; when `log == nil` the seam is a no-op). **Payment logging exception (user addition):** on every payment path — consumer, platform/first-admin, Stripe wiring/credentialing, subscription/plan-confirm, payment signal/application, refund bridge/ingress and webhook ingress — a record must carry only reason codes, closed error classes and fingerprints; it must **never** include Stripe refs (payment intent, setup intent, customer, subscription or event IDs), client secrets, payment-method (`pm_`) refs, confirmation tokens, idempotency keys, amounts/currency, billing name/email or any other PII. This is enforced by AC3 and A-floor review criterion C.

### Classification (51 pinned minimum tokens — implementer may add, never drop)

Four labeled groups; each table carries its own header/separator. Group names match the Scope headings. Total = 2 + 7 + 27 + 15 = **51**.

#### Payments paths (live repro — already pinned)

| Path token | Class | Why it qualifies |
| --- | --- | --- |
| `consumerpayment.CreatePaymentSetupIntent` | critical + expected-to-fail | live 403 repro; eight collapse points |
| `consumerpayment.SavePaymentMethod` | critical + expected-to-fail | same C-side money path |

#### Booking and bookings paths (user addition)

| Path token | Class | Why it qualifies |
| --- | --- | --- |
| `booking.CreateBooking` | critical + expected-to-fail | saga start, slot/role denials; only registered create handler |
| `booking.GetBooking` | hot + expected-to-fail | booking page read; identity/tenant failures (TKT-394/396/398) |
| `booking.ListBookings` | hot | bookings list page; only registered list variant |
| `booking.ConfirmBooking` | critical + expected-to-fail | illegal transitions, payment signal |
| `booking.RejectBooking` | critical + expected-to-fail | authorization + transition failures |
| `booking.CancelBooking` | critical + expected-to-fail | authorization + transition failures; only registered cancel-by-id handler |
| `booking.ApplyPaymentSignal` | critical + expected-to-fail | saga/Stripe signal outages |

No options/slot/hold/release/cancel-by-id/list-variant booking RPC exists at HEAD beyond these seven (verified against `booking.proto:220-246` and `booking_grpc.go`); none is invented. `availability.QuerySlots` and `provider.ListAvailability` are booking-adjacent but registered under other services and stay pinned in the next group.

#### Other in-scope paths (already pinned — identity, onboarding, discovery)

| Path token | Class | Why it qualifies |
| --- | --- | --- |
| `opaque.GetRecord` | critical + expected-to-fail | verifier/blind-index read; dual-read fallback |
| `opaque.PutRecord` | critical + expected-to-fail | enroll ceremony write; allowlist refusals |
| `auth.ReadCallerIdentity` | hot + expected-to-fail | identity read on every live journey leg |
| `auth.ExchangeAssertion` | critical + expected-to-fail | login/assertion/mint leg |
| `auth.IssueSessionTicket` | critical + expected-to-fail | live session join, standing-check denials |
| `tenant.SlugAvailable` | onboarding + expected-to-fail | slug conflict is an expected outcome |
| `tenant.CreateTenant` | onboarding + expected-to-fail | provisioning/duplicate denials |
| `tenant.GetTenant` | onboarding + hot | tenant resolution read |
| `tenant.PatchTenant` | onboarding + expected-to-fail | config authz refusals |
| `tenant.GetStatus` | onboarding + hot | status polling during provisioning |
| `tenant.ValidateBootstrap` | onboarding + expected-to-fail | first-admin assertion denials |
| `tenant.Complete` | onboarding + expected-to-fail | completion transition conflicts |
| `tenant.Retry` | onboarding + expected-to-fail | replay/idempotency refusals |
| `tenant.CreateInvitation` | onboarding + expected-to-fail | invite issuance authz |
| `tenant.AcceptInvitation` | onboarding + expected-to-fail | invite miss/expiry |
| `tenant.DeclineInvitation` | onboarding + expected-to-fail | invite miss/expiry |
| `tenant.ResolvePendingInvite` | onboarding + expected-to-fail | expired/consumed invite |
| `provider.SubmitEvidence` | onboarding + expected-to-fail | intake validation; auto-release branch |
| `provider.GetIntakeRequirements` | onboarding + hot | wizard read; forced-tenant resolution |
| `provider.AcceptRedemption` | onboarding + expected-to-fail | redemption token miss/replay |
| `search.Search` | discovery + hot | ranked listing; degradation branch |
| `search.Retrieve` | discovery + hot | detail read |
| `search.FilterByAvailability` | discovery + hot | availability filter; downstream hop |
| `provider.GetPublicProviderProfile` | discovery + hot | public provider card read |
| `availability.QuerySlots` | discovery + hot | booking-page slots; rate-limit/outage denials |
| `provider.ListAvailability` | discovery + hot | provider schedule read consumed by booking |
| `provider.GetProviderSettings` | discovery + hot | settings read consumed by booking page |

#### Payments paths (user addition)

| Path token | Class | Why it qualifies |
| --- | --- | --- |
| `tenant.CreatePaymentSetupIntent` | critical + expected-to-fail | platform/first-admin setup intent; idempotency and window denials (`journey_grpc.go:984`) |
| `tenant.SavePaymentMethod` | critical + expected-to-fail | platform PM save; subscription create/swap refusals (`journey_grpc.go:1005`) |
| `tenant.UpdateCustomerDetails` | critical + expected-to-fail | confirmation-token fetch; PII boundary (`journey_grpc.go:1028`) |
| `webhook.HandleStripeWebhookIngress` | critical + expected-to-fail | webhook ingress; signature/whitelist/duplicate refusals (`webhooks_grpc.go:32`) |
| `stripe.WireStripe` | critical + expected-to-fail | platform Stripe wiring/credentialing; unwrapping and account failures (`stripe_wiring.go:140`) |
| `stripe.StripeRefundBridge` | critical + expected-to-fail | refund bridge construction; missing-port failure (`stripe_wiring.go:299`) |
| `payments.GetOrCreateCustomer` | critical + expected-to-fail | platform credentialing customer; Stripe outage (`credentialing_port.go:245`) |
| `payments.CreateSetupIntent` | critical + expected-to-fail | credentialing setup intent; refusal classes (`credentialing_port.go:321`) |
| `payments.RefundPayment` | critical + expected-to-fail | refund execution; mismatch/outage failures (`stripe_adapter.go:329`) |
| `payments.IngestWebhook` | critical + expected-to-fail | webhook event transition; signature/duplicate refusals (`stripe_adapter.go:430`) |
| `payments.CreateSubscription` | critical + expected-to-fail | subscription creation; price/Stripe failures (`subscription_port.go:385`) |
| `payments.UpdateSubscriptionPlan` | critical + expected-to-fail | subscription swap; illegal-transition failures (`subscription_port.go:508`) |
| `journey.ConfirmPlan` | critical + expected-to-fail | plan-confirm; refusal classes (`plan_confirm_saas.go:84`) |
| `journey.ApplyPaymentCapturedStatus` | critical + expected-to-fail | payment signal application; terminal transition failures (`payment_capture_finalize.go:44`) |
| `booking.ApplyPaymentFailure` | critical + expected-to-fail | payment failure application; mismatch/outage failures (`booking/payment.go:496`) |

All 15 payment tokens are logged at their registered handler exit or their named Core-side boundary exit; no deeper domain internals are edited. Every payment record carries only reason codes, closed error classes and fingerprints — never Stripe refs, client secrets, pm refs, idempotency keys, amounts or PII.

`provider.AutoRelease` is a branch inside `provider.SubmitEvidence`, not a separate registered RPC — it is logged at that handler's exit (no domain-package logging). `auth.MintBootstrapCredential` and seed/first-admin are reached through the onboarding exits listed above; no CLI/seed surface is added.

### Enumeration/coverage script contract (implementer creates `apps/core/scripts/check-critical-path-logging.sh`)

- `--enumerate` → stdout: one `service.method` token per line (lowercase service alias, dot, method name), sorted unique, derived from (a) every `Register.*ServiceServer` / `Register.*Server` call in `apps/core/internal/server/server.go` cross-checked against `rpc` declarations in `proto/csprng/**/*.proto` and `apps/core/proto/csprng/booking/v1/consumer_payment.proto`, **plus** (b) the 15 pinned Core-side payment support-path tokens in the Payments paths (user addition) group above, each verified against the named `file:line` symbol in `apps/core/internal/{server,payments,journey,booking}`; no header, no prose, exit 0. Registered-handler tokens and boundary tokens share one namespace and one regex shape.
- `--classify` → stdout: `<service.method> <in-scope|excluded> <lowercase-reason-token>` for **every** enumerated token exactly once; exits 1 on a missing or duplicate token (this is what makes a missed handler fail closed). The 51 pinned tokens above must be `in-scope`.
- `--cover` → stdout: `COVERED <service.method>` for each in-scope token whose handler/boundary file contains a `logCoreExit("<rpc>"` call, else `MISSING <service.method>`; exit 0 if no `MISSING`, exit 1 otherwise. For the 15 payment support-path tokens the check reads the named boundary function's file, not a domain-internal file. Static coverage is the floor; the hermetic fixtures below are the behavioral truth.
- The classification is also recorded in `## Decision log` by addition at implementation time (one dated row naming every excluded handler and its reason), so a reviewer can challenge a silent exclusion.

### Hermetic fixtures (implementer creates `apps/core/internal/server/critical_path_logging_test.go`)

Named top-level tests, no `t.Run` (so `^--- PASS:` line counts stay exact), using the in-repo `zapcore.NewCore` + bytes.Buffer + `log = zap.New(core)` pattern from `apps/core/internal/server/booking_log_identity_test.go:72`:

- `TestCriticalPathPaymentRoleDenialLogsRootCause` — a second/B-side role on `consumerCaller` yields `reason_code=auth_claim_denied`, `cause_class=role_denied`, gRPC `PermissionDenied` unchanged.
- `TestCriticalPathValidationLogsRootCause` — invalid request yields `reason_code=validation_failed` with a closed cause class.
- `TestCriticalPathOutageLogsRootCause` — downstream `Unavailable` yields `reason_code=backend_outage`, `cause_class=grpc_downstream_unavailable`.
- `TestCriticalPathSuccessLogsReasonCode` — successful exit yields exactly one `reason_code=success` record, no denial fields.
- `TestCriticalPathLogsCarryNoSensitiveValues` — drives fake bearers, emails, consumer/provider/card/idempotency values through the payment, booking and discovery fixtures **and the platform Stripe credentialing, subscription, refund-bridge and webhook-ingress boundary fixtures** (fake `pi_`/`pm_`/`ctoken_`/`evt_` refs, `sk_test`/`whsec_` secrets, confirmation tokens, idempotency keys, amounts/currency and billing name/email) and asserts none appears in captured logs; only `fingerprint=` and closed reason/error-class tokens do.
- `TestCriticalPathWireEnvelopeUnchanged` — asserts the payment refusal stays `codes.PermissionDenied` with the unchanged `errConsumerPaymentClaim` message and no new response field.

### Interfaces and boundaries (graded by review)

The ticket consumes only the seams listed in the Scope boundary table. It does **not** modify the gateway, the proto/generated stubs, the composition root's registration list, the logger configuration, `authz`, or the domain error types. Where a handler needs a safe error class, the implementer adds a closed constant in the server package (never raw error prose); if that cannot express a case, the case is escalated in `## Risks / open questions`, not invented.

## Prerequisites

No live infrastructure is required or authorized for this ticket. All new fixtures run hermetically through the nil-safe `log` seam with in-memory fakes; no DSN, credential, service, port-forward, Tilt/K8s context or restart is used. Cut-time env baseline: `CSPRNG_RLS_TEST_DATABASE_URL` is unset and no `CSPRNG_*` variables are set; measured `go build ./...` (exit 0), `go vet ./...` (exit 0) and `bash scripts/gate-go-deprecated.sh` (`NEW=0`, PASS with one pinned baseline hit in untouched `internal/provisional/imports_test.go:24`). Full `go test ./internal/server` baseline at cut HEAD: four pre-existing failures (`TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestComposedSearchWritesAuditRow`, `TestMintReadsResolvedIDMembershipsDigest`, `TestNewJourneyServiceSettleTargetsServiceStore`) — foreign to this ticket, separated in AC5. **Stop line:** if a fixture unexpectedly requires a venue or env var, record the missing path in the ticket and stop; never improvise access, never point at port 5432, never mutate the 15432 scratch venue.

## Plan

1. Cutter: file this ticket, append the README index row, verify number uniqueness and doc integrity, commit the ticket doc only, then STOP before dispatch (Supervisor runs the draft pre-flight).
2. Implementer (after explicit dispatch): enumerate all registered handlers plus the 15 pinned Core-side payment boundary tokens with `--enumerate`, classify every token with `--classify`, record the classification as a dated `## Decision log` row, and add any qualifying path beyond the 51 pinned tokens before writing log calls.
3. Implementer: add the reason-code/cause-class constants and the nil-safe `logCoreExit` helper in `apps/core/internal/server/critical_path_logging.go`, then wire one exit record into each classified handler (starting with `consumer_payment_grpc.go:125-165`), leaving errors, statuses and envelopes byte-identical.
4. Implementer: add the six named hermetic fixtures and the coverage script; run the AC1–AC4 bars locally and paste outputs into `## Verification`.
5. Testing agent: run the full `go test ./internal/server` suite against the disclosed baseline with coverage (`go test ./internal/server -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and paste outputs; QA agent: run static gates and file `## Audit` rows.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed under `Refs: TKT-401`, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-24 | Cut TKT-401 as a new standalone `bugfix` ticket, status `draft`, P2 | The user ruled "no this is new ticket" on 2026-11-24; the earlier attempt left no file, README row or commit (`git log --all --grep='TKT-401'` empty). P2 is the user's explicit level; priority orders selection only and never overrides an AC or a gate. | Folding the work into TKT-396 or TKT-347 (rejected: those tickets own different defects and close bars); reopening the aborted attempt (rejected: no artifact exists). |
| 2026-11-24 | Narrow from all Core handlers to critical / hot / expected-to-fail paths | The user corrected the original "all paths" ruling: "well not all but the critical paths or hot paths or the ones that expected to fail". Targeted observability on failure-prone paths gives the debugging value without the noise and risk of blanket logging; the classification is recorded and a missed qualifying path is review-blocking. | Full-server logging (rejected by the user as too broad); logging inside domain packages (rejected: exits belong at the handler, domain code stays byte-identical). |
| 2026-11-24 | Add onboarding and discovery paths explicitly to the classified set | The user added "include the onboarding and discovery paths". Tenant/founder onboarding, provider intake/auto-release/redemption, enroll/invite and seed/first-admin are on the live journey and legitimately deny; discovery/ranked listing, provider/catalog search/read and availability/schedule reads are hot and have expected degradation branches. Both are named in the 36-token classification with one-line justification each. | Leaving them to a follow-up ticket (rejected: they are live and failure-prone now, and the same logging mechanism covers them); including quiet admin/config CRUD (rejected: not critical, hot or failure-prone). |
| 2026-11-24 | Tags `backend, security, dx` — substitute `dx` for the suggested `observability` | The README shared area vocabulary (`docs/tickets/README.md:5`) lists `architecture, backend, booking, frontend, database, devops, security, crypto, research, process, docs, dx, vision, workflow, design`; `observability` is used in older rows but is **not** in that vocabulary. `dx` is the in-vocabulary tag that captures "debugging and troubleshooting is easier". | `observability` (rejected: outside the declared vocabulary at this cut); `booking` as a third tag (rejected: booking is one of six journey groups, too narrow). |
| 2026-11-24 | Pin the four full-suite failures as a disclosed baseline in AC5, separated from this ticket | Measured at cut HEAD with `CSPRNG_RLS_TEST_DATABASE_URL` unset: `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestComposedSearchWritesAuditRow`, `TestMintReadsResolvedIDMembershipsDigest`, `TestNewJourneyServiceSettleTargetsServiceStore` fail; `go build`/`go vet`/deprecation gate are green. A permanently red full-suite bar would be unmeetable; a baseline-separated "no new failures" bar is honest and mechanically checkable with `test -eq 4`. | Waiving AC5 (rejected: no waivers on a fresh draft); scoping to only the new tests (rejected: the user's goal is regression safety across the classified paths; AC2 covers the fixtures separately). |
| 2026-11-24 | Full A-floor code review is mandatory; `## Audit` row required by `backend-lead` | The change spans many handlers and touches auth/PII-adjacent paths, so the ≤5-line bugfix exemption does not apply; house rules escalate any auth/PII fix regardless of size. | Narrow path without review (rejected: exempt only for ≤5-line non-sensitive fixes; this is neither). |
| 2026-11-24 | No schema, proto, generated stub, gateway/web change and no new env var | The goal is diagnostics, not contract evolution; byte-identical envelopes are a hard requirement, and R9 is separately checkable by a scoped git diff. | Adding a reason code to the wire response (rejected: new wire field and contract drift); adding a log-level env var (rejected: new env surface and an extra config decision). |
| 2026-11-24 | Add the booking/bookings journey and the payments paths explicitly; classified set grows from 36 to 51 verified tokens (7 booking RPCs regrouped, zero new booking tokens, 15 payment tokens named) | The user ruled "add to scope the booking/bookings paths" and "can we also add the payments path to the logs". Booking and payments are the highest-traffic, most failure-prone user-facing paths; the live 403 repro is on the payments path, and excluding either journey would leave the original debugging gap open. Verified against HEAD: the only registered booking-named handlers are the 7 already pinned (`booking.proto:220-246`, `booking_grpc.go`), so none is invented; payment additions are the registered `tenant.CreatePaymentSetupIntent`, `tenant.SavePaymentMethod`, `tenant.UpdateCustomerDetails` and `webhook.HandleStripeWebhookIngress` handlers plus 11 verified Core-side boundary symbols for platform Stripe wiring and credentialing, subscription/plan-confirm, payment signal/application, refund bridge/ingress and webhook ingress, each logged at its own boundary exit with reason codes, closed error classes and fingerprints only. This supersedes the earlier "36-token" phrasing in the onboarding/discovery row above by addition, not by rewrite; gateway/web stay out of scope. | Inventing options/slot/hold/release/cancel-by-id booking variants (rejected: no such registered RPC at HEAD); blanket logging of every Stripe/payment domain call (rejected: scope creep and PII/secret risk — only named boundary exits emit records, never Stripe refs, client secrets, pm refs, idempotency keys, amounts or PII); logging the gateway catch (rejected: gateway/web excluded by R9 and AC4/AC9). |
| 2026-11-24 | Promotion pre-flight pass 1 verdict: HOLD (technical implementation-detail grade C+, below the B− floor; lifecycle HOLD). | Both lanes executed all AC bars at HEAD 740110282. The 51-token classification and every cited code seam verified real; no unaccepted-ADR hard stop. The HOLD comes from unmeetable/vacuous close bars and an AC-to-details contradiction, not from missing deliverables. | Rejected: promotion while a close bar can never pass or can pass before any work exists. |
| 2026-11-24 | SETTLED P1-R1 — AC8: replace the escaped-pipe regex `(A\|A\+)` with `(A|A\+)`, and scope the supplementary `grade A` grep to the Audit table body. | Byte-verified at the AC line: ERE treats `\|` as a literal pipe, so the row pattern matches neither `grade A**` nor `grade A+**`; the supplementary grep matches AC8's own text at cut. | Rejected: keeping a markdown cell escape inside a regex context. |
| 2026-11-24 | SETTLED P1-R2 — AC2/AC3/AC4: drop the anchoring `$` from the `--- PASS:` guards so Go's duration suffix is allowed. | Verified with a real test: `--- PASS: Name (0.00s)` never matches `^--- PASS: Name$` (count 0), while the unanchored form matches (count 1); all three bars end in `test -eq 1` and would fail with perfect code. | Rejected: a bar red by construction. |
| 2026-11-24 | SETTLED P1-R3 — AC1: compare COVERED to IN_SCOPE, not CLS; name one line per in-scope token in the cover contract; replace the vacuous dated-row guard with a distinctive classification-row token that cannot exist at cut. | Verified: `--classify` emits every token (in-scope and excluded) while `--cover` emits in-scope only, so COVERED==CLS requires zero exclusions and contradicts the ticket's own Scope; `grep -qF '| 2026-'` is already green at cut from the decision-log rows. | Rejected: an unmeetable equality and an existing-row guard. |
| 2026-11-24 | SETTLED P1-R4 — split compound ACs AC1, AC4, AC7, AC9 into single-outcome boxes and turn AC1's per-token prose into an executable command. | Section 3a forbids `and`/`or`/`;`-joined outcomes; a reviewer must not hand-construct a loop to grade a bar. | Rejected: one box grading several independent claims. |
| 2026-11-24 | SETTLED P1-R5 — Implementation details: require named fixtures to emit captured `reason_code=`/`fingerprint=` fields via `t.Log` so AC2/AC3 stdout greps have a stated producer; use full `apps/core/internal/journey/...` paths; correct the gateway catch citation to lines 100-102. | Verified: AC2/AC3 grep `go test -v` stdout but the contract never says the fixtures print captured buffers, leaving an implementer to invent it; three bare filenames and one off-by-two citation were byte-checked. | Rejected: an unstated stdout contract that makes a bar depend on an unchosen convention. |
| 2026-11-24 | SETTLED P1-R6 — AC4/AC9: re-scope the diff guards to files attributable to `Refs: TKT-401` instead of broad path ranges that sweep concurrent lanes. | Verified: `git diff ${BASE}..HEAD -- apps/gateway/ apps/web/` includes foreign commits in a shared tree and can fail or pass for reasons unrelated to this ticket. | Rejected: a guard whose result depends on other lanes' work. |

## Acceptance criteria

All shell blocks below assume `set -euo pipefail`, run from the repository root (`git rev-parse --show-toplevel`), and use `BASE=87e3c2a779b0362c8d3bcab015dcca016e695b1e` (cut HEAD, before any TKT-401 landing). Every `grep -c` is captured with `|| true` and compared to an exact integer so a zero count cannot pass by grep's exit code; a missing file is failed explicitly with `test -f`. Test captures are written to repo-root `tmp/` (gitignored) so both the run and its guards read the same file. Red bars at cut are red solely because the deliverable does not exist (pre-flight §2a), except AC5, which is green against its disclosed baseline and verifies no new failure.

- [ ] **AC1 — Enumeration and classification cover the classified handler set (R1).** Pass bar: `mkdir -p tmp`; `test -f apps/core/scripts/check-critical-path-logging.sh`; `bash apps/core/scripts/check-critical-path-logging.sh --enumerate > tmp/tkt401-enumerated.txt`; `bash apps/core/scripts/check-critical-path-logging.sh --classify > tmp/tkt401-classified.txt`; `bash apps/core/scripts/check-critical-path-logging.sh --cover > tmp/tkt401-cover.txt`. Guards: `ENUM=$(grep -cE '^[a-z]+\.[A-Z][A-Za-z0-9]+$' tmp/tkt401-enumerated.txt || true); test "$ENUM" -ge 51` (non-vacuous enumeration of registered handlers plus the 15 pinned Core-side payment boundary tokens); `CLS=$(grep -cE '^[a-z]+\.[A-Z][A-Za-z0-9]+ (in-scope|excluded) [a-z]' tmp/tkt401-classified.txt || true); test "$CLS" -eq "$ENUM"` (every enumerated path classified exactly once); for each of the 51 pinned tokens `T` in `## Implementation details`, `test "$(grep -cF "$T " tmp/tkt401-classified.txt || true)" -eq 1` and `grep -qF "$T in-scope " tmp/tkt401-classified.txt`; `COVERED=$(grep -c '^COVERED ' tmp/tkt401-cover.txt || true); test "$COVERED" -eq "$CLS"` (handler exits and payment boundary exits both counted); `test "$(grep -c '^MISSING ' tmp/tkt401-cover.txt || true)" -eq 0`; `grep -qF '| 2026-' docs/tickets/TKT-401-core-path-logging.md` with a dated classification row naming the exclusions (the row is added at implementation, never backdated). At cut this bar is RED only because the script and its outputs do not exist.
- [ ] **AC2 — Root-cause detail is present in representative hermetic fixtures (R2).** Pass bar, for each `N` in `TestCriticalPathPaymentRoleDenialLogsRootCause`, `TestCriticalPathValidationLogsRootCause`, `TestCriticalPathOutageLogsRootCause`, `TestCriticalPathSuccessLogsReasonCode`: `(cd apps/core && go test ./internal/server -run "^${N}$" -count=1 -v) > tmp/tkt401-${N}.out 2>&1; RC=$?; test "$RC" -eq 0; test "$(grep -cE "^--- PASS: ${N}$" tmp/tkt401-${N}.out || true)" -eq 1; grep -qF "func ${N}" apps/core/internal/server/critical_path_logging_test.go; test "$(grep -c 'reason_code=[a-z_]\+' tmp/tkt401-${N}.out || true)" -ge 1`. Each fixture asserts the pinned code and cause class for its case (payment role denial → `auth_claim_denied`/`role_denied`; validation → `validation_failed`; outage → `backend_outage`/`grpc_downstream_unavailable`; success → `success`). No `t.Run`, no `Skip`, no `NoError`-only assertion.
- [ ] **AC3 — Captured logs carry no sensitive value (R3).** Pass bar: `(cd apps/core && go test ./internal/server -run '^TestCriticalPathLogsCarryNoSensitiveValues$' -count=1 -v) > tmp/tkt401-sensitive.out 2>&1; RC=$?; test "$RC" -eq 0; test "$(grep -cE '^--- PASS: TestCriticalPathLogsCarryNoSensitiveValues$' tmp/tkt401-sensitive.out || true)" -eq 1; grep -qF 'func TestCriticalPathLogsCarryNoSensitiveValues' apps/core/internal/server/critical_path_logging_test.go; test "$(grep -cEi 'bearer|authorization:|[0-9]{13,19}|[[:alnum:]_.+-]+@[[:alnum:]-]+\.[[:alnum:].-]+|csk_test|sk_test|pi_|pm_|idempotency|sql:|SELECT[[:space:]]' tmp/tkt401-sensitive.out || true)" -eq 0; test "$(grep -c 'fingerprint=' tmp/tkt401-sensitive.out || true)" -ge 1` (positive proof that the safe identifier *is* present and the raw values are not). The fixture supplies fake raw values that must not appear in the capture.
- [ ] **AC4 — Wire envelopes and refusal behavior are byte-identical (R4).** Pass bar: `test -z "$(git diff ${BASE}..HEAD --name-only -- proto/ apps/core/internal/grpc/pb/ apps/gateway/ apps/web/ apps/core/internal/models/ apps/core/migrations/)"`; and `(cd apps/core && go test ./internal/server -run '^TestCriticalPathWireEnvelopeUnchanged$' -count=1 -v) > tmp/tkt401-wire.out 2>&1; RC=$?; test "$RC" -eq 0; test "$(grep -cE '^--- PASS: TestCriticalPathWireEnvelopeUnchanged$' tmp/tkt401-wire.out || true)" -eq 1; grep -qF 'codes.PermissionDenied' apps/core/internal/server/critical_path_logging_test.go`. The fixture asserts the consumer-payment refusal keeps `codes.PermissionDenied` and the unchanged `errConsumerPaymentClaim` message; no response field is added.
- [ ] **AC5 — Full server suite adds no failure beyond the disclosed baseline (R5).** Pass bar: `(cd apps/core && go test ./internal/server -count=1) > tmp/tkt401-full-suite.out 2>&1`; `test -s tmp/tkt401-full-suite.out`; `FAILED=$(grep -E '^--- FAIL: ' tmp/tkt401-full-suite.out | sed -E 's/^--- FAIL: ([A-Za-z0-9_]+).*/\1/' | sort -u); test "$(printf '%s\n' "$FAILED" | grep -c . || true)" -eq 4`; for each pinned baseline name `B` in `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestComposedSearchWritesAuditRow`, `TestMintReadsResolvedIDMembershipsDigest`, `TestNewJourneyServiceSettleTargetsServiceStore`, `test "$(printf '%s\n' "$FAILED" | grep -cFx "$B" || true)" -eq 1`. Env baseline: `CSPRNG_RLS_TEST_DATABASE_URL` unset, no live venue used. Any additional or missing FAIL name is a FAIL of this bar — this is a regression guard, not a claim that the baseline suite is green.
- [ ] **AC6 — Toolchain clean for touched paths (R6).** Pass bar: `(cd apps/core && go build ./... && go vet ./...)` → exit 0; `PSET=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-401' | while read s; do git show --pretty=format: --name-only "$s"; done | grep '\.go$' | sort -u); test -n "$PSET"; printf '%s\n' "$PSET" | xargs -r gofmt -l` → exit 0 and prints nothing; `bash scripts/gate-go-deprecated.sh` → exit 0 with `NEW=0`. The only SA1019 hit is the pinned, untouched `internal/provisional/imports_test.go:24` baseline.
- [ ] **AC7 — Documentation-integrity gate clean (R7).** Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0 and `REGRESSION=0` on the totals line (HISTORICAL-DISCLOSED findings reported, never rewritten); `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → exit 0 each.
- [ ] **AC8 — A-floor code review by a non-author team lead is filed in `## Audit` (R8).** Pass bar: `test "$(grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \| \*\*Code review \(QA stage\) — grade (A\|A\+)\*\*' docs/tickets/TKT-401-core-path-logging.md || true)" -eq 1`; `grep -qF 'grade A' docs/tickets/TKT-401-core-path-logging.md`; `grep -qiE 'A — Quality|B — Pragmatic|C — Secure|D — Production-grade|E — Testability|F — Goal & Scope|G — Hygiene' docs/tickets/TKT-401-core-path-logging.md` (per-criterion findings present, not a bare letter). At cut this bar is RED: the row is filed by `backend-lead` only after the build lands and passes its preconditions.
- [ ] **AC9 — No schema, proto, wire, gateway or env change (R9).** Pass bar: `test -z "$(git diff ${BASE}..HEAD --name-only -- proto/ apps/core/internal/grpc/pb/ apps/gateway/ apps/web/ apps/web-e2e/ apps/core/migrations/ apps/core/internal/models/)"`; `ADDED=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-401' | while read s; do git show --pretty=format: --unified=0 "$s" -- 'apps/core'; done | grep -E '^\+[^+]' || true); test -n "$ADDED"; test "$(printf '%s\n' "$ADDED" | grep -cE 'os\.Getenv|os\.LookupEnv|envconfig\.' || true)" -eq 0`. `test -n` fails closed on an empty diff.

## Verification

Cut-time evidence (for pre-flight; the implementer and QA lane paste post-build outputs here):

```
git log --all --oneline --grep='TKT-401'                     → empty (no prior commit)
git log --all --format='%H' -- docs/tickets/TKT-401-core-path-logging.md → empty (before this cut)
cd apps/core && go build ./...                               → exit 0
cd apps/core && go vet ./...                                 → exit 0
bash scripts/gate-go-deprecated.sh                           → exit 0, NEW=0, PASS (1 pinned baseline hit, untouched file)
cd apps/core && go test ./internal/server -count=1           → exit 1, exactly 4 pre-existing FAIL names (AC5 baseline), 23.570s
CSPRNG_RLS_TEST_DATABASE_URL                                 → unset; no CSPRNG_* env set
node scripts/gate-ticket-uniqueness.mjs                      → (run at cut, paste output below)
node scripts/gate-doc-integrity.mjs                          → (run at cut, paste output below)
node scripts/gate-session-stamp-order.mjs                    → (run at cut, paste output below)
node scripts/gate-session-stamp-future.mjs                   → (run at cut, paste output below)
```

Post-build verification owed from the implementing lane: AC1 `--enumerate`/`--classify`/`--cover` captures; AC2–AC4 named test captures with `^--- PASS:` counts; AC5 full-suite capture with the baseline diff; AC6–AC9 gate outputs; coverage via `go test ./internal/server -coverprofile=coverage.out` and `go tool cover -func=coverage.out`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

Rows are filed by the testing/QA agents and the team lead as gates complete; the code review row (grade `A`/`A+`, `backend-lead`) and the close verdict row with full commit SHAs are mandatory before `done`. The doc-integrity gate is the final, read-only gate and sits immediately above the close verdict.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-401)

| File | Date | Commit |
| ---- | ---- | ------ |
| <path> | <YYYY-MM-DD> | <short SHA> |

Planned landing paths (filled at landing time, not at cut): `docs/tickets/TKT-401-core-path-logging.md`, `docs/tickets/README.md`, `apps/core/internal/server/critical_path_logging.go`, `apps/core/internal/server/critical_path_logging_test.go`, the 51 classified handler and payment-boundary files under `apps/core/internal/server/`, `apps/core/internal/payments/`, `apps/core/internal/journey/` and `apps/core/internal/booking/`, and `apps/core/scripts/check-critical-path-logging.sh`. No path outside this list may land under `Refs: TKT-401`; any additional path needs a dated decision-log row first.

## Risks / open questions

1. **Missed qualifying path** — the classification is a human judgment; mitigation: `--enumerate` covers every registered handler, `--classify` requires exactly one reason per token, and review treats a missed critical/hot/failure-prone path as REQUESTED-CHANGES. Owner: implementer; escalation: `backend-lead` at review.
2. **Sensitive value leaks through a new log field** — mitigation: closed cause classes, `authz.TokenFingerprint` only, AC3 capture grep with `test -eq 0`, and A-floor review criterion C. Owner: backend-dev; escalation: `security` before merge if a field is disputed.
3. **Pre-existing full-suite reds widen** — four baseline tests are already red with the env unset; mitigation: AC5 pins the exact set and count; any fifth failure blocks. If a baseline test turns green on its own, record it by addition and re-pin the exact count before close. Owner: backend-testing.
4. **Existing booking log taxonomy duplication** — `booking_failure_log.go` already covers five booking causes; mitigation: reuse the field/style, do not edit that file, and do not introduce a second vocabulary for the same field. Owner: backend-lead at review.
5. **Scope creep into gateway error pass-through** — the gateway catch is the reason Core must log; mitigation: R4/R9 and AC4/AC9 forbid gateway edits. Owner: implementer; escalation: Supervisor if a user later rules the gateway half in scope.
6. **Payment log leaks a Stripe or PII value (user addition)** — the 15 new payment paths handle Stripe refs, client secrets, `pm_` refs, confirmation tokens, idempotency keys, amounts/currency and billing PII; a single raw field in a log record is a security defect. Mitigation: the payment logging exception in `## Implementation details` restricts every payment record to reason codes, closed error classes and fingerprints; AC3 greps the capture for these values with `test -eq 0`; A-floor review criterion C fails closed on any leak. Owner: backend-dev; escalation: `security` before merge if a field is disputed.
