#!/usr/bin/env bash
# TKT-401 — classification and static coverage proof for Core's critical,
# hot and expected-to-fail paths. Three pinned modes (Implementation details):
#   --enumerate  every registered gRPC handler token plus the 11 verified
#                Core-side payment boundary tokens, sorted unique.
#   --classify   one in-scope/excluded decision + reason per enumerated token,
#                followed by the distinctive exclusions-summary marker.
#   --cover      one COVERED/MISSING line per in-scope token, from the pinned
#                logCoreExit("<rpc>") call at that handler/boundary exit.
# Read-only: never writes to the repository; prints to stdout only.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../" && pwd)"
SERVER="$ROOT/apps/core/internal/server"
SERVER_GO="$SERVER/server.go"
PROTO_FILES=("$ROOT"/proto/csprng/*/*/*.proto "$ROOT/proto/grpc/health/v1/health.proto" "$ROOT/apps/core/proto/csprng/booking/v1/consumer_payment.proto")

# service-name -> lowercase token alias. Only registered services contribute
# tokens; the boundary tokens below share the same flat namespace/regex shape.
alias_for() {
  case "$1" in
    AuthService)              printf 'auth\n' ;;
    OpaqueRecordService)      printf 'opaque\n' ;;
    OpaqueAuthService)        printf 'opaqueauth\n' ;;
    TenantJourneyService)     printf 'tenant\n' ;;
    PassportService)          printf 'passport\n' ;;
    WebhookIngressService)    printf 'webhook\n' ;;
    CatalogAdminService)      printf 'catalogadmin\n' ;;
    SemanticRetrieval)        printf 'search\n' ;;
    EmbeddingService)         printf 'embedding\n' ;;
    ProviderReadService)      printf 'provider\n' ;;
    ProviderJourneyService)   printf 'provider\n' ;;
    AvailabilityService)      printf 'availability\n' ;;
    BookingJourneyService)    printf 'booking\n' ;;
    ConsumerPaymentService)   printf 'consumerpayment\n' ;;
    Health)                   printf 'health\n' ;;
    *)                        printf '' ;;
  esac
}

# 11 Core-side payment boundary tokens (the other four tokens in the 15-token
# Payments (user addition) group are registered RPCs and come from the protos).
# Each is verified against its named production symbol below.
BOUNDARY_TOKENS=(
  stripe.WireStripe
  stripe.StripeRefundBridge
  payments.GetOrCreateCustomer
  payments.CreateSetupIntent
  payments.RefundPayment
  payments.IngestWebhook
  payments.CreateSubscription
  payments.UpdateSubscriptionPlan
  journey.ConfirmPlan
  journey.ApplyPaymentCapturedStatus
  booking.ApplyPaymentFailure
)

boundary_symbol_file() {
  case "$1" in
    stripe.WireStripe)                  printf 'internal/server/stripe_wiring.go\n' ;;
    stripe.StripeRefundBridge)          printf 'internal/server/stripe_wiring.go\n' ;;
    payments.GetOrCreateCustomer)       printf 'internal/payments/credentialing_port.go\n' ;;
    payments.CreateSetupIntent)         printf 'internal/payments/credentialing_port.go\n' ;;
    payments.RefundPayment)             printf 'internal/payments/stripe_adapter.go\n' ;;
    payments.IngestWebhook)             printf 'internal/payments/stripe_adapter.go\n' ;;
    payments.CreateSubscription)        printf 'internal/payments/subscription_port.go\n' ;;
    payments.UpdateSubscriptionPlan)    printf 'internal/payments/subscription_port.go\n' ;;
    journey.ConfirmPlan)                printf 'internal/journey/plan_confirm_saas.go\n' ;;
    journey.ApplyPaymentCapturedStatus) printf 'internal/journey/payment_capture_finalize.go\n' ;;
    booking.ApplyPaymentFailure)        printf 'internal/booking/payment.go\n' ;;
    *)                                  printf '' ;;
  esac
}

enumerate() {
  local registered svc proto alias method tok
  registered="$(grep -oE 'Register[A-Za-z0-9_]+Server\(' "$SERVER_GO" \
    | sed -E 's/^Register(.*)Server\($/\1/' | sort -u)"

  {
    for proto in "${PROTO_FILES[@]}"; do
      [[ -f "$proto" ]] || continue
      awk '
        /^service[ \t]+/ { svc=$2; sub(/\{.*/, "", svc) }
        /^[ \t]*rpc[ \t]+/ { m=$2; sub(/\(.*/, "", m); if (svc != "" && m != "") print svc " " m }
      ' "$proto"
    done | while read -r svc method; do
      # Keep only services actually registered by the composition root.
      printf '%s\n' "$registered" | grep -qxF "$svc" || continue
      alias="$(alias_for "$svc")"
      [[ -n "$alias" ]] || continue
      printf '%s.%s\n' "$alias" "$method"
    done
    printf '%s\n' "${BOUNDARY_TOKENS[@]}"
  } | sort -u

  # Fail closed if a pinned boundary symbol is absent from its named file.
  for tok in "${BOUNDARY_TOKENS[@]}"; do
    local file method
    file="$(boundary_symbol_file "$tok")"
    method="${tok##*.}"
    [[ -n "$file" && -f "$ROOT/apps/core/$file" ]] || {
      echo "enumerate: missing boundary file for $tok" >&2; return 1; }
    grep -qE "func (\([^)]*\) )?${method}\(" "$ROOT/apps/core/$file" || {
      echo "enumerate: missing boundary symbol $tok in $file" >&2; return 1; }
  done
}

# The 51 pinned in-scope tokens, with one-line lowercase reason tokens copied
# from the ticket's classification tables. Keys are the exact token strings.
declare -A IN_SCOPE_REASON=(
  [consumerpayment.CreatePaymentSetupIntent]=liverepro
  [consumerpayment.SavePaymentMethod]=moneypath
  [booking.CreateBooking]=sagastart
  [booking.GetBooking]=bookingpageread
  [booking.ListBookings]=bookingslist
  [booking.ConfirmBooking]=illegaltransition
  [booking.RejectBooking]=authztransition
  [booking.CancelBooking]=cancelbyid
  [booking.ApplyPaymentSignal]=signaloutage
  [opaque.GetRecord]=verifierread
  [opaque.PutRecord]=enrollceremony
  [auth.ReadCallerIdentity]=identityread
  [auth.ExchangeAssertion]=loginassertion
  [auth.IssueSessionTicket]=sessionjoin
  [tenant.SlugAvailable]=slugconflict
  [tenant.CreateTenant]=provisioning
  [tenant.GetTenant]=tenantresolve
  [tenant.PatchTenant]=configauthz
  [tenant.GetStatus]=statuspoll
  [tenant.ValidateBootstrap]=firstadminassertion
  [tenant.Complete]=completionconflict
  [tenant.Retry]=idempotencyrefusal
  [tenant.CreateInvitation]=inviteauthz
  [tenant.AcceptInvitation]=invitemiss
  [tenant.DeclineInvitation]=inviteexpiry
  [tenant.ResolvePendingInvite]=expiredinvite
  [provider.SubmitEvidence]=intakevalidation
  [provider.GetIntakeRequirements]=wizardread
  [provider.AcceptRedemption]=redemptionmiss
  [search.Search]=rankedlisting
  [search.Retrieve]=detailread
  [search.FilterByAvailability]=availabilityfilter
  [provider.GetPublicProviderProfile]=providercard
  [availability.QuerySlots]=slotsrateoutage
  [provider.ListAvailability]=scheduleread
  [provider.GetProviderSettings]=settingsread
  [tenant.CreatePaymentSetupIntent]=platformsetup
  [tenant.SavePaymentMethod]=platformpmsave
  [tenant.UpdateCustomerDetails]=confirmtokenfetch
  [webhook.HandleStripeWebhookIngress]=webhookingress
  [stripe.WireStripe]=stripecredentialing
  [stripe.StripeRefundBridge]=refundbridge
  [payments.GetOrCreateCustomer]=credentialingcustomer
  [payments.CreateSetupIntent]=credentialingsetup
  [payments.RefundPayment]=refundexecution
  [payments.IngestWebhook]=webhookevent
  [payments.CreateSubscription]=subscriptioncreate
  [payments.UpdateSubscriptionPlan]=subscriptionclawback
  [journey.ConfirmPlan]=planconfirm
  [journey.ApplyPaymentCapturedStatus]=capturedsignal
  [booking.ApplyPaymentFailure]=failuresignal
)

excluded_reason() {
  case "$1" in
    health.*)                                   printf 'infrastructure\n' ;;
    auth.RevokeToken)                           printf 'revocationplumbing\n' ;;
    auth.FetchWrappedKeys|auth.StoreWrappedKeys|auth.StoreProviderWrappedKeys|auth.FetchProviderPubkey) printf 'wrappedkeystorage\n' ;;
    auth.MintBootstrapCredential)               printf 'bootstrapmint\n' ;;
    auth.MintServiceIdentity)                   printf 'serviceidentitymint\n' ;;
    tenant.ListInvitations|tenant.GetPendingAdminInvites) printf 'pendingadminlisting\n' ;;
    passport.*)                                 printf 'passportlifecycle\n' ;;
    catalogadmin.*)                             printf 'adminconfigcrud\n' ;;
    search.StoreEmbeddings)                     printf 'embeddingstorage\n' ;;
    provider.PutProviderSettings|provider.CreateAvailabilityBlock|provider.GetAvailabilityBlock|provider.UpdateAvailabilityBlock|provider.DeleteAvailabilityBlock|provider.CreateAvailabilityOverride|provider.UpdateAvailabilityOverride|provider.DeleteAvailabilityOverride|provider.GetProviderProfile|provider.SaveProviderProfile) printf 'catalogadminconfig\n' ;;
    *)                                          printf 'quietinfrastructure\n' ;;
  esac
}

classify() {
  local tokens tok kind reason missing=0 seen_seen=0
  tokens="$(enumerate)"
  declare -A SEEN=()
  while IFS= read -r tok; do
    [[ -n "$tok" ]] || continue
    if [[ -n "${SEEN[$tok]+x}" ]]; then
      echo "classify: duplicate token $tok" >&2
      missing=1
      continue
    fi
    SEEN["$tok"]=1
    if [[ -n "${IN_SCOPE_REASON[$tok]+x}" ]]; then
      kind=in-scope
      reason="${IN_SCOPE_REASON[$tok]}"
    else
      kind=excluded
      reason="$(excluded_reason "$tok")"
    fi
    # A reason token must be a single lowercase word so the CLS regex matches.
    reason="${reason// /}"
    printf '%s %s %s\n' "$tok" "$kind" "$reason"
  done <<< "$tokens"

  local excluded_list=() count=0
  while IFS= read -r tok; do
    [[ -n "$tok" ]] || continue
    if [[ -z "${IN_SCOPE_REASON[$tok]+x}" ]]; then
      excluded_list+=("${tok}:$(excluded_reason "$tok")")
      count=$((count + 1))
    fi
  done <<< "$tokens"
  local joined
  joined="$(IFS=,; printf '%s' "${excluded_list[*]}")"
  printf 'exclusions-summary %d %s\n' "$count" "$joined"
  return "$missing"
}

# Static coverage: one line per in-scope token. The check reads the token's
# handler/boundary file (not a domain-internal callee) for the literal call.
cover_file_for() {
  case "$1" in
    consumerpayment.*)  printf 'internal/server/consumer_payment_grpc.go\n' ;;
    booking.ApplyPaymentFailure) printf 'internal/booking/payment.go\n' ;;
    booking.*)          printf 'internal/server/booking_grpc.go\n' ;;
    opaque.*)           printf 'internal/server/enrollment_wiring.go\n' ;;
    auth.ExchangeAssertion|auth.ReadCallerIdentity) printf 'internal/server/auth_grpc.go\n' ;;
    auth.IssueSessionTicket) printf 'internal/server/auth_grpc_join_ticket.go\n' ;;
    tenant.AcceptInvitation|tenant.DeclineInvitation|tenant.ResolvePendingInvite) printf 'internal/server/pending_admin_invite_grpc.go\n' ;;
    tenant.*)           printf 'internal/server/journey_grpc.go\n' ;;
    provider.SubmitEvidence) printf 'internal/providerjourney/evidence.go\n' ;;
    provider.GetIntakeRequirements) printf 'internal/providerjourney/intake.go\n' ;;
    provider.AcceptRedemption) printf 'internal/providerjourney/accept_redemption.go\n' ;;
    provider.ListAvailability|provider.GetProviderSettings) printf 'internal/providerjourney/service.go\n' ;;
    provider.GetPublicProviderProfile) printf 'internal/server/provider_grpc.go\n' ;;
    search.Retrieve|search.FilterByAvailability) printf 'internal/server/semantic_retrieval_grpc.go\n' ;;
    search.Search)      printf 'internal/server/pipeline_wiring.go\n' ;;
    availability.*)     printf 'internal/server/availability_grpc.go\n' ;;
    webhook.*)          printf 'internal/server/webhooks_grpc.go\n' ;;
    stripe.*)           printf 'internal/server/stripe_wiring.go\n' ;;
    payments.GetOrCreateCustomer|payments.CreateSetupIntent) printf 'internal/payments/credentialing_port.go\n' ;;
    payments.RefundPayment|payments.IngestWebhook) printf 'internal/payments/stripe_adapter.go\n' ;;
    payments.CreateSubscription|payments.UpdateSubscriptionPlan) printf 'internal/payments/subscription_port.go\n' ;;
    journey.ConfirmPlan) printf 'internal/journey/plan_confirm_saas.go\n' ;;
    journey.ApplyPaymentCapturedStatus) printf 'internal/journey/payment_capture_finalize.go\n' ;;
    *)                  printf '' ;;
  esac
}

cover() {
  local tok file rc=0
  for tok in "${!IN_SCOPE_REASON[@]}"; do
    file="$(cover_file_for "$tok")"
    if [[ -n "$file" && -f "$ROOT/apps/core/$file" ]] \
      && { grep -qF "logCoreExit(\"$tok\"" "$ROOT/apps/core/$file" \
        || grep -qF "coreexit.LogCoreExit(\"$tok\"" "$ROOT/apps/core/$file"; }; then
      printf 'COVERED %s\n' "$tok"
    else
      printf 'MISSING %s\n' "$tok"
      rc=1
    fi
  done | sort
  return "$rc"
}

case "${1:-}" in
  --enumerate) enumerate ;;
  --classify)  classify ;;
  --cover)     cover ;;
  *)
    echo "usage: $0 {--enumerate|--classify|--cover}" >&2
    exit 2
    ;;
esac
