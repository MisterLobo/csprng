#!/bin/sh
# TKT-207k dev-only coturn config carrier (R2, R4). The TURN static-auth
# secret is a runtime input from Secret csprng-turn-secret / key
# static-auth-secret; it is never a committed literal. Fail closed before
# touching the config if the value is unset or empty, then render it and
# hand off to turnserver. No secret is printed to stdout or stderr.
set -eu

: "${CSPRNG_TURN_SECRET:?CSPRNG_TURN_SECRET is required; provision Secret csprng-turn-secret/static-auth-secret before tilt up}"

config=/etc/coturn/turnserver.conf

# Idempotent across container restarts: drop a previously rendered line
# before appending the current runtime value.
if [ -f "$config" ]; then
    filtered=$(mktemp)
    grep -v '^static-auth-secret=' "$config" > "$filtered" || true
    cat "$filtered" > "$config"
    rm -f "$filtered"
fi

printf 'static-auth-secret=%s\n' "$CSPRNG_TURN_SECRET" >> "$config"

exec turnserver -c "$config"
