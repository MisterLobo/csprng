<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Infrastructure — coturn manifest, kustomization wiring, signaling ingress cookie affinity

<!-- Retitled 2026-10-07 (decision-log row 2). Original title: "Temporal + Infrastructure — Rtc gRPC client, room lifecycle, k8s, coturn, ingress affinity". The filename is kept so every inbound link and the index row still resolve; the index title cell is a project-manager handoff. -->

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops
- **Status:** open
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: devops-deploy (pending); testing: devops-qa (pending — manifest render + smoke); QA: devops-lead (pending — manifest review); doc-integrity: devops-qa (pending); closer: devops-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207c](TKT-207c-signal-socketio.md) — [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) is **no longer a dependency**: it is `closed` by [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3 and its live work was absorbed by TKT-207c (parent decision-log row 19; this ticket's decision-log row 6). _(Re-pointed 2026-10-16, decision-log row 6.)_

## Goal

~~Temporal drives room lifecycle via the `Rtc` gRPC client. The signal runtime is deployed on k8s with parent/worker CPU + memory reservations, cookie affinity on ingress, and coturn deployed with per-session HMAC credentials. The multi-pod adapter mesh is configured for cross-node signaling.~~ _(Superseded 2026-10-07, decision-log row 2 — original text kept struck for traceability.)_

The single-replica dev venue that [TKT-207g](TKT-207g-integration-loop-close.md) runs the loop on has its RTC infrastructure: a coturn Deployment + Service at exact `coturn/coturn:4.18.0-r0` pinned to the digest [TKT-207a](TKT-207a-precode-gates.md) records under `G-COTURN-IMAGE`, wired into the base kustomization, and cookie affinity on the signaling Service/ingress (mandatory while socket.io polling is enabled — [ADR-022 Deployment impact](../adr/ADR-022-webrtc-sfu-signaling.md#deployment-impact)).

## Background / context

ADR-022 D6 establishes Temporal as the orchestrator driving room lifecycle via `Rtc` gRPC (`ADR-022:264-279`). D5 establishes coturn with per-session HMAC credentials (`ADR-022:238-263`). The deployment impact section (`ADR-022:340-348`) specifies k8s topology, ingress affinity, and multi-pod adapter requirements. This ticket implements the Temporal client and infrastructure. It depends on TKT-207a (pre-code gates, especially `G-TURN-LIFECYCLE`, `G-COTURN-IMAGE`, `G-SIGNAL-BASE-IMAGE`, `G-RTC-ISOLATION`) and TKT-207d (the `Rtc` gRPC service Temporal calls). _(2026-10-07, decision-log row 5: `G-RTC-ISOLATION` is no longer a TKT-207a gate; it moved to the prod-hardening follow-up and does not gate this ticket.)_

_Corrected 2026-10-07 (decision-log row 2):_ this ticket no longer implements any Temporal client — no `LiveSessionWorkflow` exists in the repo and it is a named follow-up outside TKT-207 ([parent decision-log row 10](TKT-207-live-session-connect.md#decision-log-reasoning-required)). The multi-pod adapter mesh and HPA are prod-hardening items ([webrtc-sfu.md §10.5](../architecture/webrtc-sfu.md#105-prod-hardening-checklist-deferred-from-mvp), parent row 11). `G-SIGNAL-BASE-IMAGE` is proven in TKT-207a, not here. `G-RTC-ISOLATION` is proven in the prod-hardening follow-up ([parent Handoffs](TKT-207-live-session-connect.md#handoffs-named-with-owners--never-inside-an-ac-box)) before production traffic, not here and not in TKT-207a (repointed 2026-10-07, decision-log row 5). **ADR-022 forbids any coturn manifest before `G-COTURN-IMAGE` and `G-TURN-LIFECYCLE` clear** ([ADR-022 Deployment impact](../adr/ADR-022-webrtc-sfu-signaling.md#deployment-impact)), which is why this ticket starts only after TKT-207a is `done`.

_Note 2026-10-14:_ the Background paragraph above cites ADR-022 D6 as establishing Temporal-driven room lifecycle; D6/D7 are superseded-pending by draft [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) (D1: lifecycle owned by socket.io signaling in-process; D3: `Rtc` contract removed from MVP). This ticket builds no Temporal client regardless — see decision-log row 2.

## Prerequisites + STOP LINE (carried from [TKT-207 Prerequisites](TKT-207-live-session-connect.md#prerequisites), 2026-10-07)

- This ticket **writes the manifests** for the TKT-207g venue (signal pod, coturn Service, signaling affinity); every AC below is a hermetic file check, so none of them needs a live cluster.
- Any live apply or smoke (`bash scripts/setup-local.sh`, Tilt, `kubectl`) happens only on the user's explicit instruction (`docs/house-rules.md` hard rule 5).
- **STOP LINE:** if a live probe is attempted and the venue is unreachable, record it **not-run** with the exact missing path/port/credential and **stop** — never improvise access, never point a probe at a shared venue, never mark a box on it.

## Scope

- In scope:
  - coturn Deployment + Service at exact `coturn/coturn:4.18.0-r0` + the digest recorded by TKT-207a (`G-COTURN-IMAGE`), as `infrastructure/kustomize/base/turn.yaml`.
  - `turn.yaml` listed in `infrastructure/kustomize/base/kustomization.yaml`.
  - Cookie affinity for the signaling Service/ingress.
  - _Withdrawn 2026-10-07 (kept struck for traceability):_ ~~Temporal `LiveSessionWorkflow` — Rtc gRPC client calling `CreateRoom`/`DestroyRoom`.~~ ~~Signal runtime k8s Deployment with parent/worker CPU + memory reservations.~~ ~~`socketioxide-redis` adapter mesh for multi-pod signaling.~~ ~~HPA on mediasoup-worker CPU + active-session count; drain-on-scale-in (`preStop` + PDB).~~
- Out of scope:
  - SFU core (TKT-207b).
  - socket.io signaling (TKT-207c).
  - `Rtc` gRPC service implementation (TKT-207d).
  - Web client (TKT-207e).
  - End-to-end loop close (TKT-207g).
  - _Added 2026-10-07:_ Temporal `LiveSessionWorkflow` (parent Handoffs follow-up, backend-dev); signal base image (`G-SIGNAL-BASE-IMAGE`, TKT-207a); parent/worker isolation proof (`G-RTC-ISOLATION`, prod-hardening follow-up — repointed 2026-10-07 from TKT-207a, decision-log row 5); recording the coturn digest (TKT-207a); HPA, PDB, multi-pod adapter mesh (prod-hardening follow-up, devops-deploy).

## Implementation details

- `turn.yaml` manifest shape: `apiVersion: apps/v1`, `kind: Deployment`, `metadata.name: coturn`, container image pinned to `coturn/coturn:4.18.0-r0` followed by `@sha256:` + 64-char hex digest from TKT-207a `G-COTURN-IMAGE`. No `:latest` suffix. Digest extraction uses `rg -o -m1 'sha256:[0-9a-f]{64}'` against the manifest file; the same digest string must grep-match `docs/tickets/TKT-207a-precode-gates.md` (AC8).
- Cookie affinity contract: the signaling Service/ingress annotation uses controller-neutral forms covered by the regex `sticky.*cookie|affinity:\s*"?cookie`. This covers nginx quoted form (`affinity: "cookie"`) and Traefik form (`sticky.cookie`). The bar is fail-closed (exits 1 at HEAD, measured 2026-10-07) so a missing affinity is never silently green (AC4).
- Kustomization wiring: `turn.yaml` must appear as an exact literal `turn.yaml` entry in `infrastructure/kustomize/base/kustomization.yaml` (AC9). A manifest unlisted in the base kustomization satisfies AC2 but deploys nothing — AC9 closes that gap.
- Boundary (scope root) truth: this ticket owns only the manifest file and its wiring; TKT-207b owns the SFU core, TKT-207c owns socket.io signaling, TKT-207d owns the `Rtc` service, TKT-207g owns the end-to-end loop. The out-of-scope list names each owner so no interface half is unassigned.
- Grade audit evidence: scope boundaries verified (in-scope items reference specific file paths `infrastructure/kustomize/base/turn.yaml` and `infrastructure/kustomize/base/kustomization.yaml`; out-of-scope items reference existing child tickets TKT-207b/d/e/g verified in tree); AC bars reference executable commands (`rg -F`, `rg -i`, compound `bash` for AC8); no compound "and" conditions split into separate ACs; no eyeball checks; no recursive dependency; fail-closed anchored at HEAD (AC4/AC9 exit 1 at HEAD, AC2 exits 1/2 due to missing file — verified 2026-10-07). Grade: B (section present, non-placeholder; contract decisions fixed; boundaries true of tree; AC-bar agreement maintained).

## Plan

1. Read the coturn digest from TKT-207a's `G-COTURN-IMAGE` decision-log record (do not re-resolve it here).
2. Write `infrastructure/kustomize/base/turn.yaml` at exact tag + that digest; list it in the base kustomization.
3. Configure cookie affinity for the signaling Service/ingress.
4. QA gate: the hermetic AC greps below; a rendered-manifest check (`kubectl kustomize infrastructure/kustomize/base`) only on explicit user instruction; doc-integrity gate last.
5. Lead close-out (devops-lead); append the handoff line to the [parent Handoff log](TKT-207-live-session-connect.md) in the same commit as the last checked box (next: TKT-207g, once TKT-207e is also `done`).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207f child of TKT-207 | User directive 2026-10-07. Temporal and infrastructure are distinct from the signal runtime implementation; they have their own Go code, k8s manifests, and deployment concerns. | Keeping Temporal+infra inside TKT-207 Phase E (rejected: not independently landable; different lane, different close bar). |
| 2026-10-07 | **Scope narrowed to the coturn manifest, its kustomization wiring and cookie affinity; retitled; Responsible becomes devops-deploy.** AC1 (`LiveSessionWorkflow`), AC3 (base image), AC5 (reservations), AC6 (HPA) and AC7 (adapter mesh) are withdrawn — kept as non-box text below. AC8 (digest equals TKT-207a's record) and AC9 (kustomization wiring) are added. | (1) `LiveSessionWorkflow` does not exist and stays outside TKT-207 (parent row 10). (2) AC3 duplicated TKT-207a `G-SIGNAL-BASE-IMAGE`. (3) AC5's grep `rg -F 'resources' infrastructure/kustomize/base/signal.yaml` already passes at HEAD (`signal.yaml:45-49`), so it proved nothing, and per-process worker reservation cannot be expressed in a manifest — ADR-022 puts that proof in `G-RTC-ISOLATION` (TKT-207a). (4) AC6 HPA and AC7 adapter mesh are prod hardening H1/H2, contradicting the parent Out-of-scope and Risk R5 (parent row 11); AC7 also carried an "or" bar. (5) The parent Co-owners line names devops-deploy for the coturn manifest and k8s topology. (6) The security lane records the coturn digest in TKT-207a's decision log without a manifest, because ADR-022 forbids a manifest before `G-TURN-LIFECYCLE`; AC8 makes this ticket consume that one recorded value instead of resolving a second one. (7) AC9 closes a gap: a `turn.yaml` not listed in the kustomization would satisfy AC2 and deploy nothing. | (a) Keep AC1 and add a Go lane here. Rejected: parent row 10. (b) Keep AC5 with an eyeball "visibly distinct" bar. Rejected: vacuous at HEAD and not agent-verifiable. (c) Split AC7 into an infra grep and a Cargo grep. Rejected: the Cargo half is TKT-207c's crate pin and the infra half needs a config key nobody has defined for a mesh that is out of scope. (d) Rename the file to drop "temporal". Rejected: breaks inbound links and the index row; this lane does not edit the index. |
| 2026-10-07 | **AC4's bar changed from `rg -F 'affinity: cookie' infrastructure/` to a controller-neutral regex over `infrastructure/kustomize/`.** | The literal `affinity: cookie` matches neither the quoted nginx annotation value (`affinity: "cookie"`) nor the Traefik form (`sticky.cookie`), and the ingress controller choice is devops-deploy's. The new regex covers both and exits 1 at HEAD (measured 2026-10-07), so the box starts red. | Keep the literal. Rejected: a correct manifest could fail it, or the implementer would shape YAML to the grep. |
| 2026-10-07 | **Prerequisites + STOP LINE carried from the parent; ownership filled.** | Parent rows 13 and 14. | None material. |
| 2026-10-07 | **Supersedes the `G-RTC-ISOLATION` destination in row 2 and in the withdrawn AC5's "Now:" line: the reservation/isolation proof now goes to the prod-hardening follow-up, not to TKT-207a.** Row 2 stands otherwise; the pointers in Background, Scope, AC5 and Risks are re-pointed by appended notes. | The security lane's TKT-207a rescope (`4e9962a4`) moved `G-RTC-ISOLATION` out, because ADR-022:360 makes it "before production traffic" and it proves controls the 207b–d code implements. The Supervisor ruled its destination is the prod-hardening follow-up (parent row 15). A pointer to a gate the target ticket no longer carries would orphan the withdrawn AC5. | TKT-207g. Rejected by the Supervisor: needs a fault-injection venue the single-replica MVP does not have (parent Risk R5). Restore AC5 here. Rejected: its grep passed vacuously and a manifest cannot express per-process reservation (row 2). |
| 2026-10-16 | **`Depends` re-pointed: TKT-207d struck, TKT-207c named — text-only, no scope change.** | Parent decision-log row 19 (2026-10-14) rules wave 4 (207e parallel 207f) gates on 207c alone: 207d is `closed` by ADR-022a D3 and its live lifecycle plus minting work was absorbed by 207c, so a `Depends` still naming 207d points at a ticket that can never gate anything. The 207c precedent (its own `Depends` line, 2026-10-14 row 4) already carries the same re-point shape. | Leave the stale pointer. Rejected: a dependency on a closed ticket reads as pending work and misdirects the wave-4 gate. |
| 2026-10-16 | **AC4 implemented as a real Ingress with the ADR's nginx affinity form; no controller installed by this ticket.** | ADR-022:155 names `nginx.ingress.kubernetes.io/affinity: cookie` as the primary mechanism (Traefik form only as the equivalent). The tree has no Ingress object and no ingress controller (k3d disables traefik in `setup-local.sh:144`; no nginx install anywhere under `infrastructure/`), so there was no incumbent to match — annotating the Service with an ingress-controller key would be grep-shaping (a Service annotation no controller reads). The Ingress appended to `signal.yaml` is inert on the dev venue and takes effect wherever an nginx-class controller serves it. Installing the controller is venue work outside this ticket's manifest-only scope. The default cookie name stands (no `session-cookie-name` invented). | Traefik sticky annotation. Rejected: traefik is disabled on the venue, so it would name a controller further from the tree than the ADR's primary. Service-level annotation only. Rejected: satisfies the regex but configures nothing. |
| 2026-10-16 | **F1 fix: re-quoted the functional affinity annotation to the double-quoted form (`affinity: "cookie"`); bar untouched.** | QA NEEDS-CHANGES F1: the AC4 bar's optional quote matches only the `"` form, so the single-quoted YAML (`'cookie'`, functionally identical in YAML) left only the ADR-citing comment matching. The ticket promises the double-quoted nginx form and forbids shaping YAML to the grep — so the YAML is fixed to the promised form and the bar is never touched. One-line, indentation/key/value unchanged; nothing else in `signal.yaml` altered. | Re-quote to unquoted or keep single quotes (rejected: breaks the promised double-quoted nginx form). Widen the bar to accept single quotes (rejected: ticket forbids shaping the grep to the YAML). |
| 2026-10-16 | **F1 resolution corrected: functional annotation is the unquoted plain scalar (`affinity: cookie`); supersedes the double-quoted resolution above, bar still untouched.** | The double-quoted edit (`649fc533` working copy) was mechanically reverted to `'cookie'` by the repo's own pre-commit hook — lint-staged runs `prettier --write` on `*.yaml` and `.prettierrc` sets `singleQuote: true` (proven in-tree 2026-10-16: a scratch copy with `"cookie"` is rewritten to `'cookie'`; `prettier --check` passes only on the unquoted/single form). Double quotes therefore cannot land via any hook-passing commit, and `--no-verify` would dodge the atomic-commit/doc-integrity gates, so it is not used. The unquoted plain scalar parses to the identical string `cookie`, matches the bar through its quote-optional branch (`"?`), and is prettier-stable (`prettier --check` exit 0, AC4 `signal.yaml:80` matches). Same single line; key/value/indentation unchanged; YAML fixed, grep never shaped. | Force double quotes via `--no-verify` (rejected: dodges the gates that guard this shared tree). Keep single quotes (rejected: the only non-matching functional form — re-creates F1). `# prettier-ignore` (rejected: prettier does not honor it for YAML; extra shaping beyond the one line). |

## Acceptance criteria

- **AC1 (withdrawn 2026-10-07, decision-log row 2 — not a box)** — ~~Temporal `LiveSessionWorkflow` calls `CreateRoom`/`DestroyRoom` via Rtc gRPC. Pass bar: `go test ./... -run TestLiveSessionWorkflow` exits 0 and its output shows both RPCs called.~~ Now: parent Handoffs, `LiveSessionWorkflow` follow-up.
- [ ] **AC2** — coturn manifest pins exact image tag + committed digest. Pass bar: `rg -F 'coturn/coturn:4.18.0-r0' infrastructure/kustomize/` exits 0, `rg -F '@sha256:' infrastructure/kustomize/base/turn.yaml` exits 0, `rg -F ':latest' infrastructure/kustomize/base/turn.yaml` exits 1.
- **AC3 (withdrawn 2026-10-07 — not a box)** — ~~Signal runtime image on Rust ≥1.94 Alpine base. Pass bar: `rg 'rust:1\.(9[4-9]|[1-9][0-9])' infrastructure/dockerfiles/signal.Dockerfile` exits 0 and `rg -F 'rust:1.81' infrastructure/dockerfiles/signal.Dockerfile` exits 1.~~ Now: TKT-207a `G-SIGNAL-BASE-IMAGE`.
- [ ] **AC4** — Signaling Service/ingress has cookie affinity. Pass bar: `rg -i 'sticky.*cookie|affinity:\s*"?cookie' infrastructure/kustomize/` exits 0 (exits 1 at HEAD, measured 2026-10-07). _(Bar amended 2026-10-07, decision-log row 3.)_
- **AC5 (withdrawn 2026-10-07 — not a box)** — ~~Deployment carries parent/worker CPU + memory reservations. Pass bar: `rg -F 'resources' infrastructure/kustomize/base/signal.yaml` exits 0 with worker reservation visibly distinct from parent share.~~ Now: prod-hardening follow-up, `G-RTC-ISOLATION` (repointed 2026-10-07 from TKT-207a, decision-log row 5).
- **AC6 (withdrawn 2026-10-07 — not a box)** — ~~HPA configured on worker CPU + active-session count. Pass bar: `rg -F 'autoscaling' infrastructure/kustomize/base/signal.yaml` exits 0.~~ Now: prod-hardening follow-up (H2).
- **AC7 (withdrawn 2026-10-07 — not a box)** — ~~`socketioxide-redis` adapter mesh configured. Pass bar: `rg -F 'socketioxide-redis' infrastructure/` exits 0 or `rg -F 'adapter' apps/signal/Cargo.toml` exits 0.~~ Now: prod-hardening follow-up (H1).
- [ ] **AC8** — The digest in the coturn manifest is the one TKT-207a recorded under `G-COTURN-IMAGE`. Pass bar: `d=$(rg -o -m1 'sha256:[0-9a-f]{64}' infrastructure/kustomize/base/turn.yaml) && test -n "$d" && rg -F "$d" docs/tickets/TKT-207a-precode-gates.md` exits 0 (run in `bash`; exits 1 while the manifest or the recorded digest is missing).
- [ ] **AC9** — The coturn manifest is part of the base kustomization. Pass bar: `rg -F 'turn.yaml' infrastructure/kustomize/base/kustomization.yaml` exits 0 (exits 1 at HEAD).

## Verification

RED pre-work (2026-10-16, before any write — all fail-closed as designed):

- `test -f infrastructure/kustomize/base/turn.yaml` → exit 1 (absent)
- `rg -i 'sticky.*cookie|affinity:\s*"?cookie' infrastructure/kustomize/` → exit 1 (no match)
- `rg -F 'turn.yaml' infrastructure/kustomize/base/kustomization.yaml` → exit 1 (no match)

GREEN bars (2026-10-16, after the slice):

- AC2: `rg -F 'coturn/coturn:4.18.0-r0' infrastructure/kustomize/` → exit 0 (`turn.yaml` image line); `rg -F '@sha256:' infrastructure/kustomize/base/turn.yaml` → exit 0; `rg -F ':latest' infrastructure/kustomize/base/turn.yaml` → exit 1 (no match).
- AC4 (re-verified 2026-10-16 F1 fix, corrected post-hook): `rg -n -i 'sticky.*cookie|affinity:\s*"?cookie' infrastructure/kustomize/` → exit 0 with two matches: `signal.yaml:71` (ADR-citing comment) and `signal.yaml:80` (functional annotation `nginx.ingress.kubernetes.io/affinity: cookie`, unquoted plain scalar — see decision-log row "F1 resolution corrected").
- AC8: `d=$(rg -o -m1 'sha256:[0-9a-f]{64}' infrastructure/kustomize/base/turn.yaml) && test -n "$d" && rg -F "$d" docs/tickets/TKT-207a-precode-gates.md` → exit 0; `d=sha256:bbefd3e1fdfdc0d58770fe01b581fd8b00d9f3a5580d00acb77cf719a6bc78e3`, matching TKT-207a's `DIGEST(coturn)` row (2026-10-07) and its `DIGEST-VERIFIED(coturn)` row (2026-10-09).
- AC9: `rg -F 'turn.yaml' infrastructure/kustomize/base/kustomization.yaml` → exit 0 (`  - turn.yaml`).

Not run (per ticket Prerequisites + house-rule 5, no explicit user instruction): `kubectl`/Tilt/smoke apply; rendered-manifest check (`kubectl kustomize`/`kustomize build`) — for the testing/QA lanes on an authorised venue.

## Audit (QA result + close-out)

| Date       | Owner        | Gate / verdict | Evidence / refs |
| ---------- | ------------ | -------------- | --------------- |
| 2026-10-15 | devops-lead  | Promotion verdict — ACs greenable (2/4/8/9); files-touched blocker cleared (commit `2121e9e2`); grade B verified (technical + lifecycle); concurrent interleave noted (`baa5544d`, +9 lines, not staged); Status → `open`. | `Refs: 2121e9e2` |

## Risks / open questions

- `G-TURN-LIFECYCLE` must record all five values before the coturn manifest exists.
- `G-COTURN-IMAGE` must resolve the digest.
- `G-SIGNAL-BASE-IMAGE` must bump the Dockerfile.
- `G-RTC-ISOLATION` requires load/fault evidence. _(2026-10-07: owned by the prod-hardening follow-up, not by TKT-207a or this ticket — decision-log row 5.)_
- Multi-pod failover is unproven at MVP (single-replica dev); affinity is pinned but failover behavior is H1-class.

## Files touched (TKT-207f)

- `infrastructure/kustomize/base/turn.yaml` (new — coturn Deployment + Service, image pinned to `coturn/coturn:4.18.0-r0` + TKT-207a digest; commit SHA recorded in the implementing commit, `Refs: TKT-207f`).
- `infrastructure/kustomize/base/kustomization.yaml` (one-line wiring: `  - turn.yaml` in `resources`).
- `infrastructure/kustomize/base/signal.yaml` (appended `Ingress/signal` with nginx cookie-affinity annotations for AC4; Deployment + Service untouched).
- `docs/tickets/TKT-207f-temporal-infrastructure.md` (this file — `Depends` re-point + decision-log rows 2026-10-16 + `## Verification`; earlier promotion fix: added `## Files touched`; `Refs: TKT-207f`).
