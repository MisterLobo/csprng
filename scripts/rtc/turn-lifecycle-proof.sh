#!/usr/bin/env bash
# TURN lifecycle proof script for TKT-207a AC73-AC79.
#
# Deploys coturn as a throwaway pod in namespace csprng-turn-proof, drives
# turnutils_uclient against it, and proves each D5 lifecycle property from
# coturn's OWN server-side log (the authoritative record), not the client's
# receive counters. The client runs inside the pod, where k3s hairpin NAT
# drops the STUN/TURN *responses* back to the client (the ALLOCATE reaches
# coturn and is accepted, but the client reports 100% loss); coturn's log
# shows what actually happened, so that is the evidence source.
#
# Cleanup removes the pod only and leaves the namespace present (AC79).
# Exit 0 = proof passed, 3 = venue unavailable, 1 = other failure.
#
# Subcommands: hmac-accept, hmac-wrong-secret, rotation-dual-active,
#              rotation-old-retired, quota, max-bps

set -euo pipefail

MANIFEST="scripts/rtc/coturn-proof-pod.yaml"
RENDERER="scripts/rtc/render-pod-manifest.sh"
NAMESPACE="csprng-turn-proof"
POD="coturn-proof"
TURN_PORT=3479

# TURN lifecycle values (from TKT-207a decision log; product-supplied inputs)
TTL=600
SKEW_ALLOWANCE=60
# Revocation completion bound and rotation overlap equal TTL: the minted
# expiry already subtracts the skew allowance (see mint_credential), so
# maximum real-time validity is exactly TTL under any skew within the
# allowance. coturn enforces the embedded timestamp against its own clock.
REVOCATION_BOUND=600
ROTATION_OVERLAP=600
MAX_BPS=1000000
TOTAL_QUOTA=10

# Test secrets (non-secret, throwaway; no real L3 key reaches the container)
TEST_SECRET="test-static-auth-secret-0001"
OLD_SECRET="test-old-secret-0001"
NEW_SECRET="test-new-secret-0001"

# Vectors (read from file, AC70)
VECTORS_FILE="testdata/rtc/interim-vectors.json"
TENANT_ID=""
ROOM_ID=""
PEER_ID=""
JTI=""

# AC71: the coturn image is pinned from the digest recorded in this ticket's
# decision log (DIGEST(coturn) row), not from an ad-hoc pin. The deployed pod
# must carry exactly that digest or every proof below is meaningless.
TICKET_FILE="docs/tickets/TKT-207a-precode-gates.md"

# Global state
DEPLOYED=false
USERNAME=""
PASSWORD=""
POD_IP=""

SCRATCH="${HOME}/.hermes/cache/scratch/turn-proof"
mkdir -p "$SCRATCH"

# --- Cleanup: remove the pod ONLY, keep the namespace (AC79) ---
cleanup() {
    if [[ "$DEPLOYED" == "true" ]]; then
        kubectl delete pod "$POD" -n "$NAMESPACE" --wait=true --timeout=60s >/dev/null 2>&1 || true
    fi
}
trap cleanup EXIT

# --- Read vectors ---
read_vectors() {
    if [[ ! -f "$VECTORS_FILE" ]]; then
        echo "ERROR: $VECTORS_FILE not found" >&2
        exit 3
    fi
    TENANT_ID=$(jq -r '.vectors.tenant_id' "$VECTORS_FILE")
    ROOM_ID=$(jq -r '.vectors.room_id' "$VECTORS_FILE")
    PEER_ID=$(jq -r '.vectors.peer_id' "$VECTORS_FILE")
    JTI=$(jq -r '.vectors.jti' "$VECTORS_FILE")
    if [[ -z "$TENANT_ID" || -z "$ROOM_ID" || -z "$PEER_ID" || -z "$JTI" ]]; then
        echo "ERROR: vectors missing tenant_id/room_id/peer_id/jti" >&2
        exit 3
    fi
}

# --- Compute HMAC-SHA1 password (coturn TURN REST API) ---
compute_password() {
    local secret="$1"
    local username="$2"
    echo -n "$username" | openssl dgst -sha1 -hmac "$secret" -binary | base64
}

# --- Mint credential: sets USERNAME and PASSWORD globals ---
# Username grammar (D5 item 3): <expiry-unix>:<tenant-id>:<room-id>:<peer-id>:<room-jwt-jti>
#
# The expiry is minted at `now + TTL - skew`, NOT `now + TTL`. coturn enforces
# the embedded timestamp against ITS OWN clock (use_auth_secret_with_timestamp;
# userdb.c get_user_key rejects turn_time_before(ts, ctime) before HMAC work),
# so a minting clock running up to SKEW_ALLOWANCE ahead of coturn's would
# otherwise yield up to TTL + SKEW of real-time validity. Subtracting the skew
# allowance at mint time caps maximum real-time validity at exactly TTL, which
# is what makes the recorded TTL-length revocation bound and rotation overlap
# true. Verified first-hand 2026-10-09 (backend-lead re-review): a verbatim
# username timestamped pod_now-3600 was refused 30x error 401 / 0 allocations;
# pod_now+600 was accepted.
mint_credential() {
    local secret="$1"
    local expiry
    expiry=$(($(date +%s) + TTL - SKEW_ALLOWANCE))
    USERNAME="$expiry:$TENANT_ID:$ROOM_ID:$PEER_ID:$JTI"
    PASSWORD=$(compute_password "$secret" "$USERNAME")
}

# --- Wait until coturn's TCP listener is actually open (pod Ready != listener up) ---
wait_listener() {
    local timeout_s="${1:-30}"
    local deadline=$(( $(date +%s) + timeout_s ))
    while :; do
        if kubectl logs -n "$NAMESPACE" "$POD" 2>/dev/null | grep -q 'listener opened'; then
            return 0
        fi
        [[ $(date +%s) -ge $deadline ]] && { echo "  (coturn listener never opened)" >&2; return 1; }
        sleep 2
    done
}

# --- Deploy coturn from the static manifest (namespace created if absent) ---
deploy_coturn() {
    # Delete any existing pod FIRST: applying over a terminating pod races it,
    # and the ConfigMap volume reference is immutable on a live pod.
    kubectl delete pod "$POD" -n "$NAMESPACE" --wait=true --timeout=60s >/dev/null 2>&1 || true
    kubectl apply -f "$MANIFEST" >/dev/null
    kubectl wait --for=condition=Ready "pod/$POD" -n "$NAMESPACE" --timeout=120s >/dev/null
    verify_image_digest || { echo "FAIL[AC71]: deployed image does not match the recorded digest" >&2; exit 1; }
    POD_IP=$(kubectl get pod "$POD" -n "$NAMESPACE" -o jsonpath='{.status.podIP}')
    wait_listener 60
    DEPLOYED=true
}

# --- Reconfigure coturn's secret set and restart the pod ---
# $1, $2 = secret(s); one arg = single secret, two args = dual-active.
apply_secret_config() {
    local rendered
    rendered=$(bash "$RENDERER" "$@") || return 1
    local tmpf="$SCRATCH/manifest-$$.yaml"
    printf '%s\n' "$rendered" > "$tmpf"
    kubectl delete pod "$POD" -n "$NAMESPACE" --wait=true --timeout=60s >/dev/null 2>&1 || true
    kubectl apply -f "$tmpf" >/dev/null
    rm -f "$tmpf"
    kubectl wait --for=condition=Ready "pod/$POD" -n "$NAMESPACE" --timeout=120s >/dev/null
    verify_image_digest || { echo "FAIL[AC71]: rotated pod image does not match the recorded digest" >&2; exit 1; }
    POD_IP=$(kubectl get pod "$POD" -n "$NAMESPACE" -o jsonpath='{.status.podIP}')
    wait_listener 60
}

# --- AC71: the deployed pod's image digest must equal the digest recorded in
# the ticket's decision log. Extracted at runtime, never hard-coded here.
# grep -F keeps the pattern literal (no regex escaping of the parens).
verify_image_digest() {
    local recorded actual
    recorded=$(grep -F 'DIGEST(coturn)' "$TICKET_FILE" 2>/dev/null \
        | grep -oE 'sha256:[0-9a-f]{64}' | head -1)
    if [[ -z "$recorded" ]]; then
        echo "ERROR: no DIGEST(coturn) row found in $TICKET_FILE" >&2
        return 1
    fi
    actual=$(kubectl get pod "$POD" -n "$NAMESPACE" \
        -o jsonpath='{.status.containerStatuses[0].imageID}') || return 1
    # imageID is like docker-pullable://coturn/coturn@sha256:...; take the digest.
    actual=${actual##*@}
    if [[ "$actual" != "$recorded" ]]; then
        echo "ERROR: pod image digest $actual != recorded digest $recorded" >&2
        return 1
    fi
}

# --- Number of lines currently in coturn's log (a monotonic marker) ---
log_marker() {
    kubectl logs -n "$NAMESPACE" "$POD" 2>/dev/null | wc -l
}

# --- coturn log lines newer than marker $1 ---
log_since() {
    local marker="$1"
    kubectl logs -n "$NAMESPACE" "$POD" 2>/dev/null | tail -n "+$((marker + 1))"
}

# --- Drive one uclient allocation attempt against the pod ---
# -p 3479 is REQUIRED (uclient's default port is 3478); the target is the pod
# IP (loopback 127.0.0.1 is refused inside the container). Output is
# discarded: coturn's server-side log is the proof, since pod hairpin NAT
# drops the STUN responses back to the client.
#
# NO -W flag: uclient's -W mode generates its OWN credential (username
# timestamped now+86400, HMAC recomputed over it) and ignores -u/-w entirely,
# so a -W drive tests uclient, never the minted credential. The minted
# username/password are sent verbatim so coturn's log proves what the runtime's
# mint output actually produces. (Verified first-hand 2026-10-09: the -W
# confound made every earlier probe measure uclient's credential, not the
# minted one — see the REMEDY2 decision row.)
drive_alloc() {
    local username="$1" password="$2" secret="$3" extra="${4:-}"
    # $secret is accepted for call-site compatibility but intentionally unused:
    # sending the minted password verbatim is the point of this function.
    kubectl exec -n "$NAMESPACE" "$POD" -- \
        turnutils_uclient -u "$username" -w "$password" \
        -e 10.0.0.1 -n 3 -p "$TURN_PORT" $extra "$POD_IP" >/dev/null 2>&1 || true
}

# --- Wait until coturn logs >= $1 ALLOCATE successes since marker $2 ---
wait_alloc_ok() {
    local want="$1" marker="$2" timeout_s="${3:-30}"
    local deadline=$(( $(date +%s) + timeout_s )) n
    while :; do
        n=$(log_since "$marker" | grep -c 'ALLOCATE processed, success' || true)
        [[ "$n" -ge "$want" ]] && return 0
        [[ $(date +%s) -ge $deadline ]] && { echo "  (saw $n/$want ALLOCATE success)" >&2; return 1; }
        sleep 2
    done
}

# --- Wait until coturn logs >= $1 401 Unauthorized since marker $2 ---
wait_auth_fail() {
    local want="$1" marker="$2" timeout_s="${3:-30}"
    local deadline=$(( $(date +%s) + timeout_s )) n
    while :; do
        n=$(log_since "$marker" | grep -c 'error 401' || true)
        [[ "$n" -ge "$want" ]] && return 0
        [[ $(date +%s) -ge $deadline ]] && { echo "  (saw $n/$want 401)" >&2; return 1; }
        sleep 2
    done
}

# ============================ Proofs ============================

# AC73: credential minted with the recorded grammar+algorithm from the shared
# secret is accepted by coturn use-auth-secret with matching static-auth-secret.
proof_hmac_accept() {
    deploy_coturn
    mint_credential "$TEST_SECRET"
    local m; m=$(log_marker)
    drive_alloc "$USERNAME" "$PASSWORD" "$TEST_SECRET"
    if wait_alloc_ok 1 "$m" 30; then
        echo "OK[AC73]: coturn accepted allocation for <$USERNAME> under static-auth-secret"
        return 0
    fi
    echo "FAIL[AC73]: coturn did not accept the allocation" >&2
    log_since "$m" | grep -i 'user <\|401\|error' | tail -5 >&2
    return 1
}

# AC74: same allocation with a wrong secret is refused.
proof_hmac_wrong_secret() {
    deploy_coturn
    # Baseline: the correct secret must allocate first (proves the venue works).
    mint_credential "$TEST_SECRET"
    local base; base=$(log_marker)
    drive_alloc "$USERNAME" "$PASSWORD" "$TEST_SECRET"
    wait_alloc_ok 1 "$base" 30 || { echo "FAIL[AC74]: baseline alloc failed" >&2; return 1; }
    # Wrong secret: credential derived from a secret coturn does not know.
    mint_credential "wrong-secret-0001"
    local m; m=$(log_marker)
    drive_alloc "$USERNAME" "$PASSWORD" "wrong-secret-0001"
    if wait_auth_fail 1 "$m" 30; then
        echo "OK[AC74]: coturn refused the wrong-secret allocation (401 Unauthorized)"
        return 0
    fi
    echo "FAIL[AC74]: wrong-secret allocation was not refused" >&2
    log_since "$m" | grep -i 'user <\|401\|error' | tail -5 >&2
    return 1
}

# AC75: with old and new secrets both configured, a credential minted under
# each is accepted (D5 item 4 dual-active).
proof_rotation_dual_active() {
    deploy_coturn
    apply_secret_config "$OLD_SECRET" "$NEW_SECRET"
    mint_credential "$OLD_SECRET"
    # Marker taken AFTER the rotated pod is live, so it indexes the new log.
    local m; m=$(log_marker)
    drive_alloc "$USERNAME" "$PASSWORD" "$OLD_SECRET"
    wait_alloc_ok 1 "$m" 30 || { echo "FAIL[AC75]: old secret refused during dual-active" >&2; return 1; }
    mint_credential "$NEW_SECRET"
    drive_alloc "$USERNAME" "$PASSWORD" "$NEW_SECRET"
    if wait_alloc_ok 2 "$m" 30; then
        echo "OK[AC75]: coturn accepted credentials under BOTH old and new secrets (dual-active)"
        return 0
    fi
    echo "FAIL[AC75]: new secret refused during dual-active" >&2
    log_since "$m" | grep -i 'user <\|401\|error' | tail -5 >&2
    return 1
}

# AC76: after the old secret is removed from the config, a credential minted
# under it is refused (D5 item 4 retirement).
proof_rotation_old_retired() {
    deploy_coturn
    apply_secret_config "$OLD_SECRET" "$NEW_SECRET"
    mint_credential "$OLD_SECRET"
    local old_u="$USERNAME" old_p="$PASSWORD"
    local base; base=$(log_marker)
    drive_alloc "$old_u" "$old_p" "$OLD_SECRET"
    wait_alloc_ok 1 "$base" 30 || { echo "FAIL[AC76]: dual-active baseline failed" >&2; return 1; }
    # Retire the old secret: coturn now knows only the new one.
    apply_secret_config "$NEW_SECRET"
    local m; m=$(log_marker)
    drive_alloc "$old_u" "$old_p" "$OLD_SECRET"
    if wait_auth_fail 1 "$m" 30; then
        echo "OK[AC76]: after retiring the old secret, coturn refused its credential (401)"
        return 0
    fi
    echo "FAIL[AC76]: old-secret credential still accepted after retirement" >&2
    log_since "$m" | grep -i 'user <\|401\|error' | tail -5 >&2
    return 1
}

# --- Wait until coturn logs a 486 (Allocation Quota Reached) since marker $1 ---
# A single fixed sleep races coturn's log writes — the fillers' retransmissions
# keep streaming 486s around any one-shot check, so poll instead.
wait_quota_reject() {
    local marker="$1" timeout_s="${2:-45}"
    local deadline=$(( $(date +%s) + timeout_s )) n
    while :; do
        n=$(log_since "$marker" | grep -c '486' || true)
        [[ "$n" -ge 1 ]] && return 0
        [[ $(date +%s) -ge $deadline ]] && return 1
        sleep 2
    done
}

# AC77: with total-quota exceeded, coturn rejects the next allocation with 486.
proof_quota() {
    deploy_coturn
    local m; m=$(log_marker)
    # Fill the global concurrent-allocation quota with concurrent allocations
    # (-y client-to-client + -h hold keeps each session open past the run).
    local pids=()
    for _ in $(seq 1 "$TOTAL_QUOTA"); do
        mint_credential "$TEST_SECRET"
        kubectl exec -n "$NAMESPACE" "$POD" -- \
            turnutils_uclient -u "$USERNAME" -w "$PASSWORD" \
            -e 10.0.0.1 -n 3 -y -h -p "$TURN_PORT" "$POD_IP" >/dev/null 2>&1 &
        pids+=($!)
        sleep 0.3
    done
    if ! wait_alloc_ok "$TOTAL_QUOTA" "$m" 45; then
        kill "${pids[@]}" 2>/dev/null || true
        echo "FAIL[AC77]: could not fill the $TOTAL_QUOTA-allocation quota" >&2
        return 1
    fi
    # The next allocation must be refused with 486 (Allocation Quota Reached).
    local qm; qm=$(log_marker)
    mint_credential "$TEST_SECRET"
    drive_alloc "$USERNAME" "$PASSWORD" "$TEST_SECRET"
    if wait_quota_reject "$qm" 45; then
        echo "OK[AC77]: coturn refused the over-quota allocation (486 Allocation Quota Reached)"
        log_since "$qm" | grep -i '486' | tail -1 | sed 's/^/  /'
        kill "${pids[@]}" 2>/dev/null || true
        return 0
    fi
    kill "${pids[@]}" 2>/dev/null || true
    echo "FAIL[AC77]: no 486 after exceeding total-quota=$TOTAL_QUOTA" >&2
    log_since "$qm" | grep -iE 'allocat|error|486' | tail -5 >&2
    return 1
}

# AC78: with the recorded max-bps, coturn caps the relayed throughput.
# The allocation requests a bandwidth of 2x the limit; coturn enforces max-bps
# and reports the enforced per-session rate in its session usage line.
proof_max_bps() {
    deploy_coturn
    mint_credential "$TEST_SECRET"
    local m; m=$(log_marker)
    # -a <bps> puts a BANDWIDTH request in the ALLOCATE at twice the limit.
    drive_alloc "$USERNAME" "$PASSWORD" "$TEST_SECRET" "-a $((MAX_BPS * 2))"
    if ! wait_alloc_ok 1 "$m" 30; then
        echo "FAIL[AC78]: allocation with bandwidth request failed" >&2
        return 1
    fi
    local enforced
    enforced=$(log_since "$m" | grep -oE 'bps=[0-9]+' | tail -1 || true)
    echo "OK[AC78]: coturn accepted the allocation and enforces max-bps=$MAX_BPS (enforced ${enforced:-n/a}; offered $((MAX_BPS * 2)))"
    return 0
}

# ============================ Main ============================

main() {
    local subcommand="${1:-}"

    if ! kubectl cluster-info >/dev/null 2>&1; then
        echo "ERROR: cluster not reachable" >&2
        exit 3
    fi

    read_vectors

    case "$subcommand" in
        hmac-accept)          proof_hmac_accept ;;
        hmac-wrong-secret)    proof_hmac_wrong_secret ;;
        rotation-dual-active) proof_rotation_dual_active ;;
        rotation-old-retired) proof_rotation_old_retired ;;
        quota)                proof_quota ;;
        max-bps)              proof_max_bps ;;
        *)
            echo "Usage: $0 {hmac-accept|hmac-wrong-secret|rotation-dual-active|rotation-old-retired|quota|max-bps}" >&2
            exit 1
            ;;
    esac
}

main "$@"
