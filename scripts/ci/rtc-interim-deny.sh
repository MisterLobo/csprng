#!/usr/bin/env bash
# rtc-interim-deny.sh — Interim RTC enforcement scanner (TKT-207a AC28-AC46)
#
# Scans the repository for violations of the ADR-022 D4 interim-build rule.
# Exit codes: 0 = clean, 1 = finding, other = tool error.
#
# Usage:
#   bash scripts/ci/rtc-interim-deny.sh              # scan the repo
#   bash scripts/ci/rtc-interim-deny.sh --root <dir> # scan another tree
#
# There is NO blanket allow or exemption switch. This script is the enforcement
# mechanism for G-INTERIM-RTC-ENFORCEMENT.

set -euo pipefail

# --- Argument parsing ---
SCAN_ROOT=""
while [[ $# -gt 0 ]]; do
    case "$1" in
        --root)
            if [[ $# -lt 2 ]]; then
                echo "ERROR: --root requires a directory argument" >&2
                exit 2
            fi
            SCAN_ROOT="$2"
            shift 2
            ;;
        --root=*)
            SCAN_ROOT="${1#--root=}"
            shift
            ;;
        *)
            echo "ERROR: unknown argument: $1" >&2
            exit 2
            ;;
    esac
done

# --- Resolve scan root ---
if [[ -z "$SCAN_ROOT" ]]; then
    # No args: scan the repo (directory containing this script's parent)
    SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    SCAN_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
fi

if [[ ! -d "$SCAN_ROOT" ]]; then
    echo "ERROR: scan root is not a directory: $SCAN_ROOT" >&2
    exit 2
fi

# --- Locate allowlist files ---
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

ENV_ALLOWLIST="$REPO_ROOT/testdata/rtc/interim-env-allowlist.txt"
IMPORT_ALLOWLIST="$REPO_ROOT/testdata/rtc/interim-import-allowlist.txt"

if [[ ! -f "$ENV_ALLOWLIST" ]]; then
    echo "ERROR: env allowlist not found: $ENV_ALLOWLIST" >&2
    exit 2
fi

if [[ ! -f "$IMPORT_ALLOWLIST" ]]; then
    echo "ERROR: import allowlist not found: $IMPORT_ALLOWLIST" >&2
    exit 2
fi

# --- Findings counter ---
FINDINGS=0

# --- Helper: report a finding ---
report() {
    local severity="$1"
    local file="$2"
    local line="$3"
    local message="$4"
    echo "[$severity] $file:$line: $message"
    FINDINGS=$((FINDINGS + 1))
}

# --- Check 1: Deny canonical L1 key-module identities ---
# These are always denied regardless of allowlist state.
check_l1_denylist() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    # csprng_crypto::l1 (Rust)
    if [[ "$file" == *.rs ]]; then
        if grep -nE 'csprng_crypto::l1|csprng_crypto\s*::\s*l1' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "canonical L1 key-module identity: csprng_crypto::l1"
            done < <(grep -nE 'csprng_crypto::l1|csprng_crypto\s*::\s*l1' "$file" 2>/dev/null)
        fi
    fi

    # @csprng/crypto/l1 (web/TypeScript)
    if [[ "$file" == *.ts ]] || [[ "$file" == *.tsx ]] || [[ "$file" == *.js ]] || [[ "$file" == *.mjs ]]; then
        if grep -nE '@csprng/crypto/l1|@csprng/crypto\s*/\s*l1' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "canonical L1 key-module identity: @csprng/crypto/l1"
            done < <(grep -nE '@csprng/crypto/l1|@csprng/crypto\s*/\s*l1' "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 2: Deny grouped imports reaching l1 ---
# use csprng_crypto::{l1, ...} or import { l1 } from '@csprng/crypto'
check_grouped_import() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        # use csprng_crypto::{l1, ...} or use csprng_crypto::{..., l1, ...}
        if grep -nE 'use\s+csprng_crypto\s*::\s*\{[^}]*\bl1\b' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "grouped import reaching l1"
            done < <(grep -nE 'use\s+csprng_crypto\s*::\s*\{[^}]*\bl1\b' "$file" 2>/dev/null)
        fi
    fi

    if [[ "$file" == *.ts ]] || [[ "$file" == *.tsx ]] || [[ "$file" == *.js ]] || [[ "$file" == *.mjs ]]; then
        # import { l1 } from '@csprng/crypto' or import { l1 as x } from '@csprng/crypto'
        if grep -nE "import\s*\{[^}]*\bl1\b[^}]*\}\s*from\s*['\"]@csprng/crypto" "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "grouped import reaching l1"
            done < <(grep -nE "import\s*\{[^}]*\bl1\b[^}]*\}\s*from\s*['\"]@csprng/crypto" "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 3: Deny crate/package alias followed by .l1 ---
# use csprng_crypto as c; c::l1 or import crypto from '@csprng/crypto'; crypto.l1
check_alias_l1() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        # use csprng_crypto as <alias>; then <alias>::l1
        # This is a simplified check: look for alias patterns
        if grep -nE 'use\s+csprng_crypto\s+as\s+\w+' "$file" >/dev/null 2>&1; then
            # Extract alias name and check for alias::l1 usage
            while IFS= read -r line; do
                local lineno alias_name
                lineno=$(echo "$line" | cut -d: -f1)
                alias_name=$(echo "$line" | sed -nE 's/.*use\s+csprng_crypto\s+as\s+(\w+).*/\1/p')
                if [[ -n "$alias_name" ]]; then
                    if grep -nE "${alias_name}\s*::\s*l1" "$file" >/dev/null 2>&1; then
                        while IFS= read -r match; do
                            local match_lineno
                            match_lineno=$(echo "$match" | cut -d: -f1)
                            report DENY "$relpath" "$match_lineno" "crate alias followed by .l1: ${alias_name}::l1"
                        done < <(grep -nE "${alias_name}\s*::\s*l1" "$file" 2>/dev/null)
                    fi
                fi
            done < <(grep -nE 'use\s+csprng_crypto\s+as\s+\w+' "$file" 2>/dev/null)
        fi
    fi

    if [[ "$file" == *.ts ]] || [[ "$file" == *.tsx ]] || [[ "$file" == *.js ]] || [[ "$file" == *.mjs ]]; then
        # import * as crypto from '@csprng/crypto'; crypto.l1
        # or import { l1 as x } from '@csprng/crypto'
        if grep -nE "import\s+\*\s+as\s+\w+\s+from\s*['\"]@csprng/crypto" "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno alias_name
                lineno=$(echo "$line" | cut -d: -f1)
                alias_name=$(echo "$line" | sed -nE "s|.*import\s+\*\s+as\s+(\w+)\s+from\s*['\"]@csprng/crypto.*|\1|p")
                if [[ -n "$alias_name" ]]; then
                    if grep -nE "${alias_name}\.l1" "$file" >/dev/null 2>&1; then
                        while IFS= read -r match; do
                            local match_lineno
                            match_lineno=$(echo "$match" | cut -d: -f1)
                            report DENY "$relpath" "$match_lineno" "package alias followed by .l1: ${alias_name}.l1"
                        done < <(grep -nE "${alias_name}\.l1" "$file" 2>/dev/null)
                    fi
                fi
            done < <(grep -nE "import\s+\*\s+as\s+\w+\s+from\s*['\"]@csprng/crypto" "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 4: Deny renamed re-export reaching l1 ---
# pub use csprng_crypto::l1 as something_else
check_renamed_reexport() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        if grep -nE 'pub\s+use\s+csprng_crypto\s*::\s*l1\s+as\s+\w+' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "renamed re-export reaching l1"
            done < <(grep -nE 'pub\s+use\s+csprng_crypto\s*::\s*l1\s+as\s+\w+' "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 5: Deny package-root-then-.l1 member access ---
# csprng_crypto.l1 (without ::) or @csprng/crypto.l1
check_package_root_l1() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        # csprng_crypto.l1 (dot access, not ::)
        if grep -nE 'csprng_crypto\.l1' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "package-root-then-.l1 member access"
            done < <(grep -nE 'csprng_crypto\.l1' "$file" 2>/dev/null)
        fi
    fi

    if [[ "$file" == *.ts ]] || [[ "$file" == *.tsx ]] || [[ "$file" == *.js ]] || [[ "$file" == *.mjs ]]; then
        # @csprng/crypto.l1 (dot access in import path)
        if grep -nE "@csprng/crypto\.l1" "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "package-root-then-.l1 member access"
            done < <(grep -nE "@csprng/crypto\.l1" "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 6: Deny unresolvable imports ---
# Any import that references a module not in the allowlist and not a
# known std/core/external crate fails closed.
check_unresolvable_import() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        # Extract use statements and check against allowlist
        # This is a simplified check: look for use statements that reference
        # csprng_crypto but not in the allowlist
        if grep -nE '^\s*use\s+csprng_crypto' "$file" >/dev/null 2>&1; then
            # Check if this specific import is in the allowlist
            while IFS= read -r line; do
                local lineno import_path
                lineno=$(echo "$line" | cut -d: -f1)
                import_path=$(echo "$line" | sed -nE 's/.*use\s+(csprng_crypto[^{]*).*/\1/p' | tr -d ' ')
                if [[ -n "$import_path" ]]; then
                    # Check if this import path is in the allowlist
                    if ! grep -qF "$import_path" "$IMPORT_ALLOWLIST" 2>/dev/null; then
                        report DENY "$relpath" "$lineno" "unresolvable import: $import_path"
                    fi
                fi
            done < <(grep -nE '^\s*use\s+csprng_crypto' "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 7: Deny unlisted environment names ---
# Every env::var("NAME") or process.env.NAME must be in the env allowlist.
check_env_names() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        # env::var("NAME") or env::var_os("NAME")
        if grep -nE 'env::var(_os)?\(' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno env_name
                lineno=$(echo "$line" | cut -d: -f1)
                env_name=$(echo "$line" | sed -nE 's/.*env::var(_os)?\("([^"]+)".*/\2/p')
                if [[ -n "$env_name" ]]; then
                    if ! grep -qxF "$env_name" "$ENV_ALLOWLIST" 2>/dev/null; then
                        report DENY "$relpath" "$lineno" "unlisted environment name: $env_name"
                    fi
                fi
            done < <(grep -nE 'env::var(_os)?\(' "$file" 2>/dev/null)
        fi
    fi

    if [[ "$file" == *.ts ]] || [[ "$file" == *.tsx ]] || [[ "$file" == *.js ]] || [[ "$file" == *.mjs ]]; then
        # process.env.NAME
        if grep -nE 'process\.env\.[A-Z_][A-Z0-9_]*' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno env_name
                lineno=$(echo "$line" | cut -d: -f1)
                env_name=$(echo "$line" | sed -nE 's/.*process\.env\.([A-Z_][A-Z0-9_]*).*/\1/p')
                if [[ -n "$env_name" ]]; then
                    if ! grep -qxF "$env_name" "$ENV_ALLOWLIST" 2>/dev/null; then
                        report DENY "$relpath" "$lineno" "unlisted environment name: $env_name"
                    fi
                fi
            done < <(grep -nE 'process\.env\.[A-Z_][A-Z0-9_]*' "$file" 2>/dev/null)
        fi
    fi
}

# --- Check 8: Deny computed environment names ---
# env::var(format!(...)) or process.env[key]
check_computed_env() {
    local file="$1"
    local relpath="${file#$SCAN_ROOT/}"

    if [[ "$file" == *.rs ]]; then
        # env::var with a non-literal argument (format!, concat!, etc.)
        if grep -nE 'env::var(_os)?\s*\(\s*(format!|concat!|&)' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "computed environment name"
            done < <(grep -nE 'env::var(_os)?\s*\(\s*(format!|concat!|&)' "$file" 2>/dev/null)
        fi
    fi

    if [[ "$file" == *.ts ]] || [[ "$file" == *.tsx ]] || [[ "$file" == *.js ]] || [[ "$file" == *.mjs ]]; then
        # process.env[key] or process.env[`${prefix}_KEY`]
        if grep -nE 'process\.env\[' "$file" >/dev/null 2>&1; then
            while IFS= read -r line; do
                local lineno
                lineno=$(echo "$line" | cut -d: -f1)
                report DENY "$relpath" "$lineno" "computed environment name"
            done < <(grep -nE 'process\.env\[' "$file" 2>/dev/null)
        fi
    fi
}

# --- Main scan ---
echo "Scanning RTC surface under: $SCAN_ROOT"
echo "Env allowlist: $ENV_ALLOWLIST"
echo "Import allowlist: $IMPORT_ALLOWLIST"
echo ""

# Define scan roots
SCAN_DIRS=(
    "$SCAN_ROOT/apps/signal/src"
    "$SCAN_ROOT/apps/web/src"
    "$SCAN_ROOT/infrastructure"
)

# Also scan tracked env files
ENV_FILES=(
    "$SCAN_ROOT/apps/signal/.env"
    "$SCAN_ROOT/apps/signal/env.example"
    "$SCAN_ROOT/apps/web/.env"
    "$SCAN_ROOT/apps/web/env.example"
)

# Determine if we're scanning the repo or a custom root
# If the ADR paths don't exist under the root, scan all source files under the root
SCAN_ALL=false
if [[ ! -d "$SCAN_ROOT/apps/signal/src" ]] && [[ ! -d "$SCAN_ROOT/apps/web/src" ]] && [[ ! -d "$SCAN_ROOT/infrastructure" ]]; then
    SCAN_ALL=true
fi

if [[ "$SCAN_ALL" == "true" ]]; then
    # Custom root (e.g., deny fixtures): scan all source files under the root
    # All checks apply (env names, imports, L1 denylist, etc.)
    while IFS= read -r -d '' file; do
        check_l1_denylist "$file"
        check_grouped_import "$file"
        check_alias_l1 "$file"
        check_renamed_reexport "$file"
        check_package_root_l1 "$file"
        check_unresolvable_import "$file"
        check_env_names "$file"
        check_computed_env "$file"
    done < <(find "$SCAN_ROOT" -type f \( -name '*.rs' -o -name '*.ts' -o -name '*.tsx' -o -name '*.js' -o -name '*.mjs' \) -print0 2>/dev/null)
else
    # Repo root: scan ADR-named paths
    # L1 denylist and import checks apply to all scanned source files.
    # Env name checks apply only to RTC paths (apps/signal/src/rtc/** and
    # apps/web/src/**/rtc/**) per ADR-022 D4: "Every environment lookup or
    # manifest key in the scanned RTC surface must be on that list."
    for dir in "${SCAN_DIRS[@]}"; do
        if [[ -d "$dir" ]]; then
            while IFS= read -r -d '' file; do
                check_l1_denylist "$file"
                check_grouped_import "$file"
                check_alias_l1 "$file"
                check_renamed_reexport "$file"
                check_package_root_l1 "$file"
                check_unresolvable_import "$file"
                # Env name checks only in RTC paths
                if [[ "$file" == "$SCAN_ROOT/apps/signal/src/rtc/"* ]] || [[ "$file" == "$SCAN_ROOT/apps/web/src/"*"/rtc/"* ]]; then
                    check_env_names "$file"
                    check_computed_env "$file"
                fi
            done < <(find "$dir" -type f \( -name '*.rs' -o -name '*.ts' -o -name '*.tsx' -o -name '*.js' -o -name '*.mjs' \) -print0 2>/dev/null)
        fi
    done
fi

# Scan env files — only check env vars that are referenced in RTC source paths.
# This avoids flagging non-RTC env vars (PORT, GRPC_PORT, etc.) that are not
# part of the RTC surface. The RTC surface is apps/signal/src/rtc/** and
# apps/web/src/**/rtc/** per ADR-022 D4.
RTC_ENV_VARS=()
if [[ "$SCAN_ALL" == "false" ]]; then
    # Collect env var names from RTC source files
    for rtc_dir in "$SCAN_ROOT/apps/signal/src/rtc" "$SCAN_ROOT/apps/web/src"; do
        if [[ -d "$rtc_dir" ]]; then
            while IFS= read -r -d '' file; do
                if [[ "$file" == *.rs ]]; then
                    while IFS= read -r match; do
                        env_name=$(echo "$match" | sed -nE 's/.*env::var(_os)?\("([^"]+)".*/\2/p')
                        if [[ -n "$env_name" ]]; then
                            RTC_ENV_VARS+=("$env_name")
                        fi
                    done < <(grep -oE 'env::var(_os)?\("[^"]+"\)' "$file" 2>/dev/null)
                fi
            done < <(find "$rtc_dir" -type f -name '*.rs' -print0 2>/dev/null)
        fi
    done
fi

for file in "${ENV_FILES[@]}"; do
    if [[ -f "$file" ]]; then
        # Extract env var names and check against allowlist
        while IFS= read -r line; do
            # Skip comments and empty lines
            [[ "$line" =~ ^[[:space:]]*# ]] && continue
            [[ -z "${line// }" ]] && continue
            # Extract NAME= or NAME: value
            if [[ "$line" =~ ^([A-Z_][A-Z0-9_]*)= ]] || [[ "$line" =~ ^([A-Z_][A-Z0-9_]*): ]]; then
                local_name="${BASH_REMATCH[1]}"
                # Only check env vars that are referenced in RTC source files
                if [[ "$SCAN_ALL" == "true" ]] || [[ " ${RTC_ENV_VARS[*]} " == *" $local_name "* ]]; then
                    if ! grep -qxF "$local_name" "$ENV_ALLOWLIST" 2>/dev/null; then
                        relpath="${file#$SCAN_ROOT/}"
                        report DENY "$relpath" "0" "unlisted environment name in env file: $local_name"
                    fi
                fi
            fi
        done < "$file"
    fi
done

# --- Summary ---
echo ""
if [[ $FINDINGS -gt 0 ]]; then
    echo "RESULT: $FINDINGS finding(s) — DENIED"
    exit 1
else
    echo "RESULT: clean — no findings"
    exit 0
fi
