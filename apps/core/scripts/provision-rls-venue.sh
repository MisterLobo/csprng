#!/bin/bash
# provision-rls-venue.sh — CREATE-ONLY, IDEMPOTENT provisioning of the
# dedicated RLS integration-test venue. TKT-172 increment 1.
#
# WHY THIS EXISTS. `internal/db/rls_integration_test.go` refuses to run
# unless a venue is NAMED and ARMED (CSPRNG_RLS_TEST_DATABASE_URL +
# CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1), and that venue has to be a
# NOSUPERUSER, non-BYPASSRLS role that OWNS the database — a stock dev
# superuser connection can never be qualified, because PostgreSQL does not
# evaluate policies for rolsuper / rolbypassrls at all. So the lane is red
# by default and `go test ./...` is red by default, and until a human runs
# the two CREATE statements by hand the QA gate that AGENTS.md:123-130
# mandates cannot be executed through Nx. This script makes that a single
# reproducible step.
#
# WHAT IT DOES. Ensures two objects EXIST — a NOSUPERUSER NOBYPASSRLS LOGIN
# role, and a database that role owns — and emits the two env vars that arm
# the lane. On a venue that already exists it is a no-op.
#
# WHAT IT WILL NEVER DO, and why this is a script rather than a one-liner.
# The lane applies the whole committed migration chain, and six of its steps
# are irreversible (rls_integration_test.go's censusNonEmptyTables
# enumerates them: a whole-table tenants rewrite, a DELETE, two DROP
# COLUMNs, nine ALTER COLUMN ... TYPE UUID USING rewrites, and the
# opaque_records erasure). A provisioning step that could un-apply, rewrite
# or clear that state would be able to destroy a database nobody named —
# which is the exact accident TKT-194 is a postmortem of. So the verb set
# here is closed: SELECT and CREATE, and nothing else. There is no DROP, no
# TRUNCATE, no ALTER, no DELETE, no grant and no revoke anywhere in this
# file, and the reserved-name guard below refuses rather than creating over
# a database that is in use. `grep -nEi 'drop|truncate|alter|delete|revoke'`
# on this file returns only the prose in these comments.
#
# CREATES NOTHING THAT IS NOT A TEST VENUE. The reserved-name guard rejects
# the shared dev databases by name, so an over-eager environment variable
# cannot turn this into a way to make a working database writable by a
# second role.
#
# A FAILURE HERE IS REPORTED, NEVER ABSORBED. This script exits non-zero and
# says why. Its caller (scripts/test.sh) does NOT stop: it runs the Go suite
# anyway, so the lane's own refusal — which names the venue, the measured
# reasons and the remediation — is what the gate reports. A gate that goes
# green because provisioning was skipped would be the exact failure this
# whole area of work exists to prevent, and so would a gate that swapped
# the lane's precise diagnosis for this script's vaguer one.
#
# USAGE. Standalone (what a human or a CI step runs):
#     bash scripts/provision-rls-venue.sh
# As part of the gate:
#     npx nx run core:test
#
# Env (all optional; the defaults are the dev-cluster venue measured on
# 2026-09-29, where role csprngtest_app is NOSUPERUSER/NOBYPASSRLS/LOGIN
# and owns database csprngtest_app on trust auth):
#   CSPRNG_RLS_TEST_ADMIN_DATABASE_URL  superuser DSN used for the two
#     CREATEs. Default
#     postgres://csprng:csprng-dev@localhost:5432/postgres?sslmode=require
#     — csprng-dev is not a secret introduced here: it is the committed
#     DEV-ONLY bootstrap credential of this repo
#     (infrastructure/kustomize/infra/percona/role-init.sql:27-34 says so
#     in a comment, infrastructure/scripts/postgres-role-status.sh:9,36
#     defaults to it, and the k8s manifests use it). Override it for any
#     other venue; the password is never printed and never reaches argv.
#   CSPRNG_RLS_TEST_ROLE     role name     (default csprngtest_app)
#   CSPRNG_RLS_TEST_DATABASE database name (default csprngtest_app)
#
# The role is created with NO password, which is correct for a venue the
# server trusts (local trust auth) and is NOT sufficient for one that does
# not. This script does not attempt to set or rotate a password: doing so
# means putting a credential on a command line, and the honest failure mode
# for a venue that needs one is the lane's own "ping the named RLS test DB"
# refusal naming the venue. Wiring venue credentials is a CI-environment
# concern and is recorded as such on TKT-172.
#
# Exit codes: 0 provisioned-or-already-present, 2 bad configuration (unsafe
# identifier, reserved database name, unparseable DSN, missing psql), 1 the
# server refused a CREATE or could not be reached.
set -euo pipefail

ROLE_NAME="${CSPRNG_RLS_TEST_ROLE:-csprngtest_app}"
DB_NAME="${CSPRNG_RLS_TEST_DATABASE:-csprngtest_app}"
ADMIN_URL="${CSPRNG_RLS_TEST_ADMIN_DATABASE_URL:-postgres://csprng:csprng-dev@localhost:5432/postgres?sslmode=require}"

# Databases this script refuses to create, by name. `csprng` and
# `csprngtest` are the shared dev databases — a prior session applied the
# destructive migration chain to csprngtest by accident and that is an open
# item; nothing here should ever be pointed at either. The rest are
# infrastructure databases that are in use. The guard is on the DATABASE
# name because that is the object the chain rewrites.
readonly RESERVED_DATABASES="csprng csprngtest postgres temporal temporal_visibility template0 template1"

# die MESSAGE [CODE] — MESSAGE only is ever printed; CODE is consumed as the
# exit status and must not leak into the text (an earlier `$*` did exactly
# that and printed the status as a trailing digit).
die() {
  printf 'provision-rls-venue: %s\n' "$1" >&2
  exit "${2:-2}"
}

# booleanish VALUE — true for the ways a PostgreSQL boolean or libpq flag can
# arrive as text. Needed because `bool || text` renders as true/false while
# `SELECT bool` renders as t/f, and both appear in this script's queries.
booleanish() {
  case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')" in
    t | true | yes | on | 1) return 0 ;;
    *) return 1 ;;
  esac
}

# --- configuration guards ------------------------------------------------
#
# Identifiers are interpolated into SQL below, so they are constrained to
# the unquoted-identifier charset rather than escaped. Same guard shape as
# infrastructure/scripts/postgres-role-status.sh:46-52.
for ident in "$ROLE_NAME" "$DB_NAME"; do
  if ! printf '%s' "$ident" | grep -qE '^[a-z_][a-z0-9_]*$'; then
    die "'$ident' is not a safe SQL identifier; refusing to interpolate. Use ^[a-z_][a-z0-9_]*\$."
  fi
done

for reserved in $RESERVED_DATABASES; do
  if [ "$DB_NAME" = "$reserved" ]; then
    die "CSPRNG_RLS_TEST_DATABASE='$DB_NAME' is a reserved in-use database name; refusing. Point it at a dedicated scratch database — the migration chain is destructive."
  fi
done

command -v psql >/dev/null 2>&1 || die "psql is not on PATH; install the PostgreSQL client (no provisioning was attempted)."

# --- admin DSN -> libpq environment --------------------------------------
#
# The DSN is the interface, because the lane is addressed by DSN too. But
# psql is invoked with NO connection arguments at all — every value below is
# exported and read by libpq — so the admin password never appears in this
# process's argv, where any other local user could read it, and never in
# any message this script prints.
urldecode() {
  local s="$1" out=""
  while [[ "$s" == *%* ]]; do
    out+="${s%%%*}"
    s="${s#*%}"
    out+="$(printf "\x${s:0:2}")"
    s="${s:2}"
  done
  printf '%s' "$out$s"
}

case "$ADMIN_URL" in
  postgres://*) url_rest="${ADMIN_URL#postgres://}" ;;
  postgresql://*) url_rest="${ADMIN_URL#postgresql://}" ;;
  *://*) die "CSPRNG_RLS_TEST_ADMIN_DATABASE_URL has scheme ${ADMIN_URL%%://*}://; only postgres:// and postgresql:// are accepted." ;;
  *) die "CSPRNG_RLS_TEST_ADMIN_DATABASE_URL is not a postgres:// URL; a libpq keyword/value string cannot be read safely here, so the DSN form is required." ;;
esac

url_query=""
if [[ "$url_rest" == *\?* ]]; then
  url_query="${url_rest#*\?}"
  url_rest="${url_rest%%\?*}"
fi
url_db="${url_rest#*/}"
url_hostport="${url_rest%%/*}"
[ "$url_hostport" = "$url_rest" ] && die "CSPRNG_RLS_TEST_ADMIN_DATABASE_URL has no database component; name the maintenance database (e.g. postgres) to connect to."

url_userinfo="${url_hostport%@*}"
url_hostport="${url_hostport#*@}"
[ "$url_userinfo" = "$url_hostport" ] && url_userinfo=""

# userinfo -> user + password. The two shapes are postgres://u:p@host and
# postgres://u@host, and they must be told apart by LOOKING for the colon:
# `${var#*:}` on a colon-free string matches nothing and returns the string
# unchanged, so a naive split would set PGPASSWORD to the USERNAME. The
# colon-free form is legal and is the one a CI secret-injection layer tends
# to produce (`postgres://role@host/db` + PGPASSWORD from the environment),
# so it is supported, with the password then taken from the ambient
# PGPASSWORD rather than invented.
if [ -z "$url_userinfo" ]; then
  die "CSPRNG_RLS_TEST_ADMIN_DATABASE_URL carries no user; a CREATEROLE-capable superuser is required to provision the venue."
elif [[ "$url_userinfo" == *:* ]]; then
  PGUSER="$(urldecode "${url_userinfo%%:*}")"
  PGPASSWORD="$(urldecode "${url_userinfo#*:}")"
else
  PGUSER="$(urldecode "$url_userinfo")"
  PGPASSWORD="${PGPASSWORD:-}"
fi

PGHOST="$(urldecode "${url_hostport%%:*}")"
PGPORT="5432"
if [[ "$url_hostport" == *:* ]]; then
  PGPORT="${url_hostport##*:}"
fi
PGDATABASE="$(urldecode "$url_db")"
PGSSLMODE="require"
for param in ${url_query//&/ }; do
  case "$param" in
    sslmode=*) PGSSLMODE="${param#sslmode=}" ;;
  esac
done

export PGHOST PGPORT PGUSER PGPASSWORD PGDATABASE PGSSLMODE

# -tAX: tuples only, unaligned, no header, so the SELECTs below read as a
# single bare value and an empty result is an empty string. ON_ERROR_STOP=1
# turns a failing statement into a non-zero exit instead of a warning.
psql_q() { psql -tAX -v ON_ERROR_STOP=1 -c "$1"; }

# --- reachability --------------------------------------------------------
#
# A separate check from the CREATEs so the failure message can say which
# of the two problems it is: no server, or a server that will not let this
# role create. Both are reported, neither is worked around.
if ! psql_q 'SELECT 1' >/dev/null 2>&1; then
  die "cannot reach PostgreSQL at ${PGHOST}:${PGPORT} as ${PGUSER} — check the Tilt/postgres port-forward, or set CSPRNG_RLS_TEST_ADMIN_DATABASE_URL. No provisioning was attempted and the test suite will still run." 1
fi

CREATED=0
FOUND=0

printf 'provision-rls-venue: target %s@%s:%s/%s (admin superuser %s)\n' \
  "$ROLE_NAME" "$PGHOST" "$PGPORT" "$DB_NAME" "$PGUSER"

# --- role ----------------------------------------------------------------
#
# CREATE ROLE has no IF NOT EXISTS, so the guard is a SELECT. The race
# between the check and the CREATE is not closed, and does not need to be:
# this provisions a per-developer scratch venue, not a cluster-wide object.
role_attrs="$(psql_q "SELECT rolcanlogin||' '||rolsuper||' '||rolbypassrls FROM pg_roles WHERE rolname = '${ROLE_NAME}'")"

if [ -n "$role_attrs" ]; then
  FOUND=$((FOUND + 1))
  canlogin="${role_attrs%% *}"
  rest="${role_attrs#* }"
  is_super="${rest%% *}"
  is_bypass="${rest##* }"
  printf '  role     %-24s found existing (login=%s superuser=%s bypassrls=%s)\n' \
    "$ROLE_NAME" "$canlogin" "$is_super" "$is_bypass"
  # Measured and reported, never fixed. An unqualified role is corrected by
  # ALTER ROLE, which this script does not do; the lane's own guard refuses
  # on it with the measured rolname and the remediation, and that refusal
  # is more informative than anything invented here.
  #
  # booleanish, not `= "t"`: the query above concatenates boolean columns, and
  # PostgreSQL renders those as the words `true`/`false`, not the psql display
  # shorthand `t`/`f`. Comparing against "t" would make this warning
  # unreachable — verified on the dev cluster, and it is the only thing this
  # script does when the venue is misconfigured, so a silent miss here would
  # be a silent miss everywhere.
  if booleanish "$is_super" || booleanish "$is_bypass"; then
    printf 'provision-rls-venue: WARNING — the existing role is NOT qualified for RLS isolation evidence\n' >&2
    printf '  (rolsuper=%s rolbypassrls=%s). PostgreSQL never evaluates a policy for a superuser or a\n' "$is_super" "$is_bypass" >&2
    printf '  BYPASSRLS role, so a green run there is not isolation evidence. This script will not\n' >&2
    printf '  ALTER the role to fix it; the lane refuses with the full diagnosis. Provision it as:\n' >&2
    printf '    CREATE ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS;\n' "$ROLE_NAME" >&2
  fi
else
  psql_q "CREATE ROLE ${ROLE_NAME} LOGIN NOSUPERUSER NOBYPASSRLS" >/dev/null \
    || die "CREATE ROLE ${ROLE_NAME} refused by the server; the connecting role needs CREATEROLE. Nothing else was attempted." 1
  CREATED=$((CREATED + 1))
  printf '  role     %-24s CREATED (LOGIN NOSUPERUSER NOBYPASSRLS)\n' "$ROLE_NAME"
fi

# --- database ------------------------------------------------------------
#
# OWNER, not just "a database": the chain's DDL is executed as the connecting
# role, so a venue the role does not own aborts 42501 halfway through and
# leaves a partial schema behind a ledger that claims success. CREATE
# DATABASE has no IF NOT EXISTS either, same guard.
db_owner="$(psql_q "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = '${DB_NAME}'")"

if [ -n "$db_owner" ]; then
  FOUND=$((FOUND + 1))
  printf '  database %-24s found existing (owner %s)\n' "$DB_NAME" "$db_owner"
  if [ "$db_owner" != "$ROLE_NAME" ]; then
    printf 'provision-rls-venue: WARNING — database %s is owned by %s, not %s.\n' "$DB_NAME" "$db_owner" "$ROLE_NAME" >&2
    printf '  The chain runs as the connecting role, so it will abort 42501 on a venue it does not own.\n' >&2
    printf '  This script will not ALTER the owner; re-provision on a fresh database instead:\n' >&2
    printf '    CREATE DATABASE <new_name> OWNER %s;\n' "$ROLE_NAME" >&2
  fi
else
  # Not in a transaction, not IF NOT EXISTS: psql -c sends one statement
  # and libpq autocommits, which is what CREATE DATABASE requires.
  psql_q "CREATE DATABASE ${DB_NAME} OWNER ${ROLE_NAME}" >/dev/null \
    || die "CREATE DATABASE ${DB_NAME} OWNER ${ROLE_NAME} refused by the server; the connecting role needs CREATEDB. Nothing was applied to any database." 1
  CREATED=$((CREATED + 1))
  printf '  database %-24s CREATED (owner %s)\n' "$DB_NAME" "$ROLE_NAME"
fi

printf 'provision-rls-venue: created=%d found=%d (created + found = 2 objects)\n' "$CREATED" "$FOUND"

# --- arm the lane --------------------------------------------------------
#
# The last two lines are a CONTRACT, not decoration: scripts/test.sh reads
# the DSN back out of stdout to export it for the Go suite. They are bare
# KEY=VALUE lines for that reason — greppable, diffable, and not eval'd.
# No password appears here: the venue role authenticates by trust (see the
# header), and the lane redacts passwords out of its own messages anyway
# (rls_integration_test.go's redactDSN).
venue_dsn="postgres://${ROLE_NAME}@${PGHOST}:${PGPORT}/${DB_NAME}?sslmode=${PGSSLMODE}"
printf '\nArm the RLS lane with:\n'
printf '  export %s=%s\n' "CSPRNG_RLS_TEST_DATABASE_URL" "$venue_dsn"
printf '  export %s=1\n' "CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL"
printf 'CSPRNG_RLS_TEST_DATABASE_URL=%s\n' "$venue_dsn"
printf 'CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1\n'
