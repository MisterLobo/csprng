<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: OpenBao CLI — mounts, keys, and crypto operations

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, dev-tooling
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-lead (author/cutter)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`

## Goal

A Go CLI binary (`cmd/openbao`) that lets operators manage OpenBao Transit mounts, keys, and perform cryptographic operations from the command line — create/get/list/delete mounts, get/list/rotate/delete/revoke keys, and sign/verify/encrypt/decrypt/hash/verifyhash — bridging the gap between the [OpenBao Transit skill](../.hermes/skills/infrastructure/openbao-transit/SKILL.md) and day-to-day operational need.

## Background / context

The [OpenBao Transit skill](../.hermes/skills/infrastructure/openbao-transit/SKILL.md) documents the full Transit API surface: per-tenant mounts, key lifecycle, encrypt/decrypt, HMAC, and Ed25519 sign/verify. Core's `TransitClient` wraps the logical client for in-process use (blind indexes, audit-signing), but there is no command-line interface for an operator to inspect or manage mounts and keys without writing a throwaway script or using `curl` against the raw HTTP API.

The `openbao` CLI binary exists on the dev path (installed via Tilt), but invoking it requires knowing the vault token, addressing the right port, and crafting JSON bodies by hand. A purpose-built Go CLI in `cmd/openbao` would:

- Provide discoverable subcommands (`mount list`, `key rotate`, `crypto encrypt`) instead of raw `vault` flags.
- Use the same Go SDK (`github.com/openbao/openbao/api/v2`) the skill documents.
- Read `OPENBAO_ADDR` and `OPENBAO_TOKEN` from the environment, matching the existing secret-management convention.
- Serve as a thin, testable wrapper — not a parallel client implementation.

Related tickets: [TKT-060 (AI HTTP gRPC server)](TKT-060-ai-http-grpc-server.md), [TKT-016 (core dual-mode CLI)](TKT-016-core-dual-mode-cli.md).

## Scope

- In scope:
  - New `cmd/openbao` Go binary (cobra-style command tree).
  - **Mounts subcommands:** `create`, `get`, `list`, `delete` — operate on Transit mounts at arbitrary paths.
  - **Keys subcommands:** `get`, `list`, `rotate`, `delete`, `revoke` — operate on Transit keys within a named mount.
  - **Crypto subcommands:** `sign`, `verify`, `encrypt`, `decrypt`, `hash`, `verifyhash` — perform cryptographic operations through a named key in a named mount.
  - Environment-driven config (`OPENBAO_ADDR`, `OPENBAO_TOKEN`) — no hardcoded defaults beyond `http://127.0.0.1:8200`.
  - JSON output by default; `--output table` for human-readable listings.
  - Unit tests with a fake `LogicalClient` (no live server required for tests).
  - Integration tests gated on a live OpenBao (build-tagged `//go:build integration`).
- Out of scope / non-goals:
  - Re-implementing or extending the `TransitClient` in `internal/openbao` — the CLI consumes the documented SDK directly, it does not modify Core's in-process client.
  - Policy management, token management, or auth-method management — those are sys/operations outside Transit.
  - Non-Transit secret engines (KV, PKI, database) — Transit only.
  - Key import/export (`exportable` keys, `keys/:name/export` endpoint) — deferred to a follow-up ticket.
  - Batch operations or scripting mode.
  - A TUI or interactive mode.

## Implementation details

### Command tree

```
openbao
├── mount
│   ├── create <path> [--type transit] [--description <desc>]
│   ├── get <path>
│   ├── list
│   └── delete <path>
├── key
│   ├── get <mount> <name>
│   ├── list <mount>
│   ├── rotate <mount> <name>
│   ├── delete <mount> <name>
│   └── revoke <mount> <name>
└── crypto
    ├── sign <mount> <name> [--input <file>]
    ├── verify <mount> <name> <signature> [--input <file>]
    ├── encrypt <mount> <name> [--input <file>]
    ├── decrypt <mount> <name> <ciphertext>
    ├── hash [--algorithm sha2-256] [--input <file>]
    └── verifyhash <expected> [--algorithm sha2-256] [--input <file>]
```

### SDK boundary

The CLI uses `github.com/openbao/openbao/api/v2` directly via `client.Logical()` — the same import path the skill documents. It does **not** import or modify `internal/openbao.TransitClient`. The skill's "Universal TransitClient Pattern" applies to in-process Core code, not to a standalone CLI binary. The CLI is a thin arg-parsing + JSON-marshaling shell over the SDK.

### Interface boundaries

- **OpenBao Transit API** → CLI: the CLI consumes the HTTP API via the Go SDK. Boundary: the SDK's `Logical().Write()` and `Sys().ListMounts()` / `Sys().Mount()` / `Sys().Unmount()` methods.
- **CLI** → operator: stdout carries JSON results; stderr carries human-readable errors. Exit codes: `0` success, `1` operational error, `2` usage/flag error.
- **Config**: environment variables `OPENBAO_ADDR` (default `http://127.0.0.1:8200`) and `OPENBAO_TOKEN` (required — no implicit auth). No config file.

### Key types

- `aes256-gcm96` — encrypt/decrypt operations (the skill documents the hyphenated form; the underscore variant is rejected by OpenBao).
- `ed25519` — sign/verify operations.
- `hmac` / `sha2-256` — hash/verifyhash operations.

### Revocation semantics

`openbao key revoke <mount> <name>` maps to `logical.Write("{mount}/keys/{name}/revoke", nil)`. Revocation is destructive — the CLI prints a warning to stderr unless `--yes` is passed.

### Output format

All commands emit JSON to stdout by default. `--output table` produces a human-readable table for list/get operations. Crypto operations return the raw Transit response fields (`ciphertext`, `plaintext`, `signature`, `valid`, `hmac`, `sum`) as JSON.

## Plan

1. Scaffold `cmd/openbao/main.go` with cobra-style command tree (or stdlib `flag` if cobra is not already a dependency — check `go.mod` first).
2. Implement mount subcommands (`create`, `get`, `list`, `delete`) with unit tests using a fake `LogicalClient`.
3. Implement key subcommands (`get`, `list`, `rotate`, `delete`, `revoke`) with unit tests.
4. Implement crypto subcommands (`sign`, `verify`, `encrypt`, `decrypt`, `hash`, `verifyhash`) with unit tests.
5. Add integration tests (`//go:build integration`) that spin against a live OpenBao dev server.
6. Wire into the Nx workspace — ensure `nx run @csprng/openbao:build` and `nx run @csprng/openbao:test` work.
7. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./cmd/openbao/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./cmd/openbao/...`); record results in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | CLI lives in `cmd/openbao` as a standalone binary | Separation from `cmd/core` (the gRPC/HTTP server) and `cmd/admin` (b1 grant CLI) keeps the OpenBao operator tool independently buildable and testable. The skill documents the Transit API surface but no consumer needs to share a process with the CLI. | Adding to `cmd/admin` (rejected: admin CLI is already scoped to b1 grant; mixing Transit ops bloats it); adding to `cmd/core` (rejected: core is a server, not an operator tool); using the `openbao` binary directly (rejected: requires manual token handling, raw JSON, no discoverable subcommands). |
| 2026-10-19 | CLI consumes `github.com/openbao/openbao/api/v2` directly, not via `internal/openbao.TransitClient` | The skill's "Universal TransitClient Pattern" is an in-process Core convention. A standalone CLI binary has no reason to depend on Core's internal package graph. Direct SDK use keeps the CLI thin and avoids pulling Core's entire dependency tree into an operator tool. | Wrapping `internal/openbao.TransitClient` (rejected: couples the CLI to Core's internal package layout, pulls unnecessary deps, and the skill's pattern is explicitly for in-process Core code). |
| 2026-10-19 | `--output table` is opt-in; JSON is default | Scripting and automation consume JSON. Human operators can pass `--output table` for readability. This matches the principle that the machine-readable format is the default contract. | Table-first output (rejected: harder to parse in scripts, requires column alignment logic for every command). |
| 2026-10-19 | `revoke` prints a warning to stderr unless `--yes` is passed | Revocation is destructive and irreversible. The skill documents that key revocation is a control-plane safety operation. A confirmation gate prevents accidental destruction. | Always require `--yes` (rejected: too friction-heavy for scripted workflows); never warn (rejected: accidental revocation is unrecoverable). |
| 2026-10-19 | Key import/export is out of scope | Exportable keys and the `keys/:name/export` endpoint introduce key-material-handling concerns (secure transport, re-import validation) that deserve their own threat model and ticket. | Including export (rejected: scope creep, key-material security needs its own design). |

## Acceptance criteria

<!-- AC STANDARD: each AC names ONE checkable outcome with a command + expected output. -->

- [ ] **AC1:** `go build ./cmd/openbao` exits 0 and produces a binary at `bin/openbao`.
- [ ] **AC2:** `bin/openbao mount list` exits 0 and emits a JSON object with at least one key (the root transit mount or the pii mount) when `OPENBAO_ADDR` and `OPENBAO_TOKEN` point at a live OpenBao. Pass bar: `bin/openbao mount list | jq 'keys | length >= 1'` exits 0.
- [ ] **AC3:** `bin/openbao mount create test-transit --type transit` exits 0; subsequent `bin/openbao mount get test-transit` returns `"type": "transit"` in its JSON.
- [ ] **AC4:** `bin/openbao mount delete test-transit` exits 0; subsequent `bin/openbao mount get test-transit` exits non-zero (404 or equivalent).
- [ ] **AC5:** `bin/openbao key list <mount>` exits 0 and emits a JSON array of key names.
- [ ] **AC6:** `bin/openbao key rotate <mount> <name>` exits 0; subsequent `bin/openbao key get <mount> <name>` shows `latest_version` incremented by 1.
- [ ] **AC7:** `bin/openbao key revoke <mount> <name> --yes` exits 0; subsequent `bin/openbao key get <mount> <name>` shows the key as deleted/disabled.
- [ ] **AC8:** `bin/openbao crypto encrypt <mount> <name> --input <file>` exits 0 and emits JSON with a `ciphertext` field.
- [ ] **AC9:** `bin/openbao crypto decrypt <mount> <name> <ciphertext>` exits 0 and the `plaintext` field matches the original file content.
- [ ] **AC10:** `bin/openbao crypto sign <mount> <name> --input <file>` exits 0 and emits JSON with a `signature` field starting with `vault:v1:`.
- [ ] **AC11:** `bin/openbao crypto verify <mount> <name> <signature> --input <file>` exits 0 and emits JSON with `"valid": true`.
- [ ] **AC12:** `bin/openbao crypto hash --input <file>` exits 0 and emits JSON with a `sum` field containing a hex-encoded SHA-256 digest.
- [ ] **AC13:** `bin/openbao crypto verifyhash <expected-sum> --input <file>` exits 0 and emits JSON with `"valid": true` when the digest matches.
- [ ] **AC14:** `go test ./cmd/openbao/... -coverprofile=coverage.out` exits 0 with coverage ≥ 60%.
- [ ] **AC15:** `go vet ./cmd/openbao/...` exits 0 with no findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | --- | --- | --- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
go build ./cmd/openbao                                    → exit 0, bin/openbao produced
bin/openbao mount list                                    → exit 0, JSON with ≥1 mount
bin/openbao mount create test-transit --type transit      → exit 0
bin/openbao mount get test-transit                         → exit 0, "type":"transit"
bin/openbao mount delete test-transit                      → exit 0
bin/openbao key rotate <mount> <name>                     → exit 0, latest_version incremented
bin/openbao crypto sign/verify/encrypt/decrypt/hash     → exit 0, correct fields
go test ./cmd/openbao/... -coverprofile=coverage.out      → exit 0, coverage ≥ 60%
go vet ./cmd/openbao/...                                  → exit 0, no findings
```

## Files touched (TKT-279)

| File | Change | Commit |
| --- | --- | --- |
| *(populated at implementation time)* | | |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| | | | |

## Risks / open questions

- **Cobra dependency:** the CLI tree is cleaner with `spf13/cobra`, but the repo may not already depend on it. If cobra is not in `go.mod`, the implementation should use stdlib `flag` with subcommand dispatch, or cobra must be added as a new dependency. The implementer should check `go.mod` first and record the decision.
- **Token handling:** `OPENBAO_TOKEN` is required. The CLI must not fall back to any token file or implicit auth. If the token is unset, the CLI exits with code 2 and a clear error message.
- **Integration test venue:** integration tests need a live OpenBao. The dev cluster (Tilt) runs OpenBao on port 8200. Integration tests should be build-tagged and skipped unless `OPENBAO_INTEGRATION=1` is set.
- **`revoke` vs `delete`:** OpenBao Transit has both `keys/:name/revoke` (destroys all versions) and `keys/:name` (soft-delete / latest version). The CLI exposes both as separate subcommands. The skill documents `revoke` but `delete` may map to different API behavior — the implementer must verify the exact endpoint semantics and record any discrepancy in the decision log.
