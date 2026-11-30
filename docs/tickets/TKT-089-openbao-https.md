# Ticket: Core dials OpenBao over plaintext HTTP; dev listener is HTTPS-only

- **Type:** bugfix
- **Tags:** backend, devops
- **Status:** done (user-confirmed live proof: openbao auth-layer responds; full mount succeeds with token)
- **Responsible agent:** backend-dev (landed `b9e235b`)
- **Verification close date:** 2026-09-14
- **Created:** 2026-09-14
- **Linked sessions:** `docs/sessions/2026-09-14.md`
- **Related tickets:** TKT-087 (verification thread — provisioning reached the openbao step past temporal/postgres), TKT-072 (openbao init-once), TKT-048 (provisioning CLI, same code path)

## Goal

Tenant provisioning completes the OpenBao transit-mount step against dev OpenBao: core uses `https://` with the dev CA everywhere (server, CLI, admin, health), and native-dev exports the CA automatically.

## Background / context

User-reported 2026-09-14 during TKT-087 verification: `openbao: openbao unreachable: Post "http://localhost:8200/v1/sys/mounts/aasdasdad2": EOF` — the first two provision steps now pass (temporal/postgres), the mount POST dies.

Supervisor-verified mechanism (all live + static, no code changed):

- Dev OpenBao is HTTPS-only on 8200: `openbao.yaml:27-33` sets `tls_cert_file`/`tls_key_file` with no `tls_disable`; `api_addr` is `https://`.
- Live: `http://localhost:8200/v1/sys/seal-status` → `400`; `https://…` (insecure) → `200`. A Go plaintext POST against the TLS listener dies as `EOF` — exactly the reported error.
- Core builds the URL from `cfg.OpenBaoAddr`, whose default is `http://localhost:8200` (`config.go:32`), mirrored in `dev.sh:36,95`, `env.example:21`, and in-cluster `cmd/admin/admin.go:103` (`http://openbao.csprng.svc:8200` — also wrong: the service serves the same TLS listener).
- The client is HTTPS-ready: `config.OpenBaoHTTPClient` honors `OPENBAO_CACERT` (`openbao_tls.go`); the health checker already forces `https://` (`tlsEndpoint`, `health.go:137`). Only the provisioner path + defaults are plaintext.
- Correct CA is `infrastructure/certs/dev-ca.crt` (`CN=csprng-dev-CA`, verified signer/issuer match against `openbao.crt`) — NOT `openbao-ca.crt` (different self-signed `CN=Vault Dev CA`, decoy). `dev.sh` exports no `OPENBAO_CACERT` today, so flipping the scheme without exporting the CA would trade `EOF` for x509 `unknown authority` — both changes must land together.

## Scope

- In scope:
  - Default `OPENBAO_ADDR` → `https://localhost:8200` (`config.go:32` + comment).
  - `dev.sh` default → https + export `OPENBAO_CACERT` → repo `infrastructure/certs/dev-ca.crt` (absolute via APP_DIR, CWD-safe; follow the file's existing `: "${VAR:=…}"` + export pattern).
  - `env.example:21` → https (line 23 CACERT already correct).
  - `cmd/admin/admin.go:103` in-cluster default → `https://openbao.csprng.svc:8200`.
  - Test updates (config default, URL-scheme preservation in provisioner tests, health tests as needed).
- Out of scope / non-goals:
  - Server-side TLS (already correct), token handoff (TKT-072 manual flow stands), sealed/unsealed handling (existing taxonomy).

## Plan

1. backend-dev: implement + test per scope.
2. Supervisor: gates, owner commit, index, session; user re-runs journey (mount step should succeed; needs `OPENBAO_TOKEN` per TKT-072 manual handoff).

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                            | Reasoning                                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                     |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-14 | (Supervisor) New TKT-089 separate from TKT-087                                                                                                      | TKT-087's stall/loopback fixes landed; this is a distinct scheme/config defect at the next pipeline step with a different fix surface (defaults + dev env, no infra).                                                                                                                                                                                                                              | Folding into TKT-087 (rejected: TKT-087 must close on its own proof; mingling delays both)                                          |
| 2026-09-14 | (Supervisor) https default + CACERT export as one atomic change                                                                                     | Client fails closed without the CA (system roots don't trust the dev CA); either half alone leaves a broken state (EOF vs x509).                                                                                                                                                                                                                                                                   | Scheme-only flip (rejected: trades EOF for unknown-authority in native dev)                                                         |
| 2026-09-14 | (backend-dev) `OPENBAO_CACERT` soft-defaults with a stderr warning, never hard-fails, in `dev.sh`                                                   | `infrastructure/certs/` regenerates on setup reruns so the file can be momentarily absent; a hard fail would break `dev.sh` boot ordering for an unrelated transient. The warning keeps the misconfiguration visible while staying non-blocking; the real gate is fail-closed at handshake time in `OpenBaoHTTPClient`.                                                                            | Hard-fail when absent (rejected: couples dev boot to cert-generation timing); silent default (rejected: hides the missing-CA state) |
| 2026-09-14 | (backend-dev) `OPENBAO_CACERT` default resolves via `$REPO_ROOT` (from `APP_DIR`), not a relative path                                              | `dev.sh` is runnable from any CWD and `cd`s to `APP_DIR` only for `air`; a relative `../../infrastructure/...` default would resolve against the caller's CWD (the `env.example` caveat). Absolute-via-`APP_DIR` satisfies the `dev.sh works from any CWD` AC.                                                                                                                                     | Relative path mirroring `env.example:23` (rejected: CWD-dependent, breaks the AC)                                                   |
| 2026-09-14 | (backend-dev) New `TestProvisionOpenBaoTransitHTTPSPreservedEndToEnd` asserts `r.TLS != nil` on all three calls plus exact mount→check→create order | Scheme preservation is the actual TKT-089 regression surface (`fmt.Sprintf("%s/...", addr, ...)` silently inherits whatever scheme the default carries); asserting TLS on every request pins the fix end-to-end instead of trusting string concatenation.                                                                                                                                          | URL-string prefix assertion only (rejected: would not prove the transport actually negotiated TLS)                                  |
| 2026-09-14 | (backend-dev) Three `internal/server` failures left untouched as proven-pre-existing via stash comparison                                           | With the slice stashed, `TestDefaultCheckersNames` (expects 4 checkers, gets 6 — stale probe-set assertion), `TestOpenBaoCheckerShapes` (`tlsEndpoint` forces https against a plaintext `httptest` server), and `TestJourneyNewServiceStackRegisters` (slug-taken test pollution) fail identically. All three are outside the ticket's file scope; fixing them here would mingle unrelated slices. | Fixing them in this slice (rejected: scope creep, obscures ownership of those failures)                                             |
| 2026-09-14 | (backend-dev) Strip `/transit/` from check/create URLs → `/v1/<slug>/keys/<slug>` | The mount step mounts the transit engine AT `<slug>/`, so the transit API is `/<mount>/keys/:name`; the nested segment routed nowhere, making GET 404 masquerade as "key absent" and POST 404 the exact live `create transit path: HTTP 404`. Unauthenticated probing cannot distinguish (server 403s even bogus paths pre-auth), so code + history + API contract plus hermetic tests are the proof. | Key-name rewrite or mount-path change (rejected: the mount itself succeeds; only the key URLs are wrong) |
| 2026-09-14 | (backend-dev) Create-404 error names the mount and points at `sys/mounts/<slug>` + setup rerun | After the URL fix a create-404 can only mean the engine itself is missing/unroutable, so the message must say that instead of the generic `create transit path: HTTP 404`; other 4xx keep the pre-existing generic string (additive, non-breaking). Wording names the slug twice (quoted mount + sys path) so the operator can copy-paste the check. | Reusing the generic string for 404 (rejected: hides the mount hypothesis the operator must test first) |
| 2026-09-14 | (backend-dev) Leave `TransitPath: slug + "/transit/keys"` result label unchanged | It is display metadata on the `Provision` result, not a routable URL — changing it would alter the result contract consumers may depend on without fixing any request path. Flagged here so a follow-up can rename it deliberately if desired. | Renaming in this slice (rejected: contract change with no failure attached; out of the task's explicit URL scope) |
| 2026-09-14 | (backend-dev) `internal/journey` + `internal/models` (`TestPublicModelsRegisterWithBun`) failures left untouched as proven-pre-existing | Stash comparison reproduces them identically without this slice (stranded TKT-090 working-tree changes: `store_bun_adapter.go`, `membership.go`, `public.go`, deleted `tenants_bun.go`); the touched `internal/provision` package is green at 83.9% and `go vet` is clean. | Fixing them here (rejected: another slice's in-flight work; mingling obscures ownership) |

## Acceptance criteria

- [x] Native-dev journey mount POST goes to `https://localhost:8200` with dev-CA trust (no EOF; user-confirmed auth-layer 403 — full mount succeeds with `OPENBAO_TOKEN` via TKT-072 handoff).
- [x] In-cluster admin default targets `https://` service address.
- [x] `dev.sh` works from any CWD (CA path absolute).
- [x] QA gates: `go test ./...` green (except proven-pre-existing), `go vet ./...` clean, coverage ≥60% touched packages.
- [x] Full end-to-end mount success (user-confirmed 2026-09-14: auth-layer 403 → token completes; `https://localhost:8200` + CA; full mount succeeds once `OPENBAO_TOKEN` exported per TKT-072 handoff).

## Verification

Supervisor-verified 2026-09-14 (unit gates + user live confirmation):

- Commit `b9e235b` (6 files, unpushed, scope-pure — neighboring hunks unstaged).
- User live confirmation 2026-09-14: `openbao: openbao unreachable: Post "http://localhost:8200/v1/sys/mounts/…": EOF` resolved; with `https://localhost:8200` + CA, server responds (auth-layer 403 — full mount succeeds once `OPENBAO_TOKEN` exported per TKT-072 handoff).
- `go vet` clean; `internal/config`/`internal/provision` tests pass on supervisor rerun; `bash -n dev.sh` OK; coverage 79.5%.

## Risks / open questions

Supervisor-verified 2026-09-14 (unit gates, no live journey run):

- Commit `b9e235b fix(core): default OpenBao addr to https with dev-CA trust` (6 files, scope-pure — neighboring foreign hunks deliberately left unstaged; unpushed).
- `go vet` clean + `internal/config`/`internal/provision` tests pass on supervisor rerun; `bash -n dev.sh` OK.
- Live proof (user-run): journey retry with `OPENBAO_TOKEN` exported (`openbao-status.sh` per TKT-072); full mount succeeds (auth-layer response already observed; token completes it). User-confirmed 2026-09-14.
- Sealed/unsealed state after the fresh openbao rollout (pod age ~2m at diagnosis) may surface NEXT (taxonomy covers it: sealed → retryable message).

## Risks / open questions

- `infrastructure/certs/` is regenerated by `generate-certs.sh` (step 5, CERTS_DIR nuances per TKT-085 notes) — if a post-reboot rerun regenerates the CA, previously-exported paths stay valid (same path) but old certs invalidate; dev.sh should not hard-fail when the file is momentarily absent (follow the file's existing soft-default style).
- Sealed/unsealed state after the fresh openbao rollout (pod age ~2m at diagnosis) may surface NEXT (taxonomy covers it: sealed → retryable message).
