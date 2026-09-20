# Ticket: Fix openbao-data PVC shrink forbidden error

- **Type:** bugfix
- **Tags:** devops
- **Status:** done
- **Responsible agent:** devops-deploy
- **Created:** 2026-09-20
- **Linked sessions:** `docs/sessions/2026-09-20.md`

## Goal

`kubectl apply -k infrastructure/kustomize/data` succeeds without `PersistentVolumeClaim "openbao-data" is invalid: spec.resources.requests.storage: Forbidden: field can not be less than previous value`, with zero data loss (no PVC delete/recreate).

## Background / context

Live `openbao-data` PVC in `csprng` is `10Gi` (Bound, `local-path`, created 2026-09-10). Manifest `infrastructure/kustomize/data/openbao-pvc.yaml` requests `1Gi`. K8s forbids shrinking PVC storage requests — only expansion is allowed — so re-apply fails.

Evidence (2026-09-20):

- `kubectl -n csprng get pvc openbao-data -o yaml` shows `spec.resources.requests.storage: 10Gi`, and `kubectl.kubernetes.io/last-applied-configuration` also `10Gi`.
- Manifest on disk + committed at `58d279f` is `1Gi`.
- Uncommitted WIP stash `2ea9cea` contains a `10Gi` version of the same file, i.e. the 10Gi value was applied live but never committed; the working tree regressed to 1Gi.

Related: TKT-072 (openbao init-once, PVC in data/), TKT-071 rule (PVCs live outside Tilt in `data/`), `infrastructure/kustomize/infra/README.md` documents 1Gi (stale).

## Scope

- In scope:
  - Bump `openbao-pvc.yaml` storage to `10Gi` to match live (forward-only expansion).
  - Update stale `1Gi` reference in `infrastructure/kustomize/infra/README.md` if it blocks consistency.
  - Dry-run / server-side apply verification that the Forbidden error is gone.
- Out of scope / non-goals:
  - Deleting/recreating the PVC or PV (destroys raft data + `/openbao/unseal/openbao-init.json` key file → re-init with new root token; explicitly rejected).
  - Shrinking any PVC (K8s forbids it).
  - Changing other PVC sizes.

## Plan

1. Edit `infrastructure/kustomize/data/openbao-pvc.yaml`: `storage: 1Gi` → `10Gi`.
2. Verify: `kubectl kustomize infrastructure/kustomize/data | grep -A3 openbao-data`, `kubectl apply --dry-run=server -k infrastructure/kustomize/data`, then live `kubectl apply -k infrastructure/kustomize/data`.
3. Confirm `kubectl -n csprng get pvc openbao-data` still Bound 10Gi, no data loss.

## Decision log (reasoning required)

| Date       | Decision                                                                                              | Reasoning                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                      |
| ---------- | ----------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-20 | Expand manifest to 10Gi (match live), not shrink live to 1Gi                                          | K8s API forbids shrinking `spec.resources.requests.storage`; only expansion is allowed. Live PVC holds raft + unseal key file; delete/recreate would force re-init with new root token and break `.env` sync. Forward-fix preserves data.                                                                                                          | Delete + recreate at 1Gi (data loss, re-init, breaks init-once custody — rejected); patch live down to 1Gi (API rejects — impossible).                                                               |
| 2026-09-20 | Align manifest as exact-size no-op (10Gi = live) + sync stale README cell; no storageClassName change | Server dry-run returns `openbao-data unchanged`, proving the fix is a no-op against live state (no resize path, no local-path expansion risk). README `1Gi` cell was docs-only but stale — syncing to `10Gi` prevents future 1Gi regressions. Left `storageClassName` unset (server-defaulted `local-path` matches live) to keep the diff minimal. | Adding explicit `storageClassName: local-path` (unneeded churn; last-applied has none, server defaults it — rejected); leaving README stale (invites repeat of the WIP-stash regression — rejected). |

## Acceptance criteria

- [x] `infrastructure/kustomize/data/openbao-pvc.yaml` requests `10Gi`
- [x] `kubectl apply --dry-run=server -k infrastructure/kustomize/data` succeeds with no Forbidden error
- [x] Live `openbao-data` PVC remains Bound, 10Gi, data intact (no delete/recreate)
- [x] Live `kubectl apply -k infrastructure/kustomize/data` succeeds (all 8 PVCs `unchanged`)
- [x] `go vet ./...` N/A (infra-only change); static gate is `kubectl kustomize` clean

## Verification

Supervisor live verification 2026-09-20:

- `kubectl apply -k infrastructure/kustomize/data` → exit 0, all 8 PVCs `unchanged` (incl. `persistentvolumeclaim/openbao-data unchanged`). No Forbidden error.
- `kubectl -n csprng get pvc openbao-data -o jsonpath=...` → `10Gi/10Gi/Bound`.
- Fix commit: `6a6a414d18bfc7efc9f6f30df02e10c5a2b7992f` (`fix(infra): align openbao-data PVC to live 10Gi`, `Refs: TKT-136`).

2026-09-20 (devops-deploy):

1. `kubectl kustomize infrastructure/kustomize/data | grep -B5 -A8 "name: openbao-data"` → renders
   `storage: 10Gi` for `openbao-data` (exit 0).
2. `kubectl apply --dry-run=server -k infrastructure/kustomize/data` → exit 0, all 8 PVCs
   `unchanged (server dry run)`, including `persistentvolumeclaim/openbao-data unchanged (server dry run)`.
   No `Forbidden: field can not be less than previous value` error.
3. `kubectl -n csprng get pvc openbao-data` → `Bound`, `10Gi`, `local-path`, AGE 9d — untouched,
   no delete/recreate performed (no destructive kubectl commands run).
4. Live `kubectl -n csprng get pvc openbao-data -o yaml` confirms `spec.resources.requests.storage: 10Gi`
   and `last-applied-configuration` already `10Gi`, so the aligned manifest is a server-side no-op.

- [x] `infrastructure/kustomize/data/openbao-pvc.yaml` requests `10Gi`
- [x] `kubectl apply --dry-run=server -k infrastructure/kustomize/data` succeeds with no Forbidden error
- [x] Live `openbao-data` PVC remains Bound, 10Gi, data intact (no delete/recreate)
- [x] Live apply (`kubectl apply -k infrastructure/kustomize/data`) — supervisor verified 2026-09-20: all 8 PVCs `unchanged`, `openbao-data` `10Gi/10Gi/Bound`
- `go vet ./...` N/A (infra-only change); static gate is `kubectl kustomize` clean — passed.

## Risks / open questions

- `local-path` provisioner may not support online expansion for this volume; request-size match avoids resize path entirely (no capacity change), so low risk. If server dry-run reports expansion-not-supported, fall back to leaving live untouched and only aligning the manifest (same value = no-op).
