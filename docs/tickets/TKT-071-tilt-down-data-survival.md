# Ticket: Tilt-down data survival — PVCs out of Tilt management

- **Type:** bugfix
- **Tags:** devops, database, backend
- **Status:** in-progress
- **Responsible agent:** devops-deploy (implement), devops-doc (docs slice)
- **Created:** 2026-09-10
- **Linked sessions:** `docs/sessions/2026-09-10.md`
- **Related tickets:** TKT-039 (skip-existing-cluster), TKT-040 (helm-adopt), TKT-014 (local infra)

## Goal

`tilt down` no longer wipes dev database/state: all PVC-backed infra data survives Tilt cycles and pod restarts, while Tilt keeps managing workloads only.

## Background / context

User-reported: "db always recreated when cluster starts." Root cause (supervisor-verified): Tilt owns the whole infra overlay (`Tiltfile:30` → `overlays/infra` → `infra/kustomization.yaml:15` → `percona/deployment.yaml:4-17`), so `tilt down` deletes the `postgres-data` PVC along with everything else; next `tilt up` provisions an empty volume and the postgres entrypoint runs `initdb`. Same wipe class hits every other stateful store Tilt manages. Prior art: TKT-039 fixed the setup script's unconditional `k3d cluster delete` (reuse-by-default now); this ticket fixes the remaining wipe vector. `.env` files are connection strings only — not involved.

Storage inventory (verified 2026-09-10):

| Service       | Store                                                           | Tilt-down wipe?      | Treatment                                                  |
| ------------- | --------------------------------------------------------------- | -------------------- | ---------------------------------------------------------- |
| postgres      | PVC `postgres-data` 5Gi                                         | YES                  | Move to data/ (same claimName)                             |
| pgadmin       | PVC `pgadmin-data` 128Mi                                        | YES                  | Move to data/ (same claimName)                             |
| nats          | emptyDir `/data` (JetStream)                                    | YES (+ pod restarts) | Convert to PVC `nats-data` 1Gi                             |
| seaweedfs     | 3× emptyDir (`/data/master`, `/data/volume`, `/data/filerldb2`) | YES (+ pod restarts) | Convert to PVCs                                            |
| valkey        | none (cache, no appendonly)                                     | n/a                  | Add `dir /data` + `appendonly yes` + PVC `valkey-data` 1Gi |
| temporal      | none (stateless, DB in postgres)                                | no                   | None                                                       |
| openbao       | none (`-dev` RAM by design, documented L9-12)                   | n/a (RAM)            | None — excluded (see decisions)                            |
| observability | emptyDir (opt-in, documented ephemeral)                         | YES                  | None — excluded (see decisions)                            |

## Scope

- In scope:
  - New `infrastructure/kustomize/data/` kustomization (`namespace: csprng`, never referenced by Tilt): 7 PVCs (postgres, pgadmin, nats, seaweedfs ×3, valkey).
  - Workload edits: remove inline PVC objects from `percona/deployment.yaml` + `pgadmin/deployment.yaml` (keep `claimName` refs); nats/seaweedfs `emptyDir` → `persistentVolumeClaim`; valkey `/data` mount + PVC + `valkey.conf` persistence settings.
  - `setup-local.sh`: `kubectl apply -k infrastructure/kustomize/data` after namespace step, before overlay (plain apply, idempotent).
  - `Tiltfile`: warning comment only (no functional change — Tilt stops seeing PVCs).
  - Docs: infra README storage section rework, `developer-setup.md` troubleshooting, openbao-exclusion rationale.
- Out of scope / non-goals:
  - OpenBao persistent raft (needs init/unseal ceremony design — follow-up ticket).
  - Observability persistence (opt-in, documented ephemeral).
  - `--recreate` semantics (documented destructive, opt-in).
  - PVC storage resize on live clusters (k8s forbids shrinking; sizes chosen once).

## Plan

1. devops-deploy: data/ kustomization + 7 PVCs; workload edits (5 files); setup-local.sh wiring.
2. devops-doc: README + developer-setup + Tiltfile comment + openbao-exclusion note.
3. Supervisor: `kubectl kustomize` both sets (PVC count 0 in Tilt set, 7 in data set; claimName cross-check), prettier, owner commits, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                            | Reasoning                                                                                                                                                                                                                            | Alternatives rejected (and why)                                                                                                                                                                                                           |
| ---------- | --------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-10 | (Supervisor) Separate `data/` kustomization outside Tilt, applied by setup script                   | Tilt deletes everything it applies on `tilt down`; only objects outside its YAML survive. Setup script already owns ordering (namespace → data → overlay).                                                                           | Tilt `k8s_yaml` with PVC delete-protection (rejected: Tilt has no such primitive — it deletes what it applies) / keeping PVCs in overlay + "don't tilt down" rule (rejected: relies on human discipline for the destructive default path) |
| 2026-09-10 | (Supervisor) Same `claimName`s for moved PVCs (`postgres-data`, `pgadmin-data`)                     | Identical name/namespace/spec re-apply is a server-side no-op → live clusters adopt with zero downtime and no data migration.                                                                                                        | Renaming claims (rejected: forces manual PV shuffling for zero benefit)                                                                                                                                                                   |
| 2026-09-10 | (Supervisor) Convert nats/seaweedfs/valkey emptyDirs to PVCs in the same move                       | Same wipe class (tilt down AND pod restarts); volume-type swap + new PVC is mechanical, no ceremony implications (durable streams, blob store, cache replay are all restart-safe).                                                   | Leaving them ephemeral (rejected: user asked for all infra; pod-restart loss stays even after tilt fix)                                                                                                                                   |
| 2026-09-10 | (Supervisor) OpenBao stays `-dev` RAM, excluded                                                     | Persistent Vault needs init-once + unseal ceremony design (root token lifecycle, seal Shamir/transit) — a security design decision, not a volume swap. Documented ephemeral already (openbao.yaml L9-12).                            | Raft-file + PVC now (rejected: smuggles an unseal-ceremony decision into a volume ticket)                                                                                                                                                 |
| 2026-09-10 | (Supervisor) Observability stays ephemeral                                                          | Opt-in stack, documented ephemeral (`mimir.yaml:9`, README); metrics/logs loss is acceptable dev posture.                                                                                                                            | PVCs for loki/tempo/mimir (rejected: scope creep past the user's ask)                                                                                                                                                                     |
| 2026-09-10 | (devops-deploy) New PVC file-per-claim layout (`<service>-pvc.yaml`) under data/                    | One file per claim keeps `kubectl diff/get` output readable and lets future size/policy changes stay atomic per store; matches existing one-file-per-concern layout of the infra tree.                                               | Single `pvcs.yaml` multi-doc bundle (rejected: noisier diffs, harder per-claim blame)                                                                                                                                                     |
| 2026-09-10 | (devops-deploy) No `labels:` transformer and no `storageClassName` in data/ kustomization           | Keeps moved PVCs byte-identical to the live objects Tilt created (label-transformer drift would break the no-op adoption guarantee); omitting storageClass preserves the k3d local-path default-bind assumption in the ticket risks. | Copying infra/'s `environment: dev` labels transformer into data/ (rejected: mutates live PVC labels on first re-apply, risks churn on immutable-adjacent metadata)                                                                       |
| 2026-09-10 | (devops-deploy) SeaweedFS keeps 3 separate 1Gi/5Gi/1Gi PVCs, not one shared volume                  | Preserves the existing per-leaf mount topology (master/volume/filerldb2) so weed `-mdir`/`-dir` paths and the initContainer chown logic change only in volume type; volume leaf gets the only large size (5Gi blob store).           | One shared PVC mounted 3× via subPath (rejected: changes mount topology in a volume ticket; quota/observability per store is lost)                                                                                                        |
| 2026-09-10 | (devops-deploy) setup-local.sh step renumber 1–7 → 1–8 with data as new step 4                      | Data must exist before any workload that mounts it (overlay is now step 6) and after the namespace (step 3); renumbering keeps the `[n/8]` progress markers truthful.                                                                | Appending data-apply at the end (rejected: first-run pods would start without bound volumes, CrashLoop until a second apply)                                                                                                              |
| 2026-09-10 | (devops-doc) README storage section replaces both dev-ephemeral notes with one TKT-071 rule + table | Two emptyDir notes were stale once nats/seaweedfs/valkey move to PVCs; a single rule + per-service table states the invariant (where PVCs live, why) without duplicating per-manifest detail that rots.                              | Keeping per-service notes (rejected: duplicates manifest truth, rots on next volume change)                                                                                                                                               |
| 2026-09-10 | (devops-doc) Troubleshooting entry phrases recovery as generic `migrate up` re-apply                | Ticket prescribes the recovery semantic (schemas re-applied onto empty DB) but no single canonical migrate command was verified in this slice; naming a path would be a behavior claim beyond the ticket.                            | Citing a specific migrate script path (rejected: unverified, risks documenting a wrong command)                                                                                                                                           |
| 2026-09-10 | (devops-doc) Live-cluster tilt-down→up proof explicitly marked user-verified follow-up in both docs | Docs must not claim the survival behavior as observed until the user-run proof in Verification records it; both entries point at the ticket so the claim upgrades in one place.                                                      | Asserting `tilt down` safe as verified fact (rejected: proof is pending user-run step)                                                                                                                                                    |

## Acceptance criteria

- [ ] `kubectl kustomize infrastructure/kustomize/overlays/infra | grep -c "kind: PersistentVolumeClaim"` → `0`
- [ ] `kubectl kustomize infrastructure/kustomize/data` renders 7 PVCs with expected names/sizes
- [ ] Every `claimName:` in Tilt-managed workloads resolves to a PVC in data/ (cross-check, no danglers)
- [ ] `setup-local.sh` applies data/ after namespace, before overlay; PVC re-apply is a no-op (idempotent rerun)
- [ ] `kubectl kustomize` builds clean for `overlays/infra`, `data/`, and fullstack `base/` (no Tilt binary needed)
- [ ] Docs updated: infra README storage section, developer-setup troubleshooting (`tilt down` safe now), Tiltfile warning comment, openbao-exclusion note
- [ ] Prettier clean on touched docs (hook also enforces)

## Verification

Supervisor-verified 2026-09-10 (static builds, no cluster needed):

- `kubectl kustomize infrastructure/kustomize/data | grep -c "kind: PersistentVolumeClaim"` → `7` (nats-data 1Gi, pgadmin-data 128Mi, postgres-data 5Gi, seaweedfs-filer-data 1Gi, seaweedfs-master-data 1Gi, seaweedfs-volume-data 5Gi, valkey-data 1Gi)
- `kubectl kustomize infrastructure/kustomize/overlays/infra | grep -c "kind: PersistentVolumeClaim"` → `0` (sole remaining `emptyDir` is `postgres-tls-copy` scratch, ephemeral by design)
- `claimName:` cross-check in Tilt set → all 7 resolve, zero danglers
- `kubectl kustomize infrastructure/kustomize/base` builds clean; `bash -n infrastructure/scripts/setup-local.sh` OK
- Prettier clean on touched docs (hook-enforced at commit)
- Commits: `data/` + workloads + setup script (devops-deploy), docs (devops-doc), ticket (supervisor) — SHAs below on close-out

Pending (user-run, sudo): live-cluster `tilt down` → `tilt up` → data present (check `postgres-data` AGE preserved + tables intact). Ticket stays `in-progress` until that proof lands.

## Risks / open questions

- k3d local-path provisioner is the assumed binder (default); bare-metal/other drivers out of scope.
- Live clusters with existing PVCs: adoption relies on identical-spec no-op re-apply — first user rerun should confirm `postgres-data` AGE is preserved.
- Valkey `appendonly yes` adds AOF replay on restart (seconds at dev scale) — acceptable.
- SeaweedFS triple-PVC layout follows existing per-leaf mounts; volume/data compatibility across restart assumed from same-image remount.
