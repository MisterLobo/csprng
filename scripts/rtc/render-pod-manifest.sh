#!/usr/bin/env bash
# Renders the coturn proof pod manifest with a chosen static-auth-secret set.
# Used by turn-lifecycle-proof.sh for the rotation proofs (AC75/AC76).
# Usage: render_pod_manifest <secret-1> [secret-2]   -> writes to stdout
# Exit 0 = rendered, 3 = bad arguments.

set -euo pipefail

NAMESPACE="csprng-turn-proof"
TOTAL_QUOTA=10
MAX_BPS=1000000

secret_1="${1:-}"
secret_2="${2:-}"

if [[ -z "$secret_1" ]]; then
    echo "ERROR: at least one secret required" >&2
    exit 3
fi

# dual-active when a second secret is supplied, single otherwise
# Each secret line carries the 4-space indent of the turnserver.conf block.
# The ConfigMap name is FIXED (coturn-config): the proof script deletes the
# pod before re-applying, so a stable volume reference keeps the pod spec
# unchanged across secret rotations.
if [[ -n "$secret_2" ]]; then
    secret_line="    static-auth-secret=${secret_1}
    static-auth-secret=${secret_2}"
else
    secret_line="    static-auth-secret=${secret_1}"
fi
config_name="coturn-config"

cat <<EOF
apiVersion: v1
kind: Namespace
metadata:
  name: ${NAMESPACE}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: ${config_name}
  namespace: ${NAMESPACE}
data:
  turnserver.conf: |
    listening-port=3479
    listening-ip=0.0.0.0
    use-auth-secret
${secret_line}
    realm=localhost
    total-quota=${TOTAL_QUOTA}
    max-bps=${MAX_BPS}
    no-tls
    no-dtls
---
apiVersion: v1
kind: Pod
metadata:
  name: coturn-proof
  namespace: ${NAMESPACE}
spec:
  containers:
  - name: coturn
    image: coturn/coturn:4.18.0-r0@sha256:bbefd3e1fdfdc0d58770fe01b581fd8b00d9f3a5580d00acb77cf719a6bc78e3
    command: ["turnserver", "-c", "/etc/turnserver.conf", "-v"]
    ports:
    - containerPort: 3479
    volumeMounts:
    - name: config
      mountPath: /etc/turnserver.conf
      subPath: turnserver.conf
  volumes:
  - name: config
    configMap:
      name: ${config_name}
EOF
