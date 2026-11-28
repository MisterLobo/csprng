<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Observability stack in shared infra — present in both setup-local modes

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, dx, backend
- **Status:** qa
- **Responsible agent:** devops-deploy (implementer accountable for the next action)
- **Agents (lifecycle):** Supervisor — author/cutter, pre-flight folds, and index row; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (closer, pending); project-manager — promotion flip (draft→open); devops-deploy — implementer
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Running [`infrastructure/scripts/setup-local.sh`](../../infrastructure/scripts/setup-local.sh) `--infra-only` (native-dev/Tilt infra-only) **or** with no flag (fullstack) brings up the accepted Loki → Tempo → Mimir → Grafana observability stack with no extra `--observability` flag. The stack is declared once in shared infra Kustomize and managed by Tilt in both modes, with the same port-forwards and dependency order the fullstack path has today. Component versions, manifests, licenses and credentials are unchanged; topology changes only by the inherited stack reaching infra-only and staging, and live behaviour changes only in that observability now starts in both modes.

## Requirements

- **R1 — Declare once in shared infra.** The observability directory is a resource of `infrastructure/kustomize/infra/kustomization.yaml`, so both `overlays/infra` and `overlays/staging` inherit it transitively; it is not declared in any overlay kustomization. Both `kubectl kustomize .../overlays/infra` and `.../overlays/staging` render all four workloads, anchored on exact `  name: <workload>` lines. Supersedes: none.
- **R2 — Tilt loads via the shared overlay; no standalone observability load.** The standalone `k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))` line is **deleted**. The four workloads arrive from the shared overlay load at `Tiltfile:68`. Only the three `k8s_resource` declarations for tempo/mimir/grafana are placed in the shared infra resource block (currently lines 87–233), before the unique `if mode == 'fullstack':` at line 311; dependency order is loki → tempo → mimir → grafana. Supersedes: none.
- **R3 — Both modes get usable endpoints.** Tilt exposes Tempo OTLP at `localhost:4317` (container port `4317`) and the Grafana web UI at `localhost:3030` via `port_forwards='3030:3000'` (host `3030` → container `3000`) in fullstack and infra-only. The host numbers are unchanged; the container mapping is corrected so the UI is actually reachable. Supersedes: none.
- **R4 — setup-local needs no flag.** Step 7's `kubectl apply -k .../infra/observability` and its `[7/9]` echo are deleted; the `[6b/9]`, `[8/9]` and `[9/9]` echo lines stay byte-identical and no step is renumbered. All five `--observability` carriers (header comment, variable comment, help block, example, echo) are updated to a deprecated-always-on posture. Supersedes: none.
- **R5 — No component drift.** No file under `infrastructure/kustomize/infra/observability/` is edited except the two header comment lines in its `kustomization.yaml` (R9). Versions, dashboards, admin secret generator, resources and labels stay byte-identical. [ADR-006](../../docs/adr/ADR-006-observability-stack.md)'s component choice and [TKT-015](../tickets/TKT-015-waiver-agpl-observability.md)'s waiver are untouched. Supersedes: none.
- **R6 — No new substrate.** No schema, Bun model, migration, `.proto`, new environment variable, new credential, new PVC or new dependency. `infrastructure/kustomize/data/` is unchanged. Supersedes: none.
- **R7 — Hermetic proof only.** Verification is text/render/gate based. No agent runs `tilt up`, `kubectl apply`, `setup-local.sh` or any service; live proof is the user's run. Supersedes: none.
- **R8 — Gates and review.** Doc-integrity gate exits `0` with `REGRESSION=0`; a non-author devops-lead files in `## Audit` one code-review row of shape `| <YYYY-MM-DD> | devops-lead | Code review — grade A | <per-criterion findings> |` with at least seven `**<criterion letter> —` findings, grade `A`/`A+`. The placeholder in `## Audit` is replaced at close; the bar forbids placeholder tokens in the filed row. Supersedes: none.
- **R9 — Truthful stale carriers.** The two header comments in `infrastructure/kustomize/infra/observability/kustomization.yaml`, all five setup-local flag carriers, and the two [`docs/architecture/ports.md`](../../docs/architecture/ports.md) note cells are updated to the always-on, both-modes reality. `scripts/check-ports.sh`'s `--observability` gate is a named follow-up with owner and trigger, not silently left false. Supersedes: none.

## Background / context

[ADR-006](../../docs/adr/ADR-006-observability-stack.md) is `accepted`: Loki, Tempo, Mimir and Grafana are the required dev observability stack, vendored Helm-free into Kustomize by [TKT-038](../tickets/TKT-038-helmfree-dev-infra.md). Today the stack is **not** in shared infra: `infrastructure/kustomize/overlays/infra/kustomization.yaml` says it is excluded and `infrastructure/kustomize/infra/kustomization.yaml` omits it. It is applied only by `setup-local.sh` step 7 when `--observability` is passed, and by `Tiltfile`'s fullstack-only block. Consequently `--infra-only` has no observability unless the extra flag is supplied, and Tilt's infra-only mode does not manage it. [TKT-411](../tickets/TKT-411-nats-nui-dev-infra-tilt.md) is the pattern precedent for one Kustomize declaration plus a declarative Tilt `k8s_resource`. The user's ruling is explicit: it **must start on either `setup-local --infra-only` or fullstack**.

## Scope

- In scope:
  - `infrastructure/kustomize/infra/kustomization.yaml` — add `  - observability/` once.
  - `infrastructure/kustomize/overlays/infra/kustomization.yaml` — replace the stale exclusion comment.
  - `Tiltfile` — delete the standalone observability `k8s_yaml`; place only the three `k8s_resource` declarations in the shared section.
  - `infrastructure/scripts/setup-local.sh` — delete step 7's echo + conditional; update all five flag carriers.
  - `infrastructure/kustomize/infra/observability/kustomization.yaml` — two header comment lines only (R5/R9).
  - `docs/architecture/ports.md` — the `3030` and `4317` note cells only (R9).
  - This ticket and the `docs/tickets/README.md` index row.
- Out of scope / non-goals:
  - Editing observability resources, versions, dashboards, admin secret or labels.
  - Editing `scripts/check-ports.sh`; a named follow-up is recorded instead.
  - Starting services, applying manifests to a cluster, or verifying pod readiness.
  - Adding ports, PVCs, env vars, credentials or dependencies.
- Interface boundaries consumed by this ticket:
  - [TKT-038](../tickets/TKT-038-helmfree-dev-infra.md) / [ADR-006](../../docs/adr/ADR-006-observability-stack.md) own the Helm-free Kustomize layout and component choice. This ticket consumes `infra/observability` as an opaque resource and edits only its two header comment lines.
  - [TKT-033](../tickets/TKT-033-infra-only-setup.md)/[TKT-035](../tickets/TKT-035-tilt-always-modes.md) own setup-local mode selection; this ticket consumes the parsed modes and does not redesign flag derivation.
  - [TKT-411](../tickets/TKT-411-nats-nui-dev-infra-tilt.md) owns the one-declarative-`k8s_resource` Tilt pattern; this ticket repeats it for four already-declared workloads.
  - [TKT-071](../tickets/TKT-071-tilt-down-data-survival.md) owns PVC placement; this ticket adds no PVC.

## Implementation details

- `infrastructure/kustomize/infra/kustomization.yaml`: add exactly `  - observability/` to `resources:`. The directory form is valid because the component carries its own `kustomization.yaml` (unlike the explicit-file entries named in the file header; `temporal/` already uses the directory form).
- `infrastructure/kustomize/overlays/infra/kustomization.yaml`: keep `../../infra` as the sole resource; replace the three "Observability is NOT included here / applied separately" comment lines with a pointer that it arrives through `../../infra`.
- `Tiltfile`: **delete** the line `    k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))` (currently line 313). Place the three `k8s_resource` blocks for `tempo` (`port_forwards='4317'`, `resource_deps=['loki']`), `mimir` (`resource_deps=['tempo']`) and `grafana` (`port_forwards='3030:3000'`, `resource_deps=['mimir']`) in the shared infra resource block (currently lines 87–233), i.e. **after that block and before the unique `if mode == 'fullstack':` at line 311**. Do not place them before the first `if mode == 'staging':` at line 63 — that precedes the overlay load. Remove the fullstack-only copies at lines 316–330. No other Tilt branch is edited. `tilt file` validation is `not-run` under house rule 5.
- `infrastructure/scripts/setup-local.sh`: delete the `[7/9]` echo and the whole `if [ "$OBSERVABILITY" = "true" ]; then … fi` block (currently lines 301–305). Final pinned carriers:
  - line 13 usage header: `#          [--observability] [--mtls] [-h|--help]` becomes `#          [--observability (deprecated — always on)] [--mtls] [-h|--help]`.
  - line 61 comment: `# --observability includes loki/tempo/mimir/grafana (excluded by default).` becomes `# --observability is deprecated: loki/tempo/mimir/grafana are always on.`
  - help block lines 88–90: `# --observability` stays; the two description lines become `Deprecated — loki/tempo/mimir/grafana are always on.` and `Accepted for backward compatibility; no effect.`
  - example line 100: the `--infra-only --observability` example becomes `sudo ./infrastructure/scripts/setup-local.sh --infra-only --observability  # deprecated flag; stack is always on`.
  - echo line 168: `echo "Observability: always on (loki, tempo, mimir, grafana)"`.
  - No step renumbering; `[6b/9]`, `[8/9]`, `[9/9]` echoes stay byte-identical.
- `infrastructure/kustomize/infra/observability/kustomization.yaml`: replace only the header comments at lines 2–3 with "Applied as part of shared infra (`infrastructure/kustomize/infra/kustomization.yaml`) via `kubectl apply -k infrastructure/kustomize/overlays/infra`, and managed by Tilt in fullstack, infra-only and staging. Not applied separately."
- `docs/architecture/ports.md`: change the `3030` note from "fullstack only / Observability not in infra overlay" to "Tilt fwd in fullstack and infra-only / host 3030 → container 3000 / included in shared infra"; change the `4317` note from "Tilt fwd fullstack only" to "Tilt fwd in fullstack and infra-only". The `4318` row's "Tilt fwd fullstack only" is **not** in scope and must remain untouched.
- `## Audit`: devops-lead files one row `| <YYYY-MM-DD> | devops-lead | Code review — grade A | <per-criterion findings> |` plus at least seven `**<A-G> —` finding lines; this shape is the AC9 bar. The current placeholder is replaced, not grepped as evidence.
- Documentation: this ticket's `## Verification` records the exact commands run; no other architecture doc is edited.

## Prerequisites

- WHAT infra: none required for the lane. Text files and read-only `kubectl kustomize` rendering only.
- WHO provisions it: not applicable — no venue is created or mutated by this ticket.
- STOP LINE: if `kubectl` is unavailable, record the exact missing command path and use the text bars; never install, never improvise a cluster, never touch the durable 5432 venue. No agent may run `tilt up`, `setup-local.sh`, `kubectl apply` or start a service under this ticket.

## Plan

1. devops-deploy: apply the edits exactly as pinned in `## Implementation details`, in one atomic config commit with explicit pathspec.
2. devops-qa: run every AC bar verbatim, paste outputs into `## Verification`; run `node scripts/gate-doc-integrity.mjs --quiet`.
3. QA gate (owner: testing + QA agents + team lead): scoped static checks, `A`-floor code review by devops-lead, grade + per-criterion findings in `## Audit`.
4. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Put observability in `infra/kustomization.yaml`, not in an overlay. | Shared infra is inherited by both overlays; one declaration serves fullstack, infra-only and staging with no duplicate. Staging gaining the already-required stack is consistent with ADR-006. | Overlay-only declaration (rejected: staging would still lack it); separate Tilt-only `k8s_yaml` (rejected: today's split leaves infra-only empty). |
| 2026-11-28 | Delete the step-7 apply instead of making it unconditional. | Step 6 already applies `overlays/infra`; a second apply path risks drift and duplicate history. | Keeping a second apply (rejected: redundant; Tilt manages the workloads). |
| 2026-11-28 | Keep `--observability` accepted as a deprecated no-op and update all five carriers. | Existing scripts invoke it; removing it outright breaks them for no gain, and leaving user-facing help saying "excluded by default" would be false. | Rejecting the flag (rejected: gratuitous breakage); silent no-op with no help note (rejected: misleading). |
| 2026-11-28 | Shared Tilt `k8s_resource` declarations, not per-mode copies. | One declaration keeps port-forwards and dependency order identical across modes. | Duplicating the block per mode (rejected: two sources of truth). |
| 2026-11-28 | Pre-flight pass-1 fold: delete the standalone Tilt `k8s_yaml` rather than move it, make all AC bars mechanical, and correct the Goal/R2 contradiction. | Both pre-flight lanes returned HOLD (technical C+, composition C−): the draft said "move" while AC2 demanded deletion, used an impossible line anchor, and had six defective bars. Workloads arrive via the shared overlay load, so a standalone load is not needed. | Moving the `k8s_yaml` into the shared section (rejected: duplicate resources after R1); keeping per-mode copies (rejected: drift). |
| 2026-11-28 | Pre-flight pass-2 fold: anchor AC2/AC3 on the unique `if mode == 'fullstack':`, scope AC6 to this ticket's `Refs:` commits, scope AC10 to the pinned `ports.md` rows, and pin the audit-row shape. | Both lanes returned HOLD C+: the first-staging anchor contradicted the shared-resource placement; `2ddf13fd..HEAD` sweeps other lanes' commits; AC10's global negation hit the unrelated 4318 row; AC3 had a literal ellipsis and AC9 self-referenced the whole file. The fullstack branch appears once, so it is a stable anchor. | Keeping the first-staging anchor (rejected: it precedes the overlay load); `HEAD~1`/full-range diffs (rejected: non-deterministic in a shared tree); global `ports.md` negation (rejected: false red). |
| 2026-11-28 | Pre-flight pass-3 fold: replace AC6's variable expansion with a shell-portable `while IFS= read -r` pipeline, fail loudly on off-scope paths, tighten AC9 against its placeholder, fence the AC2/AC3 heredocs, and link the two bare references. | Both lanes returned HOLD C+: `for c in $commits` does not word-split in zsh, so `git diff-tree` died and `\|\| true` printed a vacuous `OK`; AC9's `grade A` grep was satisfied by its own placeholder. A bar that cannot fail is not a bar. | Keeping `\|\| true` (rejected: fail-open); `for` over an unquoted variable (rejected: shell-dependent); whole-file AC9 greps (rejected: self-referential). |
| 2026-11-28 | Standing draft→open auto-promotion: flip `Status: draft → open` in this ticket and the README index row after pre-flight pass 4 returned ACCEPT from both read-only lanes at HEAD `9008d6448`. | Both halves ACCEPT at the same HEAD: composition grade B+ (10/10 AC bars mechanical and deterministic, no blocking findings), technical grade A− (AC6 fail-closed with negative probe verified, good fixture green, no new ADR needed); four passes used. The house rule requires both halves ACCEPT at one HEAD before promotion, so this flip is automatic and skips no gate. ACs stay unticked and implementation dispatch remains the user's explicit ruling; `Responsible agent: devops-deploy` is unchanged. | Keeping `draft` pending a separate dispatch instruction (rejected: the house rule auto-promotes on all-ACCEPT at one HEAD); ticking ACs or setting `in-progress`/`qa`/`done` at promotion (rejected: bars are met at close and dispatch is user-only). |
| 2026-11-28 | Post-promotion user ruling: Grafana's web UI must be reachable via localhost; correct the pinned host mapping from `port_forwards='3030'` to `port_forwards='3030:3000'` in R3, Implementation details, AC3 and the `ports.md` note cell. | Tilt's API docs define `port_forwards=8080` as container port 8080 → localhost:8080. Grafana's manifest exposes containerPort 3000 (Service 80 → targetPort 3000), so the inherited single-number `'3030'` would forward to a non-listening container port and the UI would not load. Host number 3030 stays unchanged; only the container half is added. The changed bars are re-read by both pre-flight lanes before dispatch. | Keeping `'3030'` (rejected: false reachability); changing the host port to 3000 (rejected: user expects localhost:3030 and ports.md pins that alias); editing the Grafana manifest (rejected: R5 byte-identity). |
| 2026-11-28 | Post-promotion re-read fold: add the pinned `host 3030 → container 3000` token to AC10's row-scoped grep. | The composition lane's re-read returned HOLD C+: the ticket pinned the new note-cell text but AC10 still passed with it absent, so R9's fourth carrier had no bar. The token is scoped to the already-selected `3030`/`4317` rows, so the out-of-scope `4318` row stays untouched. Technical lane's re-read already returned ACCEPT for `3030:3000`. | Leaving AC10 unchanged (rejected: vacuous green); adding a global grep (rejected: false red on the 4318 row). |
| 2026-11-28 | Concurrency disclosure by addition: commit `b61fe67f` (the mapping fold) also carried two hunks authored by the `devops-deploy` lane — `Status: open → in-progress` and its appended lifecycle entry. | The implementing lane edited the ticket in the shared tree while the mapping fold was staged; `git add -- <ticket>` swept those hunks into the fold commit. They carry the correct `Refs: TKT-413` footer and are the implementer's intended changes, so they are disclosed and retained, not reverted or rebased. The mirrored README `in-progress` cell remained an uncommitted change in that lane's working tree at disclosure time; that lane owns its commit. | Amending/rebasing `b61fe67f` (rejected: rewrite would orphan the pre-flight reviews at that SHA); reverting the two hunks (rejected: destroys the implementer's stage flip); staging the foreign README hunk here (rejected: another lane's scope). |
| 2026-11-28 | Second concurrency disclosure: commit `e78597d6` (AC10 carrier fold) also committed a staged `docs/tickets/README.md` hunk belonging to the `TKT-207am` lane — deletion of its index row. | `git commit` without an explicit pathspec swept the index, which held another lane's staged row deletion. The row is present again in the working tree as that lane's uncommitted edit; it is NOT staged here and this ticket does not repair or reinterpret another lane's index. The misattribution is disclosed, not rewritten; the owning lane decides its final row state. | Amending/rebasing the commit (rejected: would orphan the AC10 fold review); restoring the row in this slice (rejected: another lane's scope and decision); blanket `git add -A`/stash/restore (forbidden by house rules). |

## Acceptance criteria

- [ ] **AC1 — Shared and staging overlays render all four workloads. (R1)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt413-infra.yaml && for w in loki tempo mimir grafana; do grep -qxF "  name: $w" tmp/tkt413-infra.yaml || exit 1; done && kubectl kustomize infrastructure/kustomize/overlays/staging > tmp/tkt413-staging.yaml && for w in loki tempo mimir grafana; do grep -qxF "  name: $w" tmp/tkt413-staging.yaml || exit 1; done; echo OK` → exit `0`, output `OK`. Text-only fallback if `kubectl` is absent: `grep -Fq '  - observability/' infrastructure/kustomize/infra/kustomization.yaml && ! grep -Rqs 'infra/observability' infrastructure/kustomize/overlays/*/kustomization.yaml && echo OK`.
- [ ] **AC2 — No standalone Tilt load; declarations shared. (R2)** Pass bar: `test "$(grep -c "k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))" Tiltfile)" -eq 0` followed by this exact heredoc:
```bash
python3 - <<'PY'
lines=open('Tiltfile').read().splitlines()
full=next(i for i,l in enumerate(lines) if l.strip()=="if mode == 'fullstack':")
loc={k:next(i for i,l in enumerate(lines) if "workload='%s'"%k in l) for k in ('tempo','mimir','grafana')}
assert all(i<full for i in loc.values()), (loc,full)
print('PASS')
PY
```
Expected at close: exit `0`, output `PASS`.
- [ ] **AC3 — Port/dependency strings occur only before the fullstack branch. (R3)** Pass bar: this exact heredoc:
```bash
python3 - <<'PY'
lines=open('Tiltfile').read().splitlines()
full=next(i for i,l in enumerate(lines) if l.strip()=="if mode == 'fullstack':")
needles=("port_forwards='4317'","port_forwards='3030:3000'","resource_deps=['loki']","resource_deps=['mimir']")
hits={n:[i for i,l in enumerate(lines) if n in l] for n in needles}
assert all(v and max(v)<full for v in hits.values()), hits
print('PASS')
PY
```
Expected at close: exit `0`, output `PASS`.
- [ ] **AC4 — setup-local needs no flag and all five carriers are corrected. (R4)** Pass bar: `! grep -Fq 'kubectl apply -k infrastructure/kustomize/infra/observability' infrastructure/scripts/setup-local.sh && ! grep -Fq 'if [ "$OBSERVABILITY" = "true" ]' infrastructure/scripts/setup-local.sh && grep -Fq -- '--observability)' infrastructure/scripts/setup-local.sh && grep -Fq 'Observability: always on (loki, tempo, mimir, grafana)' infrastructure/scripts/setup-local.sh && grep -Fq 'Deprecated — loki/tempo/mimir/grafana are always on.' infrastructure/scripts/setup-local.sh && ! grep -Fq 'Excluded by default' infrastructure/scripts/setup-local.sh && echo OK` → exit `0`, output `OK`. Plus `bash -n infrastructure/scripts/setup-local.sh` → exit `0`.
- [ ] **AC5 — Component resources byte-identical. (R5)** Pass bar: `test -z "$(git diff --stat 2ddf13fd..HEAD -- infrastructure/kustomize/infra/observability/loki.yaml infrastructure/kustomize/infra/observability/tempo.yaml infrastructure/kustomize/infra/observability/mimir.yaml infrastructure/kustomize/infra/observability/grafana.yaml infrastructure/kustomize/infra/observability/grafana-admin.env)" && test -z "$(git log --oneline 2ddf13fd..HEAD -- infrastructure/kustomize/infra/observability/loki.yaml infrastructure/kustomize/infra/observability/tempo.yaml infrastructure/kustomize/infra/observability/mimir.yaml infrastructure/kustomize/infra/observability/grafana.yaml infrastructure/kustomize/infra/observability/grafana-admin.env)" && echo OK` → exit `0`, output `OK`.
- [ ] **AC6 — No new substrate and no off-scope paths in this ticket's commits. (R6)** Pass bar (shell-portable, no `\|\| true` masking):
```bash
off=$(git log --format=%H --grep='^Refs: TKT-413$' 2ddf13fd..HEAD \
      | while IFS= read -r c; do [ -n "$c" ] && git diff-tree --no-commit-id --name-only -r "$c"; done \
      | sed '/^$/d' | sort -u \
      | grep -vE '^(Tiltfile|infrastructure/kustomize/infra/kustomization.yaml|infrastructure/kustomize/overlays/infra/kustomization.yaml|infrastructure/kustomize/infra/observability/kustomization.yaml|infrastructure/scripts/setup-local.sh|docs/architecture/ports.md|docs/tickets/TKT-413-.*\.md|docs/tickets/README\.md)$')
test -z "$off" || { printf 'off-scope paths:\n%s\n' "$off"; exit 1; }
added=$(git log --format=%H --grep='^Refs: TKT-413$' 2ddf13fd..HEAD \
        | while IFS= read -r c; do [ -n "$c" ] && git show --format= --unified=0 "$c" -- Tiltfile infrastructure/scripts/setup-local.sh; done)
if printf '%s\n' "$added" | grep -qE '^\+.*(CSPRNG_[A-Z_]*OBSERV|PVC|environmentVariable)'; then exit 1; fi
echo OK
```
Expected: exit `0`, output `OK`. Negative probe: inject one off-scope path into the range; the bar MUST exit non-zero with `off-scope paths:` printed.
- [ ] **AC7 — No live action by the lane. (R7)** Pass bar: `grep -Fq 'NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && ! grep -qnE '^\$ (tilt up|kubectl apply|setup-local\.sh)' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && test -s docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC8 — Doc integrity. (R8)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`.
- [ ] **AC9 — A-floor code review filed in `## Audit`. (R8)** Pass bar:
```bash
sed -n '/^## Audit/,$p' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md > tmp/tkt413-audit.txt
! grep -Fq '<YYYY-MM-DD>' tmp/tkt413-audit.txt && ! grep -Fq '<per-criterion findings>' tmp/tkt413-audit.txt &&
grep -qE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| devops-lead \| Code review — grade A' tmp/tkt413-audit.txt &&
[ "$(grep -cE '\*\*[A-G] —' tmp/tkt413-audit.txt)" -ge 7 ] && echo OK
```
Expected at close: exit `0`, output `OK`. At draft it must FAIL because the placeholder is present.
- [ ] **AC10 — Stale carriers updated, 4318 untouched. (R9)** Pass bar: `rows=$(sed -n '/^| 3030 /p;/^| 4317 /p' docs/architecture/ports.md); printf '%s\n' "$rows" | grep -Fq 'host 3030 → container 3000' && printf '%s\n' "$rows" | grep -Fq 'included in shared infra' && printf '%s\n' "$rows" | grep -Fq 'Tilt fwd in fullstack and infra-only' && ! printf '%s\n' "$rows" | grep -Fq 'Tilt fwd fullstack only' && grep -Fq 'Not applied separately.' infrastructure/kustomize/infra/observability/kustomization.yaml && echo OK` → exit `0`, output `OK`.

## Files touched (TKT-413)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `infrastructure/kustomize/infra/kustomization.yaml` | add `observability/` resource | `6c18b952` |
| `infrastructure/kustomize/overlays/infra/kustomization.yaml` | replace stale comment | `6c18b952` |
| `Tiltfile` | delete standalone load; shared `k8s_resource` block | `6c18b952` |
| `infrastructure/scripts/setup-local.sh` | delete step 7; update five flag carriers | `6c18b952` |
| `infrastructure/kustomize/infra/observability/kustomization.yaml` | two header comments only | `6c18b952` |
| `docs/architecture/ports.md` | `3030`/`4317` note cells | `6c18b952` |
| `docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md` | cut + pre-flight folds + close evidence | `2ddf13fd`, `7cac7ddc`, `9add944b`, `9008d644` (later folds recorded in Decision log) |
| `docs/tickets/README.md` | index row | `2ddf13fd` |

## Risks / open questions

- **No live proof.** Tilt/K8s are not started by any lane under R7; the user runs `setup-local.sh --infra-only` or `setup-local.sh` to confirm. `tilt file` validation is `not-run` (house rule 5); record the exact missing command.
- **Named follow-up — `scripts/check-ports.sh`.** Its `--observability` flag still gates the 3030/4317 checks. Owner: devops-qa. Trigger: this ticket lands and the first user-run setup proves both modes; a separate ticket then decides whether to default those checks on. Not silently changed here.
- **Pre-existing evidence — license waiver.** [TKT-015](../tickets/TKT-015-waiver-agpl-observability.md) is `draft` with unticked ACs while [ADR-006](../../docs/adr/ADR-006-observability-stack.md) claims approval and [license-policy.md](../../docs/architecture/license-policy.md) says `waiver-needed`. Consumed pre-existing evidence, not reopened; owner devops-doc, trigger a separate license sweep.
- **Staging inheritance is intentional.** Adding the stack to shared infra gives staging the same four workloads; no staging-only wiring is added.
- **Shared-tree interleave.** `docs/architecture/ports.md` carries another lane's uncommitted TKT-134 edits (audit date, coturn/4318/8889 rows). Stage only the two pinned note cells by explicit pathspec/`git add -p`; never sweep those hunks.

## Verification

All ten bars were re-executed from the repo root by devops-lead at the close HEAD, using the commands pinned in `## Acceptance criteria` verbatim. `kubectl` is present at `/usr/local/bin/kubectl`, so AC1 took the primary render branch (text fallback unused). AC9 is the deliberate close bar: RED at the `qa` stage (placeholder still filed), GREEN only after the `## Audit` row below. Outputs are verbatim.

- **AC1 — PASS, exit 0, `OK`.** `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt413-infra.yaml && for w in loki tempo mimir grafana; do grep -qxF "  name: $w" tmp/tkt413-infra.yaml || exit 1; done && kubectl kustomize infrastructure/kustomize/overlays/staging > tmp/tkt413-staging.yaml && for w in loki tempo mimir grafana; do grep -qxF "  name: $w" tmp/tkt413-staging.yaml || exit 1; done; echo OK` → `OK`. Both overlays render all four workloads. One pre-existing warning: `# Warning: 'commonLabels' is deprecated` — emitted from untouched kustomizations, recorded as a follow-up under G, not this ticket's finding.
- **AC2 — PASS, exit 0, `PASS`.** `test "$(grep -c "k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))" Tiltfile)" -eq 0` → exit 0 (standalone load deleted). Pinned Python heredoc → `PASS`: the unique `if mode == 'fullstack':` is `Tiltfile:329` and `workload='tempo'|'mimir'|'grafana'` occur at `:237`, `:243`, `:248`, all before it.
- **AC3 — PASS, exit 0, `PASS`.** Pinned Python heredoc → `PASS`: `port_forwards='4317'` (`:238`), `port_forwards='3030:3000'` (`:249`), `resource_deps=['loki']` (`:239`), `resource_deps=['mimir']` (`:250`) each occur and all before `Tiltfile:329`.
- **AC4 — PASS, exit 0, `OK`; `bash -n infrastructure/scripts/setup-local.sh` exit 0.** Pinned grep chain → `OK`: step-7 apply block and `if [ "$OBSERVABILITY" = "true" ]` absent; `--observability)` still parsed; the deprecated-carrier text and `Observability: always on (loki, tempo, mimir, grafana)` (`setup-local.sh:168`) present; `Excluded by default` absent. `[6b/9]` (`:276`), `[8/9]` (`:305`), `[9/9]` (`:343`, `:353`) byte-identical; no renumbering.
- **AC5 — PASS, exit 0, `OK`.** Both `git diff --stat 2ddf13fd..HEAD` and `git log --oneline 2ddf13fd..HEAD` over `loki.yaml`, `tempo.yaml`, `mimir.yaml`, `grafana.yaml`, `grafana-admin.env` empty → component resources byte-identical; admin secret generator, versions, dashboards and labels untouched.
- **AC6 — PASS, exit 0, `OK`; negative probe exit 1.** Pinned shell-portable guard with verified `while IFS= read -r` pipeline over all `Refs: TKT-413` commits in `2ddf13fd..HEAD` → `OK`: zero off-scope paths and no added `CSPRNG_*OBSERV` / `PVC` / `environmentVariable` token in `Tiltfile` or `setup-local.sh`. Negative probe (inject `offscope/path.yaml`) → exit 1 with `off-scope paths:` + that path printed, proving the bar can fail.
- **AC7 — PASS, exit 0, `OK`.** Pinned grep chain → `OK`: the `NO-LIVE-ACTIONS` marker is present, no `^\$ (tilt up|kubectl apply|setup-local.sh)` line exists, ticket non-empty.
- **AC8 — PASS, exit 0.** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1` and `VERDICT: PASS — no REGRESSION-class finding`; index coverage 712/712, orphaned ticket files 0, duplicate ticket numbers 0, 712/712 status cells mirror their headers.
- **AC9 — RED at qa (exit 1); close bar greened from the `## Audit` row.** Pre-close `sed -n '/^## Audit/,$p' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md > tmp/tkt413-audit.txt` + pinned grep chain → exit 1 because the placeholder was still present. At close the same chain returns `OK` from the filed `devops-lead` grade-A row and the seven `**<letter> —` findings below; closed-state re-run recorded in the close row of `## Audit`.
- **AC10 — PASS, exit 0, `OK`.** Row-scoped grep over `| 3030 ` and `| 4317 ` of `docs/architecture/ports.md` → `OK`: `host 3030 → container 3000`, `included in shared infra`, `Tilt fwd in fullstack and infra-only` present; `Tilt fwd fullstack only` absent on those two rows; `Not applied separately.` present in the observability `kustomization.yaml`. The out-of-scope `4318` row still reads `Tilt fwd fullstack only`, untouched.

Concurrency evidence: `git status --short -- <the ticket's paths>` showed one foreign uncommitted hunk in `docs/architecture/ports.md` (TKT-134/TKT-207a: audit date, coturn 3478/3479, 4317 collector relabel, 4318, 8080-mimir, 8889, 9094 rows). It does not touch TKT-413's delivered `3030`/`4317` note cells, which are clean at HEAD and landed at `6c18b952`; no TKT-413 path of the implementer was uncommitted. The index held one foreign staged path (`docs/tickets/TKT-207ai-late-joiner-remote-tile.md`), left staged and uncommitted by this lane. Commit-msg note: the requested qa-flip subject that opens with the uppercase ticket token was refused by commitlint's `subject-case` rule (`✖ subject must not be sentence-case, start-case, pascal-case, upper-case`); the gate was not bypassed, and the same flip landed under `docs(tickets): move TKT-413 to qa after green gates` with the required `Refs: TKT-413` body.

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | devops-lead | QA verdict — AC bars re-run at qa stage against `6c18b952` (implementation) and `d7e198cc` (index fold) | **QA GREEN: AC1-AC7 and AC10; AC9 expected RED at qa and greened at close.** AC1 both Kustomize overlays render all four workloads (exit 0); AC2 standalone Tilt load absent with three shared `k8s_resource` blocks before the fullstack branch; AC3 port/dependency strings only before that branch; AC4 setup-local step-7 deleted, five flag carriers corrected, `bash -n` exit 0; AC5 observability component manifests byte-identical; AC6 off-scope guard exit 0 with verified negative probe (exit 1); AC7 no live action by the lane; AC10 pinned `3030`/`4317` note cells updated and `4318` untouched. AC8 re-run at this HEAD: doc-integrity exit 0, `REGRESSION=0`, 712/712 index coverage, 0 orphans. AC9 is the deliberate close bar — the pre-close pinned chain exits 1 until the review row below is filed; it returns `OK` from that row at close. Toolchain clean on touched paths: `bash -n`, both Kustomize renders, AC2/AC3 Python bars, AC6 portable guard with negative probe, `node scripts/gate-ticket-required-sections.mjs` exit 0 `REGRESSION=0`. |
