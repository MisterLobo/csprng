# Ticket: OpenBao init-once — persistent raft, init/unseal ceremony, idempotent engine enables

- **Type:** feature
- **Tags:** devops, security, backend
- **Status:** in-progress
- **Responsible agent:** security (ceremony design), devops-deploy (implement), backend-dev (provisioner slice), devops-doc (docs slice)
- **Created:** 2026-09-10
- **Linked sessions:** `docs/sessions/2026-09-10.md`
- **Related tickets:** TKT-071 (tilt-down survival; openbao excluded there), TKT-048 (provision-slug), TKT-040 (adopt workloads)

## Goal

When OpenBao starts it initializes exactly once: first start performs `operator init` and enables the `transit/` and `secret/` (KVv2) engines; every later start (pod restart, `tilt down`/`up`) skips init, unseals from stored keys, skips already-enabled engines, and preserves all data.

## Background / context

User-directed ("init the Transit and KVv2 engines only once"). Supervisor-verified current state:

- OpenBao runs `-dev` (RAM, auto-unseal, random root token per start; no `VAULT_DEV_ROOT_TOKEN_ID`): every restart wipes mounts, keys, and the token (`openbao.yaml:9-12,45-49`). "Once" is unachievable on RAM — persistence is prerequisite, not scope creep.
- Nothing enables any engine today: `provisionOpenBaoTransit` (`provisioner.go:249-299`) POSTs key creation straight at `{slug}/transit/keys/{slug}`, assuming a per-slug transit mount that no manifest/script ever creates → broken on fresh servers. `admin.go:100` lists `v1/secret/metadata`, assuming a KVv2 mount at `secret/` that is likewise never enabled.
- Token drift: `.env` carries static `VAULT_TOKEN` (gitignored, local-only) while provisioner (`provisioner.go:250`) and admin (`admin.go:283`) read `OPENBAO_TOKEN` — and neither survives a `-dev` restart anyway.
- No runtime transit encrypt/decrypt exists yet (only provision-time key creation) — live consumers are the CLIs; future runtime use inherits whatever ceremony lands here.

## Scope

- In scope:
  - OpenBao server mode with raft file storage on new `openbao-data` PVC (1Gi, in `infrastructure/kustomize/data/` — tilt-down safe per TKT-071 rule).
  - Init/unseal/enable logic that runs on every pod start with once-only effects: `operator init` (single-node Shamir 1×1) iff uninitialized → unseal key + initial root token into K8s Secret `openbao-init`; unseal iff sealed; `transit/` + `secret/` (kv-v2) enable-if-missing (check `secrets list`, skip present).
  - Per-slug transit mounts stay provision-time (slugs don't exist at openbao start): add mount-enable step to `provision-slug` (`POST /v1/sys/mounts/{slug}` `{"type":"transit"}`, treat "path is already in use" as OK) + unit test.
  - Root-token propagation for dev: `setup-local.sh` reads `openbao-init` secret post-init and ensures `OPENBAO_TOKEN=<token>` in gitignored `apps/core/.env` (create-or-update single line; leave `VAULT_TOKEN` untouched).
  - Docs: README storage table row, developer-setup openbao section (init-once semantics, sealed/uninitialized error reading per TKT-048:95), token-export docs.
- Out of scope / non-goals:
  - Prod HA (multi-node raft, KMS auto-unseal, Shamir >1) — dev single-node only, documented as such.
  - `VAULT_TOKEN` vs `OPENBAO_TOKEN` unification beyond the `.env` line (flagged, not owned here).
  - KV content seeding (engines enabled empty; tenants seed via provision-slug).
  - Changing provisioner's per-slug key layout (`{slug}/transit/keys/{slug}` stays; shared `transit/` per key-hierarchy-lifecycle coexists for tenant paths).

## Plan

1. security: ceremony spec (init/unseal/token-custody RBAC, mount set, sidecar-vs-wrapper mechanism pick, failure taxonomy sealed/uninitialized/unreachable) — returns spec, no manifests.
2. devops-deploy (from spec): raft config + PVC + Deployment rework + init logic + setup wiring (parallel with 3).
3. backend-dev (parallel with 2): provision-slug mount-enable + test.
4. devops-doc (parallel with 2–3): docs per scope.
5. Supervisor: static verification (kustomize builds, PVC counts, `bash -n`/`shellcheck` if present, `go test` provision package, prettier), owner commits, session. Live proof (pod restart + tilt cycle, no re-init, data intact) is user-run (sudo).

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                        | Reasoning                                                                                                                                                                                                                                               | Alternatives rejected (and why)                                                                                                                                                                       |
| ---------- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-10 | (Supervisor) Persistence (raft + PVC) is in-scope prerequisite, not creep                                       | "Only once" is undefinable on `-dev` RAM: every start is a first start. Raft file on a TKT-071-rule PVC makes init-once meaningful across pod restarts and tilt cycles.                                                                                 | Idempotent-enable on `-dev` (rejected: enables would still run every start against a wiped server; "once" would be a lie plus token churn stays)                                                      |
| 2026-09-10 | (Supervisor) Enable-if-missing is the "only once" semantic (not run-once objects)                               | Init logic runs every pod start (covers unseal-after-restart); effects are once-only via status checks. Run-once Jobs miss pod restarts that Tilt never sees.                                                                                           | K8s Job gated to first apply (rejected: pod restart reseals raft with nobody to unseal)                                                                                                               |
| 2026-09-10 | (Supervisor) Single-node Shamir 1×1, keys in K8s Secret `openbao-init`, dev-only                                | Matches the single-pod dev posture everywhere else in the overlay; KMS auto-unseal is prod machinery with account/cost surface. Secret RBAC scoped to openbao SA + setup script.                                                                        | KMS/transit auto-unseal now (rejected: prod-grade overkill for localhost dev) / unseal key in repo/env file (rejected: key material in files, even gitignored, normalizes the wrong posture)          |
| 2026-09-10 | (Supervisor) Mount set at start: shared `transit/` + `secret/` kv-v2; per-slug transit mounts at provision time | Start-time set reconciles both consumers found in code (`admin.go:100` needs `secret/`; lifecycle needs shared `transit/`); per-slug mounts can't exist before slugs do, so they belong to provision-slug (check-then-create, mirroring its key logic). | All-transit-mounts-at-start (rejected: impossible — slugs unknown) / per-slug-only, no shared mounts (rejected: breaks admin KV listing + lifecycle tenant paths)                                     |
| 2026-09-10 | (Supervisor) Token propagation via setup script → gitignored `apps/core/.env`, `OPENBAO_TOKEN` line only        | Provisioner + admin both read `OPENBAO_TOKEN`; `.env` is gitignored so a script-managed line can't leak; `VAULT_TOKEN` left alone (unknown consumers).                                                                                                  | Baking token into manifests (rejected: secret material in applied YAML) / manual export-only (rejected: breaks on every re-init; friction invites hardcoding)                                         |
| 2026-09-10 | (devops-deploy) Deployment + external PVC, not StatefulSet, for raft persistence                                | Keeps existing Service/selectors untouched; single replica + out-of-band PVC (TKT-071 pattern) gives tilt-down survival without selector churn.                                                                                                         | StatefulSet (rejected: selector churn for zero gain at single replica)                                                                                                                                |
| 2026-09-10 | (devops-deploy) Liveness lenient, readiness seal-gated (`sealedcode=503`)                                       | Default-coded liveness would restart sealed pods and fight the sidecar unseal loop; only process death restarts now, seal state surfaces via readiness.                                                                                                 | Keeping default probe codes (rejected: kubelet fights the unseal loop)                                                                                                                                |
| 2026-09-10 | (devops-deploy) Sidecar data mount `readOnly`, limits 100m/64Mi over 10m/32Mi requests                          | Satisfies "owns no raft writes" while allowing the anti-split-brain emptiness probe; headroom avoids OOMKill of the CLI during init bursts.                                                                                                             | RW mount (rejected: sidecar must not write raft) / limits=requests (rejected: no burst headroom)                                                                                                      |
| 2026-09-10 | (devops-deploy) Token-once enforced structurally (init ONLY in uninitialized branch)                            | Sealed/active branches read the Secret only; re-init possible solely via documented empty-data-dir case. No code path regenerates on restart — the user's explicit ask.                                                                                 | Regenerate-on-seal (rejected: violates once)                                                                                                                                                          |
| 2026-09-10 | (devops-deploy) setup step hard-fails on missing Secret (>120s), warns only on pod-not-Ready                    | Readiness is seal-gated so the Secret poll is the true init gate; fabricating a token would be worse than failing loud.                                                                                                                                 | Hard-fail both (rejected: readiness warn suffices) / soft-fail Secret (rejected: must not fabricate tokens)                                                                                           |
| 2026-09-10 | (devops-deploy) generate-certs.sh: 3 stale openbao `-dev-tls` comments corrected, no logic change               | Grep proved no skip logic exists — all paths loop over `$SERVICES` (incl. openbao); generic secret-apply/export already yields `openbao.crt/openbao.key/ca.crt` matching the listener.                                                                  | Openbao special-case stanza like temporal (rejected: temporal remap exists only for its `tls.crt` names; openbao matches convention) / deleting orphaned `openbao-status.sh` (rejected: out of scope) |
| 2026-09-10 | (backend-dev) Mount transport errors → `openbao unreachable`; key-check transport keeps legacy wrap             | Mount is the first network call so the unreachable taxonomy is observable there; changing the key-check string breaks byte-identical behavior no contract demands.                                                                                      | Mapping key-check transport too (rejected: gratuitous string break)                                                                                                                                   |
| 2026-09-10 | (backend-dev) Key-check non-200/non-404 routed through taxonomy with legacy-string fallthrough                  | Stays additive: unknown codes keep `TestProvisionOpenBaoUnexpectedStatus` semantics while sealed/uninitialized/403 differentiate.                                                                                                                       | Leaving key-check else raw (rejected: sealed/uninitialized stay undifferentiated)                                                                                                                     |
| 2026-09-10 | (backend-dev) Only exact `path is already in use` 400 is an OK skip                                             | Any other 400 (e.g. invalid mount params) must surface; sealed/uninitialized substrings still honored via match order.                                                                                                                                  | All mount 400s as OK (rejected: masks real mount errors)                                                                                                                                              |
| 2026-09-10 | (backend-dev) `TestProvisionOpenBaoCreate` counters scoped to mount vs key POSTs                                | Pre-existing test counted all non-GETs, so the mandated extra mount POST broke it; scoping preserves intent (exactly one key create).                                                                                                                   | Asserting total POSTs == 2 (rejected: wouldn't pin the mount call)                                                                                                                                    |
| 2026-09-10 | (devops-doc) README row shortened to fit TKT-071 table widths; raft detail in paragraph                         | Prettier widens tables to the longest cell; short row + full paragraph keeps the diff scoped.                                                                                                                                                           | Long Why + full-table reformat (rejected: noisy diff outside slice)                                                                                                                                   |
| 2026-09-10 | (devops-doc) Live restart/tilt-cycle proof recorded as follow-up, not asserted                                  | Docs slice runs no live cluster (sudo-gated); asserting from spec alone would be an unverified claim.                                                                                                                                                   | Asserting data-intact from intent (rejected: no evidence)                                                                                                                                             |

## Acceptance criteria

- [ ] Fresh start initializes once: `openbao-init` Secret created, `transit/` + `secret/` enabled, data persists
- [ ] Pod restart: no re-init (logs show initialized-skip), unseal automatic, engines enable-skipped, data intact
- [ ] `tilt down` → `tilt up`: `openbao-data` PVC preserved (TKT-071 rule), no re-init, mounts + keys intact
- [ ] `provision-slug <slug>` enables `{slug}/` transit mount idempotently (second run: "already in use" → OK) + unit test green
- [ ] Failure taxonomy observable: sealed vs uninitialized vs unreachable produce distinct, documented errors (TKT-048:95)
- [ ] Static gates: `kubectl kustomize` clean (infra/data/base), Tilt set holds no `openbao-data` PVC (in data/ only), `bash -n`/shellcheck on scripts, `go test ./internal/provision/...`, prettier clean

## Verification

Supervisor-verified 2026-09-10 (static; live restart + tilt-cycle proof is user-run sudo):

- `kubectl kustomize infrastructure/kustomize/data` → 8 PVCs incl. `openbao-data` 1Gi; Tilt set (`overlays/infra`) → 0 PVCs, builds clean, contains `openbao-init-custodian` Role/Binding, sidecar, `claimName: openbao-data`; `base/` builds clean
- `bash -n` clean on `setup-local.sh` + `generate-certs.sh` (shellcheck absent, reported, not installed)
- `go test -count=1 ./internal/provision/...` (apps/core) → ok; `go vet` clean; `gofmt -l` clean; package 77.5% statements
- Prettier clean on touched docs (hook-enforced at commit)
- Root-token-once: structurally enforced — `operator init` exists only in the uninitialized branch; sealed/active branches read `openbao-init` Secret only; re-init solely on documented empty-data-dir case (live proof pending user run)
- Commits atomic per owner, no push (SHAs on close-out)

## Risks / open questions

- First rollout over `-dev` RAM loses nothing (no durable state exists) — no migration needed.
- `disable_mlock` likely required in-container (no IPC_LOCK) — security spec decides, deploy implements.
- TLS listener reuses `openbao-tls` secret pattern (same as today); raft `cluster_addr` single-node loopback.
- If `openbao-data` PVC is ever deleted, next start re-inits with a NEW root token → `.env` line must refresh (setup script handles on rerun; document the symptom: 403s everywhere).
