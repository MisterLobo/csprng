#!/bin/bash
# postgres-role-status.sh - Ops drift detector for the TKT-196 dev DB role state.
# READ-ONLY: SELECT on pg_roles/pg_tables only, writes nothing, prints no
# secrets (PGPASSWORD travels via env, never argv, never echoed).
# Matches the existing openbao-status.sh convention (set -euo pipefail,
# NAMESPACE default, kubectl-exec-free host path via the Tilt port-forward).
# Usage: infrastructure/scripts/postgres-role-status.sh
#   Env: PGHOST (default localhost), PGPORT (default 5432), PGUSER (default
#     csprng), PGDATABASE (default csprng), PGPASSWORD (default csprng-dev,
#     dev-only parity with the committed dev manifests), APP_ROLE (default
#     csprng_app), EXPECTED_OWNER (default csprng — see below).
#   Exit 0 = declared state holds. Exit 1 = DRIFT (role attributes wrong,
#     owner moved, protected table missing, bootstrap superuser gone).
#   Exit 2 = probe error (DB unreachable, bad ROLE name).
# CI-ready: env-driven, no Tilt dependency — wire into a preflight step once
# a pipeline exists (no CI in repo today); Tilt wiring is in Tiltfile next to
# `openbao-token` so the UI goes red on drift.
#
# PRE-SWAP STANCE (why absence is not red): the app role does not exist until
# the Plan 6 swap window, and EXPECTED_OWNER is `csprng` until that slice
# flips it to `csprng_app`. A check that is red-by-design trains everyone to
# ignore red (same ground as the no-"does a superuser exist" rule), so an
# absent app role reports NOT PROVISIONED and exits 0 — while an owner that
# moved EARLY, or a bootstrap role that lost superuser, exits 1 today.
set -euo pipefail

NAMESPACE="${NAMESPACE:-csprng}"
APP_ROLE="${APP_ROLE:-csprng_app}"
# Flip to `csprng_app` in the Plan 6 swap slice (with the DSN move); until
# then the tables are bootstrap-owned and that is the declared expectation.
EXPECTED_OWNER="${EXPECTED_OWNER:-csprng}"
PGHOST="${PGHOST:-localhost}"
PGPORT="${PGPORT:-5432}"
PGUSER="${PGUSER:-csprng}"
PGDATABASE="${PGDATABASE:-csprng}"
export PGPASSWORD="${PGPASSWORD:-csprng-dev}"

if ! printf '%s' "$APP_ROLE" | grep -qE '^[a-z_][a-z0-9_]*$'; then
  echo "Error: APP_ROLE '$APP_ROLE' is not a safe identifier; refusing to interpolate." >&2
  exit 2
fi
if ! printf '%s' "$EXPECTED_OWNER" | grep -qE '^[a-z_][a-z0-9_]*$'; then
  echo "Error: EXPECTED_OWNER '$EXPECTED_OWNER' is not a safe identifier; refusing to interpolate." >&2
  exit 2
fi

PSQL=(psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d "$PGDATABASE" -tAX -v ON_ERROR_STOP=1)

if ! "${PSQL[@]}" -c 'select 1' >/dev/null 2>&1; then
  echo "Error: postgres unreachable at $PGHOST:$PGPORT as $PGUSER (need the Tilt postgres port-forward?)." >&2
  exit 2
fi

echo "=== Postgres Role Status (namespace: $NAMESPACE, db: $PGDATABASE) ==="

FAIL=0

# 1. Bootstrap role retained superuser for ops (Decision log 2026-09-27).
BOOT="$( "${PSQL[@]}" -c "select rolsuper from pg_roles where rolname = 'csprng'" 2>/dev/null || true )"
if [ "$BOOT" = "t" ]; then
  echo "bootstrap csprng: rolsuper=t (retained for ops, expected)"
else
  echo "DRIFT: bootstrap csprng rolsuper='$BOOT', want t (ops escape hatch missing)" >&2
  FAIL=1
fi

# 2. App role attributes — asserted only if the role exists (pre-swap: absent).
#
# The VERDICT is computed in SQL and returns a SINGLE boolean column, so
# psql renders it `t`/`f` — the same shape check 1 compares against. The
# earlier form concatenated the four attributes with `||` and compared the
# result to the literal `f/f/t/t`. That could never match: `boolean || text`
# casts each boolean to its FULL text form, so the concatenation yields
# `false/false/true/true`, and the check reported DRIFT on a correctly
# provisioned role. `f/f/t/t` is psql's rendering of a lone boolean COLUMN,
# not of a concatenated expression — which is why check 1, selecting one
# bare boolean, was always right. A permanently-red control is not a
# control: it trains every reader to ignore the red, which is the exact
# ground the "no superuser exists" rule was rejected on.
#
# Display is a separate query in psql's own table format, so the operator
# sees the attributes without this script re-deriving a rendering.
ROLE_DRIFT="$( "${PSQL[@]}" -c "select rolsuper or rolbypassrls or not rolcreatedb or not rolcanlogin from pg_roles where rolname = '$APP_ROLE'" 2>/dev/null || true )"
if [ -z "$ROLE_DRIFT" ]; then
  echo "app role $APP_ROLE: NOT PROVISIONED (pre-swap expected; setup-local.sh step 6b / Plan 6 window provisions it)"
else
  echo "app role $APP_ROLE attributes (rolsuper/rolbypassrls/rolcreatedb/rolcanlogin):"
  "${PSQL[@]/-tAX/}" -c "select rolsuper, rolbypassrls, rolcreatedb, rolcanlogin from pg_roles where rolname = '$APP_ROLE'" 2>/dev/null || true
  if [ "$ROLE_DRIFT" = "t" ]; then
    echo "DRIFT: app role $APP_ROLE is not NOSUPERUSER NOBYPASSRLS CREATEDB LOGIN" >&2
    FAIL=1
  fi
fi

# 3. Protected-table owners equal the declared expectation.
for tbl in memberships invitations opaque_records; do
  OWNER="$( "${PSQL[@]}" -c "select tableowner from pg_tables where schemaname = 'public' and tablename = '$tbl'" 2>/dev/null || true )"
  if [ -z "$OWNER" ]; then
    echo "DRIFT: public.$tbl missing in database $PGDATABASE" >&2
    FAIL=1
  elif [ "$OWNER" = "$EXPECTED_OWNER" ]; then
    echo "owner public.$tbl = $OWNER (expected)"
  else
    echo "DRIFT: owner public.$tbl = '$OWNER', want '$EXPECTED_OWNER'" >&2
    FAIL=1
  fi
done

if [ "$FAIL" -ne 0 ]; then
  echo "RESULT: DRIFT — see lines above." >&2
  exit 1
fi
echo "RESULT: OK — declared role state holds (expected owner: $EXPECTED_OWNER)."
