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
# role, and a database that role owns — plus, inside that database, the
# extensions the committed schema needs at CREATE-CONSTRAINT time, and emits
# the two env vars that arm the lane. On a venue that already exists and
# already carries those extensions it is a no-op.
#
# WHY THE EXTENSION STEP EXISTS (TKT-213 AC 4). Extensions are PER-DATABASE,
# so a database created HERE is born without `btree_gist`, and the bookings
# single-winner invariant cannot then be created at all: GiST has no native
# operator class for `uuid`, `bookings.provider_id` is `UUID`
# (000021_entity_id_uuid_convergence.up.sql:43-44), and the failure arrives as
# `42704 data type uuid has no default operator class for access method
# "gist"` AT THE CONSTRAINT rather than at an extension step. Two committed
# sites already install it idempotently for their own paths — the migration
# chain (000030's leading `CREATE EXTENSION IF NOT EXISTS "btree_gist"`) and
# `models.ensureTenantExtensions` for every materialised tenant — but neither
# runs on a venue whose FIRST action is the bare EXCLUDE clause (an operator
# applying the constraint by hand, or a future tool that renders it without
# the extension step). Installing it here is defence in depth for exactly that
# path, at the only moment when the database is known to exist and to be
# owned by a role that may install it. Design authority: ADR-007
# `Amendment 2026-10-04` §M5, which names this script as one of the two
# install sites.
#
# WHAT IT WILL NEVER DO, and why this is a script rather than a one-liner.
# The lane applies the whole committed migration chain, and six of its steps
# are irreversible (rls_integration_test.go's censusNonEmptyTables
# enumerates them: a whole-table tenants rewrite, a DELETE, two DROP
# COLUMNs, nine ALTER COLUMN ... TYPE UUID USING rewrites, and the
# opaque_records erasure). A provisioning step that could un-apply, rewrite
# or clear that state would be able to destroy a database nobody named —
# which is the exact accident TKT-194 is a postmortem of. So the verb set
# here is closed: SELECT, CREATE ROLE, CREATE DATABASE and CREATE EXTENSION,
# and nothing else. There is no DROP, no TRUNCATE, no ALTER, no DELETE, no
# grant and no revoke anywhere in this file, and the reserved-name guard below
# refuses rather than creating over a database that is in use.
# `grep -nEi 'drop|truncate|alter|delete|revoke'` on this file returns only the
# prose in these comments and in the remediation messages this script PRINTS —
# never an executable statement. (Corrected 2026-10-04 while adding the
# extension step: the claim as written said "comments", and three pre-existing
# remediation printf lines also match. The substance — no such verb is ever
# executed — is unchanged.)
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
# server refused a CREATE or could not be reached. A refused EXTENSION install
# is deliberately NOT a non-zero exit — see the step's own comment — and is
# reported on stderr plus one greppable stdout line instead.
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

# Extensions every venue database must carry. PER-DATABASE scope is the whole
# reason this list is here: an extension installed in one database is invisible
# to every other, so a venue created by this script needs its own install even
# when the cluster already has one.
#
# `btree_gist` and nothing else, on purpose. It is the extension the committed
# schema needs AT THE MOMENT A CONSTRAINT IS CREATED — GiST has no native
# operator class for `uuid` or for `text`, and `bookings.provider_id` is
# `UUID NOT NULL` (000021:43-44), so `EXCLUDE USING gist (provider_id WITH =,
# …)` has no operator class to bind to and cannot be created at all. It
# supplies `uuid_ops`; the range term (`tstzrange(…) WITH &&`) is core GiST
# and needs nothing (range_ops lives in pg_catalog), recorded so a future
# reader does not go looking for a range extension or assume the exclusion
# needs btree_gist end to end. ADR-007 amendment §M4–§M5.
#
# TRUSTED, MEASURED, NOT ASSUMED. `btree_gist` is offered at 1.8 with
# superuser=f and trusted=t, so a NOSUPERUSER role that OWNS the database may
# install it — which is the venue role by construction, and is why the
# statement below is issued AS the venue role rather than as the connecting
# superuser: no privilege escalation, no admin-DSN step, nothing granted and
# nothing revoked. The probe for that fact is
# `pg_available_extension_versions` (one row per version), NOT
# `pg_available_extensions`, which has no `trusted` column at all on PG 18.4
# and errors with `column "trusted" does not exist` — TKT-213's correction,
# kept here so the next reader does not reintroduce the wrong one.
readonly REQUIRED_TRUSTED_EXTENSIONS="btree_gist"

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
# infrastructure/scripts/postgres-role-status.sh:46-52. The extension names
# join that guard even though they are literals in this file rather than
# environment input: the guard is this file's invariant about interpolation,
# and an extension added to REQUIRED_TRUSTED_EXTENSIONS later is then covered
# by it for free instead of by remembering. The unquoted list is deliberately
# word-split.
for ident in "$ROLE_NAME" "$DB_NAME" $REQUIRED_TRUSTED_EXTENSIONS; do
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

# --- required extensions, installed AS THE VENUE OWNER --------------------
#
# AFTER the database block, never before: an extension is per-database, so
# there is nothing to install into until this database exists, and the
# statement must be issued from INSIDE it. A role attempting CREATE EXTENSION
# from a database it does not own is refused with a hint that names a
# privilege ("Must have CREATE privilege on current database") rather than
# the actual mistake, which is the wrong database — so the hint's wording is
# never quoted back as the diagnosis below.
#
# AS THE VENUE ROLE, not as the connecting superuser. `btree_gist` is
# measured trusted (superuser=f, trusted=t), so the role that OWNS this
# database may install it while remaining NOSUPERUSER; doing it as the admin
# would put a superuser action in the venue's provisioning for no gain, and
# would make the extension's ownership a fact about the admin rather than
# about the venue.
#
# SCOPED CREDENTIALS. psql is still invoked with no connection arguments and
# reads libpq's environment, but PGUSER/PGDATABASE are the venue's and
# PGPASSWORD is REMOVED rather than blanked: the admin password must not be
# offered to the venue's authentication path even by accident. The venue role
# is created with no password at all (see the header), so this connection
# carries no credential — which a server whose pg_hba demands one would refuse.
# That refusal could NOT be reproduced on either cluster reachable here (the
# pgtest pod configures scram-sha-256 and still accepted a passwordless role),
# so it is recorded as a conditional below, not as a measured fact.
psql_venue() { env -u PGPASSWORD PGUSER="$ROLE_NAME" PGDATABASE="$DB_NAME" psql -tAX -v ON_ERROR_STOP=1 -c "$1"; }

# extension_warning EXT — the one honest diagnosis of a failed install, with
# the measured requirements and the two committed sites that install the same
# extension without this script. Printed to stderr AND echoed on stdout in a
# greppable single line, because scripts/test.sh relays stdout and a warning
# that only reaches stderr is a warning a CI log may never show.
extension_warning() {
  printf 'provision-rls-venue: WARNING — extension %s is NOT installed in database %s.\n' "$1" "$DB_NAME" >&2
  printf '  Either this connection was refused, or %s does not hold CREATE on database %s. The\n' "$ROLE_NAME" "$DB_NAME" >&2
  printf '  role is created with NO password, so a server whose pg_hba demands a credential\n' >&2
  printf '  cannot be reached from here at all. Both are prerequisites; neither is guessed at:\n' >&2
  printf '    has_database_privilege('%s','%s','CREATE')\n' "$ROLE_NAME" "$DB_NAME" >&2
  printf '  The venue is provisioned and usable; this is reported, never absorbed. The committed\n' >&2
  printf '  schema still installs the same extension idempotently on its first application —\n' >&2
  printf '  migrations/000030_bookings_slot_exclusion.up.sql (CREATE EXTENSION IF NOT EXISTS) and\n' >&2
  printf '  models.ensureTenantExtensions for every materialised tenant schema — so the bookings\n' >&2
  printf '  exclusion constraint is reachable through both of those. What is NOT covered without\n' >&2
  printf '  it is a bare application of the EXCLUDE clause as a venue first action, which fails\n' >&2
  printf '  42704 "data type uuid has no default operator class for access method gist".\n' >&2
  printf '%s: NOT INSTALLED on %s (see warning above)\n' "$1" "$DB_NAME"
}

EXT_PRESENT=0
EXT_MISSING=0

for ext in $REQUIRED_TRUSTED_EXTENSIONS; do
  # Measured BEFORE, so the report distinguishes an install from a no-op
  # instead of claiming work it did not do. An unreadable catalog is a failed
  # install, not an absent one.
  if ! ext_before="$(psql_venue "SELECT extversion FROM pg_extension WHERE extname = '${ext}'")"; then
    EXT_MISSING=$((EXT_MISSING + 1))
    extension_warning "$ext"
    continue
  fi

  # Already there: the statement is not issued at all. Postgres has no ADD
  # CONSTRAINT IF NOT EXISTS, which is why the codebase name-probes
  # pg_constraint before re-adding a constraint (models.ensureTenantChecks);
  # the same probe-then-act shape is used here rather than inventing a second
  # idempotency idiom. Skipping the statement is not only cheaper — on a
  # database this role does not OWN, CREATE EXTENSION is refused even when the
  # extension is present, and warning about a MISSING extension there would be
  # a falsehood about a database that has it. pg_extension is world-readable,
  # so this probe needs no privilege the venue role might lack.
  if [ -n "$ext_before" ]; then
    EXT_PRESENT=$((EXT_PRESENT + 1))
    printf '  extension %-24s found existing (%s)\n' "$ext" "$ext_before"
    continue
  fi

  # IF NOT EXISTS closes the window between this probe and the CREATE, which is
  # the same unclosed race the role guard above documents: two provisions of
  # one venue at once must not collide. Verified against the server, not
  # assumed: re-issuing it verbatim emits `NOTICE: extension "btree_gist"
  # already exists, skipping` and `CREATE EXTENSION`, changing nothing. The
  # name is quoted exactly as the chain (000030) and the Go renderer
  # (models.createExtensionSQL) quote it, so the three sites stay textually
  # comparable.
  if ! psql_venue "CREATE EXTENSION IF NOT EXISTS \"${ext}\"" >/dev/null; then
    EXT_MISSING=$((EXT_MISSING + 1))
    extension_warning "$ext"
    continue
  fi

  # Re-read rather than assume: a CREATE that reported success and left
  # nothing in pg_catalog would be a silent hole, and the only way to know is
  # to read it back.
  if ! ext_after="$(psql_venue "SELECT extversion FROM pg_extension WHERE extname = '${ext}'")" || [ -z "$ext_after" ]; then
    EXT_MISSING=$((EXT_MISSING + 1))
    extension_warning "$ext"
    continue
  fi

  EXT_PRESENT=$((EXT_PRESENT + 1))
  printf '  extension %-24s INSTALLED (%s, installed by the database owner)\n' "$ext" "$ext_after"
done

printf 'provision-rls-venue: extensions required=%d present=%d (per-database — each database needs its own)\n' \
  "$((EXT_PRESENT + EXT_MISSING))" "$EXT_PRESENT"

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
