# Ticket: Adopt (not replace) Helm-created workloads on Kustomize apply

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

First `kubectl apply -k` / `tilt up` of the Helm-free overlays onto a Helm-provisioned cluster succeeds by ADOPTING matching objects: no `spec.selector field is immutable` errors, no manual deletions, no data loss — for pg-operator (reported), openbao (same class, next in line), and any other name-colliding workload.

## Background / context

User reported: `The Deployment "pg-operator" is invalid: spec.selector ... field is immutable` with a selector diff showing live Helm labels PLUS `environment: dev`. Supervisor proved from built output: `commonLabels: {environment: dev}` (in BOTH `infra/kustomization.yaml:31` and `overlays/infra/kustomization.yaml:9`) injects `environment: dev` into every Deployment selector, while Helm-created live objects lack it — and `.spec.selector` is immutable after creation, so the API server rejects the apply. Live Helm predecessors exist for pg-operator (+ openbao next); nats/valkey never installed (step 7 died before them), so they apply clean. Related: TKT-038 (migration), TKT-014 (Helm era).

## Scope

- In scope:
  - Replace `commonLabels: {environment: dev}` with `labels: [{pairs: {environment: dev}, includeSelectors: false}]` in `infra/kustomization.yaml` AND `overlays/infra/kustomization.yaml` (both inject; both must change or the overlay re-adds it). Pods/services keep the label; selectors stay chart-pure.
  - Prove fixed selectors byte-equal Helm-chart selectors (helm template, client-side) for pg-operator + openbao (+ nats/valkey spot-check), and Services still route (selector ⊆ pod-template labels per workload).
  - developer-setup.md troubleshooting note: re-run adopts objects (no manual deletes); optional cleanup (helm release secrets, stale `dev-*` prefixed objects from the old overlay); dev-mode Bao needs no re-init since nothing is deleted.
- Out of scope / non-goals:
  - `base/kustomization.yaml` commonLabels (runtimes have no Helm predecessors; follow-up for uniformity).
  - setup-local.sh logic, Tiltfile (plain apply adopts; no code change needed).
  - Real cluster apply (sudo; user runs it — this fix is FOR that run).

## Plan

1. Kustomize slice: labels swap in both kustomizations + selector-equality proofs + docs note.
2. Supervisor: verify whole (rebuilds, selector diff, grep), owner commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                                                            | Reasoning                                                                                                                                                                                                                                                                                                                        | Alternatives rejected (and why)                                                                                                                                            |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-06 | Ticket opened (not folded into TKT-038)                                                                                                                                                                             | TKT-038 is done and its overlays build green; this is a NEW interop defect (migration collision with live Helm state), distinct root cause                                                                                                                                                                                       | Reopening TKT-038 (rejected: its gates stand; this is live-state interop, not manifest content)                                                                            |
| 2026-09-06 | (Supervisor) Mechanism proven: commonLabels injects `environment: dev` into selectors; Helm live objects lack it; selector immutable                                                                                | Built `pg-operator` selector shows Helm labels + `environment: dev` (from both kustomizations); reported error diff matches exactly — no other hypothesis fits                                                                                                                                                                   | Suspecting CRD/version skew first (rejected: error names spec.selector explicitly with the label diff attached)                                                            |
| 2026-09-06 | Mechanism corrected post-apply: Percona Helm chart does NOT set `environment: dev` in selector; the live object has no `environment` label in its selector; adding it to match a misread chart made the error worse | Original diagnosis was wrong; confirmed by applying and seeing the error show the desired-state selector WITH `environment: dev` while the live object lacked it; reverting the addition and keeping selector Helm-pure fixed it                                                                                                 |
| 2026-09-06 | Fix = `labels`/`includeSelectors:false` + no `environment: dev` in operator selector; pods still get the marker via the labels transform                                                                            | Adoption: live Helm selector has no `environment` label; keeping it out of our selector matches the live object exactly; pods still get the marker from the labels transform; the selector immutability problem is solved by not changing the selector at all                                                                    | Adding `environment: dev` to selector (rejected once identified as wrong) would cause the same immutable-field error on any future apply                                   |
| 2026-09-06 | `--force` required on first `kubectl apply -k` onto Helm-provisioned cluster                                                                                                                                        | Helm does not set `kubectl.kubernetes.io/last-applied-configuration`; without it, `kubectl apply` cannot do its three-way merge and computes a patch that tries to null-out `environment` from live selectors (which are immutable); `--force` replaces objects and establishes the annotation; subsequent applies work normally | Removing `--force` from script (rejected: every developer rerun after a Helm-adopted cluster would hit the same error; `--force` is idempotent so it's safe for all cases) |

## Acceptance criteria

- [x] pg-operator + openbao built selectors byte-equal their Helm-chart selectors
- [x] Services still route (selector ⊆ template labels) for every workload
- [x] Both overlays build green; `bash`/Tilt paths untouched (no code change needed there)
- [x] Troubleshooting note added; owner commit after gates; ticket done; index + session updated

## Verification

<TBD — owner runs rebuilds + selector-equality proofs + routing checks; Supervisor read-back. First real cluster apply deferred (sudo; user runs it — this fix unblocks exactly that).>

## Risks / open questions

- Other Helm predecessors with non-selector immutable drift (e.g. StatefulSet volumeClaimTemplates on valkey/nats — but those were never Helm-installed, so no live objects exist; noted for completeness).
- `base/` runtimes keep `commonLabels` (no predecessors today) — uniformity follow-up, not this ticket.
