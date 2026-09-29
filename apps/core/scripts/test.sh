#!/bin/bash
# test.sh — the core:test gate: provision the RLS venue, then run the Go
# suite hermetically. TKT-172 increment 1.
#
# THE CONTRACT, and the reason this is a file rather than a string in
# project.json. Three properties have to be visible and reviewable, and all
# three are about what must NOT happen quietly.
#
#   1. The Go suite ALWAYS runs. A venue that could not be provisioned is
#      the RLS lane's problem to report, in the lane's own words — it names
#      the database, the measured reasons, the destructive steps of the
#      chain and the remediation. Replacing that with this script's vaguer
#      error would lose the diagnosis; skipping the suite would lose the
#      gate. So the exit code of this script is the exit code of `go test`,
#      always, and provisioning failure is printed but not fatal.
#
#   2. The gate NEVER goes green for a reason it cannot show. There is no
#      skip here, no fallback DSN, no "tests disabled" branch, and the lane's
#      own CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE opt-in is deliberately NOT set
#      by this script. If the venue is unreachable or unarmed, `go test`
#      exits non-zero and so does `nx run core:test`. A gate that is green
#      because it could not run is the failure mode this ticket exists to
#      end.
#
#   3. The suite runs with a HERMETIC environment (see below), so its result
#      is a property of the committed tree and not of whoever ran it.
#
# WHY HERMETIC, MEASURED NOT ASSUMED. Nx loads `.env` files into every task
# it runs (the 29-file precedence list in
# https://nx.dev/docs/guides/tips-n-tricks/define-environment-variables),
# and apps/core/.env is a developer-local file: untracked, mode 0600,
# ignored by the root .gitignore:56. So `npx nx run core:test` inherited a
# local dev-runtime config that `go test ./...` at a clean shell never sees,
# and three internal/provision tests failed on it — VALKEY_TLS_CA was set to
# a path relative to apps/core (../../infrastructure/certs/dev-ca.crt),
# which resolves from the project root and NOT from a package directory,
# which is where `go test` runs each package:
#     --- FAIL: TestProvisionValkeyPrefixTLSSuccess
#         valkey tls ca: VALKEY_TLS_CA: read ../../infrastructure/certs/dev-ca.crt:
#         open ../../infrastructure/certs/dev-ca.crt: no such file or directory
# A gate whose verdict flips on an untracked file is not a gate: the same
# commit would be green on one machine and red on another, and a developer
# would "fix" it by editing their own .env. Nx does provide
# NX_LOAD_DOT_ENV_FILES=false, and it does work for `nx run` in 23.2.0
# (verified), but requiring it as a prefix would make this a two-part
# command and would leave `nx run-many` / `nx affected` / CI still loading
# it. Sanitising here keeps `npx nx run core:test` a single command that is
# correct on its own, and leaves every other target's dotenv behaviour
# untouched.
#
# ENV PRECEDENCE. An explicit operator setting always wins for the VENUE:
# if CSPRNG_RLS_TEST_DATABASE_URL is already in the environment, this
# script neither overwrites it nor assumes the provisioned venue is the one
# that will be tested — naming a venue is the operator's call, and the lane
# measures whatever they named. When it is NOT set, the venue this script
# provisions is the venue the suite runs against. Note this precedence is
# applied BEFORE the environment is scrubbed, so the operator's venue
# survives hermeticity.
set -euo pipefail

PROVISION="${PROVISION_SCRIPT:-scripts/provision-rls-venue.sh}"

printf '==> core:test — provisioning the RLS venue (CREATE-only, idempotent)\n'
provision_out=""
provision_rc=0
provision_out="$(bash "$PROVISION")" || provision_rc=$?
if [ -n "$provision_out" ]; then
  printf '%s\n' "$provision_out"
fi

venue_dsn="${CSPRNG_RLS_TEST_DATABASE_URL:-}"

if [ "$provision_rc" -eq 0 ]; then
  if [ -n "$venue_dsn" ]; then
    printf '==> core:test — CSPRNG_RLS_TEST_DATABASE_URL is already set in the environment;\n'
    printf '    keeping the operator-named venue and not overwriting it with the provisioned one.\n'
  else
    # Read the KEY=VALUE contract line back out of the provisioning script's
    # stdout. A plain line, matched literally — nothing is eval'd, and a
    # value containing shell metacharacters is inert here.
    while IFS= read -r line; do
      case "$line" in
        CSPRNG_RLS_TEST_DATABASE_URL=*) venue_dsn="${line#*=}" ;;
      esac
    done <<< "$provision_out"
    printf '==> core:test — RLS venue armed: %s\n' "${venue_dsn:-<none>}"
  fi
else
  printf '==> core:test — VENUE PROVISIONING DID NOT COMPLETE (exit %d).\n' "$provision_rc" >&2
  printf '    The Go suite still runs, and the RLS lane will refuse with its own diagnosis.\n' >&2
  printf '    That refusal is the correct result: an unmeasured lane must not report green.\n' >&2
fi

# ---------------------------------------------------------------------------
# Hermetic environment
# ---------------------------------------------------------------------------
#
# An ALLOWLIST, not a denylist. A denylist would have to enumerate every
# variable a developer's .env might carry, and the next one added would leak
# back in silently — the same shape as a guard that falls behind the thing it
# guards, which rls_integration_test.go calls out about hand-written table
# lists. An allowlist fails closed: a variable nobody thought about is absent
# rather than present, and the test that needs it fails loudly and says so.
#
# Grouped by why each is here. PATH/HOME/TMPDIR are the minimum a shell and
# the Go toolchain need; the GO* group is the toolchain; the CC/CXX group is
# cgo; LANG/TZ/USER/LOGNAME/SHELL are locale and identity. Nothing here is
# application configuration, and that is the point — apps/core/.env sets
# DATABASE_URL, OPENBAO_ADDR, NATS_URL, VALKEY_* and friends, and none of
# them is an input the committed Go suite is entitled to depend on.
#
# MAINTENANCE: a test that genuinely needs an environment variable gets it
# added here, with the reason in this list. Do not add a prefix or a glob.
GATE_ENV=(
  PATH HOME TMPDIR USER LOGNAME SHELL LANG LC_ALL TZ
  GOPATH GOCACHE GOMODCACHE GOPROXY GOSUMDB GONOSUMDB GONOPROXY
  GOFLAGS GOTOOLCHAIN GOOS GOARCH GOWORK GOMAXPROCS
  CGO_ENABLED CC CXX CGO_CFLAGS CGO_CXXFLAGS CGO_LDFLAGS
)

gate_env_args=()
for var in "${GATE_ENV[@]}"; do
  if [ -n "${!var:-}" ]; then
    gate_env_args+=("$var=${!var}")
  fi
done

# The RLS pair is appended explicitly rather than inherited: it is the one
# piece of application configuration the gate is *supposed* to carry, and it
# is set above from a measured venue, never from a fallback.
if [ -n "$venue_dsn" ]; then
  gate_env_args+=("CSPRNG_RLS_TEST_DATABASE_URL=$venue_dsn")
  gate_env_args+=("CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1")
fi

printf '==> core:test — go test ./... -count=1 (hermetic env: %d vars)\n\n' "${#gate_env_args[@]}"

# -count=1 defeats Go's own build/test cache. The suite is a measurement of
# a live PostgreSQL cluster; serving a memoised result from an earlier venue
# is a result measured somewhere else. Same reason core:test is uncached at
# the Nx level (see project.json).
#
# `env -i` scrubs everything not on the allowlist above; `exec` means this
# script's exit status IS the suite's, with nothing after it able to mask it.
if [ "${#gate_env_args[@]}" -eq 0 ]; then
  echo "core:test — refusing to run: the hermetic environment is empty, so `go` would be unreachable." >&2
  echo "  PATH is mandatory and was not set in the environment Nx handed this task." >&2
  exit 1
fi
exec env -i "${gate_env_args[@]}" go test ./... -count=1
