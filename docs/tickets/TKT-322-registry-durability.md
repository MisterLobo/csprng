<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Registry durability + pgtest-image automation

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, database, dx
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** author/cutter: project-manager (pending implementer: (pending); testing: (pending); QA: (pending); closer: (pending))
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

<!-- AGENTS-IN-LIFECYCLE (user directive 2026-10-04, binding on new tickets):
  - `**Agents (lifecycle):**` is a LIST, not a single owner. It names EVERY
    agent that touched this ticket's lifecycle, each tagged with its role,
    roles separated by `;`. Two implementers are two entries, not one
    merged name. A role that never happened is omitted — never invent an
    attribution; an agent that has not run yet is written `(pending)`.
  - Roles, in lifecycle order:
      author/cutter — wrote and filed the ticket; opened the index row.
      implementer(s) — wrote the change or the doc. One or more.
      testing — ran the test suite and coverage.
      QA — ran the static gate / filed a gate verdict in `## Audit`.
      closer — the team lead who filed the close verdict + commit SHAs.
  - APPEND-ONLY: a role is added when that agent does the work, in the same
    commit as the work. The field grows left-to-right as the lifecycle
    advances, so the roster is also the record of who signed off, in order.
    Never reorder or delete an entry that already happened; supersede it by
    appending a new dated one.
  - `**Responsible agent:**` is KEPT but SUPERSEDED as the attribution
    record. It now carries exactly one meaning: the single agent
    accountable for the ticket's NEXT action right now (the dispatch
    pointer). It is NOT the roster, and must never be read to infer who did
    the work. It is kept because 6 `.opencode/agents/*-doc.md` definitions
    and `benchmark/benchmark_spike_template.md` select ticket ownership by
    this field NAME; deleting it would orphan that tooling. The lifecycle
    list is the single source of truth for attribution.
  - FORWARD-ONLY: a ticket filed before 2026-10-04 carries no roster and is
    NOT backfilled — fabricating historical attribution is worse than a
    missing field, and a 235-ticket sweep is unreviewable. Absence means out
    of scope for this rule; it does NOT mean "no agent was involved".
-->

<!-- TICKET STRUCTURE (user directive 2026-09-30, binding on new tickets):
  - Child tickets carry the parent number + letter suffix:
    TKT-106a, TKT-106b, TKT-106c…; file `TKT-106a-<short-slug>.md`.
    (TKT-141's next-free-number children 191/192/193 are grandfathered;
    that naming decision is SUPERSEDED for future tickets, not rewritten.)
  - New features split into TWO child axes: (1) PHASE children — design,
    build, research/doc, etc. (e.g. TKT-2XXa-design, TKT-2XXb-build,
    TKT-2XXc-research); (2) SCOPED children — one lane / one close bar
    each, with simple runnable ACs per the AC standard below.
    Parent keeps goal + phase/scope map; children link parent.
  - One ticket = one lane, one close bar. A child that needs a second
    lane is two children.
  - EXCEPTION (user directive 2026-09-30): design-only / spec-only
    tickets do NOT need subtickets. A design or spec ticket is already
    phase-sized — its deliverable is the document/decision itself, and
    splitting it further is bureaucracy, not decomposition. The close
    bar is the accepted artifact, not children closed.
  - TRACKING (user directive 2026-09-30): the parent keeps a subticket
    table — child, status, landing commit SHAs — so reverting is easy
    and safe (reverse-chronological `git revert` per atomic commit).
    Each child landing appends its SHA to the parent map in the same
    pass that files its close evidence; a revert cites the SHA and the
    reason in the same row. No SHA, no traceability; no traceability,
    no close.
-->

<!-- PRIORITY (user directive 2026-10-03, binding on new tickets):
  - REQUIRED on every ticket from this directive forward: exactly one
    `- **Priority:** P<N>` header line, N in 0..10. LOWER number = HIGHER
    priority — P0 is the highest band, P10 the lowest.
  - Header order is fixed: Type → Priority → Tags → Status →
    Responsible agent → Agents (lifecycle) → Created → Linked
    sessions.
  - Priority ORDERS selection among open work. It never overrides a
    ticket's acceptance criteria, the QA gate, or a recorded
    dependency/blocker.
  - The band definitions (which levels mean critical / normal / low /
    no-action-owed) live in `docs/tickets/README.md`. This template
    points at that table and never duplicates it — one source of truth
    for the bands.
  - GRANDFATHERED: tickets numbered BELOW 200 predate this directive and
    MUST NOT be given a `Priority:` line. Backfill covers 200 and up
    only. Absence on a pre-200 ticket means "out of scope for this rule"
    — it does NOT mean P10 / lowest, and those tickets must never be
    read as lowest.
  - TOKEN DISAMBIGUATION: this header field is the ONLY place where the
    bare token `P0`/`P1` means ticket priority. The same tokens already
    carry two other meanings in this corpus, and both are reviewed,
    cross-linked vocabularies that must NOT be renumbered:
      (1) provider-journey step codes — TKT-096 / TKT-097 and
          `docs/design/glossary.md:62` ("Journey step codes (`T1`, `P0`,
          `P1`, `C1–C3`, `T1–T4`)"; the T/P/C scheme originates in
          TKT-044) and `docs/design/front-door/README.md:21`;
      (2) ADR / auth invariant severity — TKT-070 ("P0 invariant
          (auth.md §2)", §-mapped invariants).
    A `P0` anywhere other than this header line is one of the two above,
    never a priority.
-->

## Goal

Make the local in-cluster registry and the durable postgres stack self-healing across Tilt cycles and registry pod recreates: registry bytes survive pod restarts on a 10Gi PVC (not `emptyDir`), the `pgtest-image` Tilt hook repopulates `csprng/pgtest:latest` via Kaniko only when the probe returns 404 (no-op on 200, fail-closed otherwise), postgres gates on that hook, the Kaniko Job is Tilt-visible for logs, and `setup-local.sh` step 6b is non-blocking when postgres is not yet Ready.

## Background / context

The registry at `infrastructure/kustomize/infra/registry/registry.yaml` was `emptyDir`-backed, so a registry pod recreate wiped `csprng/pgtest:latest` and durable postgres (`imagePullPolicy: Always`) went `ImagePullBackOff`. Four uncommitted slices landed in the working tree without a ticket (user ruling: a ticket should have been cut first). This ticket is the retroactive owner. Related: [TKT-071](TKT-071-tilt-down-data-survival.md) (PVCs outside Tilt management), [TKT-196](TKT-196-dev-db-non-superuser-role.md) (L2 role re-asserts in setup-local step 6b).

## Scope

- In scope:
  - Slice 1 — `Tiltfile` + `infrastructure/scripts/ensure-pgtest-image.sh` (pgtest-image `local_resource`, registry resource, postgres gated on pgtest-image).
  - Slice 2 — `infrastructure/scripts/setup-local.sh` step 6b non-blocking (quick probe, skip L2 re-asserts when postgres not Ready, header comments).
  - Slice 3 — durable registry: `infrastructure/kustomize/infra/registry/registry.yaml` (`emptyDir` → PVC `registry-data`), `infrastructure/kustomize/data/registry-pvc.yaml` (10Gi RWO), `infrastructure/kustomize/data/kustomization.yaml` (adds `registry-pvc.yaml`).
  - Slice 4 (in flight) — `pgtest-kaniko` Job as a Tilt-visible resource for logs (`Tiltfile` `k8s_custom_deploy` + `k8s_resource`, no-op until the hook applies the Job).
- Out of scope / non-goals:
  - Product/runtime behaviour changes (no Go/TS/Rust code, no schema, no migrations).
  - Production artifact storage or prod registry (this is local dev image cache only).
  - `pgtest` ephemeral venue storage (stays `emptyDir` by design — disposable scratch Postgres).
  - Deleting `registry-data` PVC (`kubectl delete pvc` / cluster delete) — out of scope; re-apply is a no-op by design.

<!-- SCOPE BOUNDARY RULE (user directive 2026-10-15, binding on new tickets):
  For every interface this ticket CONSUMES, the Scope must state where
  the boundary sits: which half is this ticket's work and which half
  belongs to the ticket that owns the interface. Naming a dependency is
  not enough — "driven against the TKT-207b primitives" without saying
  WHICH primitives this ticket drives leaves the driver unowned (that is
  how the media plane went unbuilt under 16 green ACs, TKT-207c).
  Enforced structurally by `scripts/gate-ticket-scope-clarity.mjs`
  (fail-closed in `.husky/pre-commit`): F2/F3 require both lists to be
  present. The TRUTH of the stated boundaries is graded by QA/review,
  never by the gate. -->

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15, binding on new tickets):
  The details this ticket COMMITS TO — event names, message shapes,
  struct layout, protocol variants, the seam's trait boundary — are
  written in the ticket, not left to the implementer's discretion. A
  detail the ticket does not fix is a detail free to drift from the
  ticket's own ACs.
  For every interface this ticket CONSUMES, state where the boundary
  sits (which half is this ticket's work, which half belongs to the
  owning ticket) — the same boundary rule as Scope, applied to the
  details.
  This section is a STRUCTURAL FLOOR target: the gate proves the
  section is present and non-placeholder. It does not grade quality —
  whether the stated details are sufficient to implement without
  inventing contract decisions is graded by QA/review (scale A+..F,
  B− floor; see docs/house-rules.md, AGENTS.md, and
  .hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md
  §2b). -->

- **Slice 1 — Tilt hook + ordering** (`Tiltfile:77`, `Tiltfile:83`, `Tiltfile:109-112`): `k8s_resource(workload='registry')` (no deps); `local_resource('pgtest-image', cmd='./infrastructure/scripts/ensure-pgtest-image.sh', labels=['infra'], resource_deps=['registry'])` — one-shot at Tilt up / script change; `k8s_resource(workload='postgres', pod_readiness='ignore', resource_deps=['pgtest-image'])` so postgres is not expected to pull until the image is present.
- **Slice 1 script contract** (`infrastructure/scripts/ensure-pgtest-image.sh:1-40`): (1) wait for registry Deployment Available; (2) probe `GET /v2/csprng/pgtest/manifests/latest` via a short-lived `kubectl port-forward svc/registry` (host `$PF_PORT` default 15500; pinned ClusterIP `10.43.109.94` is not dialable from the host); (3) `200` → no-op, exit 0; (4) `404` → create/update ConfigMap `pgtest-dockerfile` from `infrastructure/kustomize/infra/pgtest/Dockerfile`, delete any stale `pgtest-kaniko` Job, apply `infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml`, wait for completion (30m), re-probe; (5) any other result (5xx / unreachable / timeout) → exit 2, fail closed. Exit 1 = build finished but image still absent. Env: `$NAMESPACE` (default `csprng`).
- **Slice 2 — setup-local non-blocking** (`infrastructure/scripts/setup-local.sh:230-275`): header comment states step 6b (L2 role + extension re-asserts) is NON-BLOCKING; quick probe of `deploy/postgres` readyReplicas; if not Ready (e.g. `ImagePullBackOff` pre-repopulate), L2 re-asserts (`role-init.sql`, `ext-init.sql`) are DEFERRED with a warning, never failed; exit stays 0. Completing message tells the operator to re-run after Tilt reports postgres Ready.
- **Slice 3 — durable registry** (`infrastructure/kustomize/infra/registry/registry.yaml:17-32`, `registry.yaml:64-82`): `emptyDir` → `PersistentVolumeClaim` volume `registry-data` with `claimName: registry-data`, mounted at the registry storage path; probes on `/v2/` port 5000; pinned ClusterIP `10.43.109.94:5000` (kubelet/containerd has no DNS for in-cluster names). (`infrastructure/kustomize/data/registry-pvc.yaml:14-27`): `PersistentVolumeClaim` `registry-data` in namespace `csprng`, `ReadWriteOnce`, `storage: 10Gi`, no `storageClassName` (cluster default `local-path`, like every PVC in that directory). (`infrastructure/kustomize/data/kustomization.yaml:9-18`): adds `registry-pvc.yaml` to resources. Apply order is PVC-first then overlay: `setup-local.sh` step 4 applies `infrastructure/kustomize/data` (plain `kubectl apply -k`, never `--force` — force-replace would wipe the bound volume) BEFORE the overlay/Tilt step, so `tilt down` cannot delete it.
- **Slice 4 — Kaniko log visibility** (`Tiltfile:86-106`): `k8s_custom_deploy('pgtest-kaniko', apply_cmd='cat infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml', delete_cmd='true', deps=[...])` makes the hook the applier — `apply_cmd` echoes the Job YAML so Tilt tracks status and streams pod logs; it applies nothing; `delete_cmd='true'` means `tilt down` never deletes a Running build; `k8s_resource('pgtest-kaniko', pod_readiness='ignore', labels=['infra'])`; no `resource_deps` BY DESIGN (watch immediately, in parallel with `pgtest-image`); no-op until the Job exists. The Job stays OUT of kustomize resources on purpose — Tilt must not recreate it on every `tilt up`.
- **Consumed-interface boundaries** (which half is this ticket's work vs the owning ticket's):
  - Registry Service/ClusterIP `10.43.109.94:5000` — this ticket owns the PVC + probe + hook; the Service/Deployment spec itself (except the volume swap) belongs to [TKT-014](TKT-014-local-infra-cluster.md) / infra lane.
  - Kaniko Job `infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml` — this ticket owns Tilt visibility + hook application; the Job spec belongs to the pgtest-image lane ([TKT-251](TKT-251-pgtest-age-image.md) / [TKT-266](TKT-266-pgtest-vector-ext-init.md)).
  - L2 role/extension SQL (`role-init.sql`, `ext-init.sql`) — this ticket owns the non-blocking deferral; the SQL content belongs to [TKT-196](TKT-196-dev-db-non-superuser-role.md).
  - Data-layer PVCs (`infrastructure/kustomize/data/`) — this ticket owns adding `registry-pvc.yaml`; the directory pattern itself belongs to [TKT-071](TKT-071-tilt-down-data-survival.md).

<!-- PREREQUISITES (user directive 2026-09-30, binding on new tickets):
  If the work requires LIVE INFRA (database, cluster, ports, credentials,
  server binaries, port-forwards, Tilt/K8s context), the ticket MUST carry
  either a `## Prerequisites` section or a prereq subticket (e.g.
  `TKT-2XX0-provision`), stating: WHAT infra (exact hosts/ports/roles),
  HOW to reach it (command or context), WHO provisions it (owner lane),
  and the STOP LINE — what the lane does if unreachable (record the
  missing path and stop; never improvise access, never touch shared
  venues as fallback). Venue is asserted before use, never assumed.
  A ticket whose proof needs infra it does not provision gets the
  prereq subticket first; implementation slices never provision inline.
-->

## Prerequisites

- WHAT: local k3d cluster (`csprng` namespace), running `registry` Deployment + Service (ClusterIP `10.43.109.94:5000`), durable `postgres` Deployment.
- HOW: `kubectl` against the local kubeconfig; host-side `kubectl port-forward svc/registry -n csprng 5000:5000` for `/v2/` inspection; `tilt` via `Tiltfile`.
- WHO: devops lane (this ticket's lanes own the manifests; cluster provisioning belongs to the infra lane).
- STOP LINE: if the cluster/registry is unreachable, record the missing path and stop — never create a new cluster, role, or database as fallback and never point tests at port 5432.

## Plan

1. Land Slice 3 first (apply order): `kubectl apply -k infrastructure/kustomize/data` to bind `registry-data`, then apply/verify the overlay `registry` Deployment — PVC must exist before the Deployment mounts it.
2. Land Slice 1 (Tilt hook + gate ordering), then Slice 2 (setup-local non-blocking), then Slice 4 (Kaniko log visibility) — 4 commits, one per slice, `Refs: TKT-322` on each.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-06 | Cut one parent ticket (TKT-322) owning all 4 slices instead of 4 child tickets | The 4 slices are one close bar (postgres pulls after registry recreate) and already landed as uncommitted work; splitting now would re-file work that is already done | 4 child tickets — rejected: over-decomposition of landed work; the ticket structure rule targets future multi-lane features, not retroactive ownership |
| 2026-11-06 | PVC (`registry-data`, 10Gi RWO, local-path) over `emptyDir` | `emptyDir` loses `csprng/pgtest:latest` on registry pod recreate → postgres `ImagePullBackOff`; PVC survives Tilt cycles, pod recreates, node/cluster restarts; re-apply is a no-op so reruns are safe | `emptyDir` — rejected: root cause of the outage this ticket fixes; `hostPath` — rejected: node-local pinning heavier than local-path default and harder to clean up |
| 2026-11-06 | Tilt `local_resource` hook (`pgtest-image`) over a CronJob / initContainer | The hook runs at Tilt up when the registry is Ready and the dev workflow is already running; probe-first (200 = no-op) means warm `tilt up` never rebuilds; CronJob would rebuild on a timer with no Tilt lifecycle | CronJob — rejected: periodic rebuilds waste Kaniko cycles and decouple from dev flow; initContainer — rejected: only runs at pod start, not on image absence |
| 2026-11-06 | Gate ordering: `postgres` → `pgtest-image` → `registry` (reverse of pull order) | Postgres must not be scheduled to pull before the hook confirms the image; registry Ready is the hook's precondition. Backwards ordering (postgres first) was the `ImagePullBackOff` defect | Gating registry on pgtest-image — rejected: hook needs the registry up to probe it (deadlock) |
| 2026-11-06 | setup-local step 6b non-blocking (defer L2 when postgres not Ready) | Step 6b's L2 role/extension re-asserts need a live postgres; when the image is still being repopulated, failing the whole setup blocks the operator for a transient state — deferring with a warning and a re-run pointer keeps setup working | Failing step 6b — rejected: turns a transient `ImagePullBackOff` into a hard setup abort; infinite wait — rejected: no timeout contract |
| 2026-11-06 | PVC apply order: `kubectl apply -k infrastructure/kustomize/data` (step 4) BEFORE overlay/Tilt | The Deployment mounts `registry-data` at pod create; the PVC must be bound first or the pod stalls in `ContainerCreating`. Data dir lives outside Tilt management so `tilt down` cannot delete the PVC | Single overlay apply — rejected: overlay resources are Tilt-managed and `tilt down` would delete the PVC |
| 2026-11-06 | Priority P5 | README scale: P5 = "Build, CI, and venue enablement — pipelines, local/cluster venues, container/base images; no product behaviour changes." This ticket is exactly that; it blocks the durable postgres stack but no product path is wrong today, so P1–P3 do not fit | P1–P3 — rejected: no live-path correctness defect, no data-integrity risk in landed product code, no accepted-decision build in flight |
| 2026-11-06 | Remove `resource_deps=['registry']` from `pgtest-kaniko-logs` (Tiltfile) — no Tilt-graph dep on `registry` or `pgtest-image` | Live `kubectl logs -f` streaming must start on `tilt up` in parallel with `pgtest-image`; Tilt serialises `local_resource`s on the shared registry gate, so the watcher appeared Waiting on `pgtest-image` (which waits on the Job the watcher waits for), creating the apparent cycle. No-deps is how live streaming avoids waiting on the Job it is waiting for; the read-only poller needs no registry gate | Keeping the shared `registry` dep — rejected: serialisation on the shared gate re-creates the circular appearance; gating on `pgtest-image` — rejected: retained-logs-only trade, no live tail during the build |

<!-- DOC-AGENT RULE (user directive 2026-09-30, binding):
  A team doc agent touching another lane's ticket own is a GUEST in that
  file. It MUST ensure the owning agent's ticket structure is not broken:
  (1) verify decision-log table integrity BEFORE and AFTER every edit —
  contiguous pipe-prefixed rows, uniform cell counts, no blank-line
  splits, no reflowed/reworded/reordered rows; (2) additive-only — file
  the requested record, never repair, reformat, or "clean up" existing
  rows (table-split repairs belong to the owning lane); (3) narrow scope
  — only the requested change, one ticket per edit, never batch across
  tickets; (4) never run formatters over ticket files (prettierignored
  per d1117fc — a reflowed table is a broken table). A doc edit that
  breaks the table is worse than no edit: revert it and report.
-->

## Acceptance criteria

<!-- AC STANDARD (2xx+; user directive 2026-09-30, binding on new tickets):
  1. Direct to the point: each AC names ONE checkable outcome, no compound
     conditions. If an AC needs "and", split it.
  2. Runnable + agent-verifiable: every AC carries its own pass bar — the
     exact command (or probe) and the expected output/exit code — so any
     agent can run it and paste the result. No AC may require a manual
     check by the user, an eyeball test, or "confirm in the UI by hand".
  3. No recursive ticket dependencies: an AC must never be satisfiable only
     by opening another ticket. Cross-ticket coordination goes in Scope/
     Risks as a named handoff with an owner, never inside an AC box.
     (Pre-2xx tickets with chained ACs are grandfathered, not rewritten.)
  4. Decomposition: a big feature ticket MUST be broken into scoped
     dependent tickets first (parent keeps goal + map; children carry
     simple runnable ACs per rules 1–3), each independently landable and
     gateable. One ticket = one lane, one close bar.
-->

<!-- SUBTICKET EXECUTION (user directive 2026-09-30, binding on new tickets):
  1. Test ownership: if the work adds a test suite, a SUBTICKET owns
     running it (venue, command, pasted output) and its run serves as
     the parent's QA evidence. Execution subticket, acceptance parent:
     the subticket produces the run; the PARENT DRI checks the box.
     One file never plays and referees.
  2. Parent close = children closed + ONE parent-owned end-to-end AC.
     Children-closed boxes make the close mechanical; the parent proof
     (composed behavior on a real venue) is what stops N green parts
     from passing as a working whole.
  3. Order constrains START, never CLOSE. Subtickets run in letter
     order; each closes on its own ACs alone. Forward order only —
     no backward gates (a later ticket must never hold an earlier
     one's close hostage), no close conditioned on another ticket's
     future state.
  4. Handoff is a line, not an implication. The closing lane appends
     one handoff line to the parent map (next ticket, entry state,
     pointer to close evidence) in the same commit as its last
     checked box. No line, no close.
  5. Parallel by default. Sequential only where the plan states the
     dependency (irreversible steps, detector-before-change). Letters
     encode order; the plan says which adjacencies are gates.
  6. Parent follows the children (user directive 2026-10-04). First
     child start flips parent `open` → `in-progress` (no-op if already
     there; mirror the index in the same commit). Each close appends
     handoff line(s) per the parent plan's adjacencies — one next
     ticket if sequential, one per next ticket if parallel, max 2
     running at once. A wider front runs in waves: the plan names
     wave 1 (2 tickets) and the handoff fires wave 2 on the first
     close; order within/between waves by the README tie-break
     (blocking breadth → open-AC depth → older Created). When all
     children are closed, the final handoff points at the parent's
     own end-to-end AC and DRI verdict, which alone closes the
     parent — children-closed never auto-closes it.
-->

- [ ] AC1 — PVC is bound at 10Gi RWO: `kubectl -n csprng get pvc registry-data -o jsonpath='{.spec.resources.requests.storage} {.spec.accessModes[0]} {.status.phase}'` exits 0 and prints `10Gi ReadWriteOnce Bound`.
- [ ] AC2 — PVC is in the data kustomization: `grep -c 'registry-pvc.yaml' infrastructure/kustomize/data/kustomization.yaml` exits 0 and prints `1`.
- [ ] AC3 — Registry Deployment mounts the PVC (no emptyDir): `grep -n 'claimName: registry-data' infrastructure/kustomize/infra/registry/registry.yaml` exits 0, and `grep -n 'emptyDir' infrastructure/kustomize/infra/registry/registry.yaml` exits 1 (no match).
- [ ] AC4 — Shell syntax clean: `bash -n infrastructure/scripts/ensure-pgtest-image.sh && bash -n infrastructure/scripts/setup-local.sh` exits 0 with no output.
- [ ] AC5 — Tiltfile evaluates clean: `tilt alpha tiltfile-result --file Tiltfile` exits 0 and the result contains `pgtest-image` and `pgtest-kaniko-logs` resource names.
- [ ] AC6 — Manifests dry-run clean: `kubectl apply -k infrastructure/kustomize/data --dry-run=client; kubectl kustomize infrastructure/kustomize/infra/registry` exits 0.
- [ ] AC7 — Registry survives a pod recreate: `kubectl -n csprng delete pod -l app=registry; sleep 10; kubectl -n csprng get pod -l app=registry` exits 0 with the pod `Running 1/1`.
- [ ] AC8 — Probe returns image after recreate + repopulate: `curl -s -o /dev/null -w '%{http_code}' http://localhost:5000/v2/csprng/pgtest/manifests/latest` prints `200` after the hook repopulates (run via `kubectl port-forward svc/registry -n csprng 5000:5000` on the host).
- [ ] AC9 — Hook is a no-op when warm: `./infrastructure/scripts/ensure-pgtest-image.sh` exits 0 with no Kaniko Job created (no `pgtest-kaniko` Job exists after the run).
- [ ] AC10 — Hook rebuilds on 404 only: after `kubectl -n csprng delete deployment registry` (or registry data wipe) and a fresh `tilt up`, `./infrastructure/scripts/ensure-pgtest-image.sh` creates the `pgtest-kaniko` Job; any probe 5xx returns exit code 2.
- [ ] AC11 — Postgres pulls the repopulated image: `kubectl -n csprng rollout status deployment/postgres --timeout=120s` exits 0 (no `ImagePullBackOff`).
- [ ] AC12 — setup-local is non-blocking when postgres is not Ready: with postgres `ImagePullBackOff`, `./infrastructure/scripts/setup-local.sh` exits 0 and prints `[6b/9] Re-asserting dev app role (TKT-196 L2, non-blocking)...` + the "postgres not ready yet; skipping L2 re-asserts" warning.

<!-- AC WAIVERS (user directive 2026-10-07, binding): a `done` ticket may not
  carry an unticked AC box (`- [ ]`) unless the box is waived. A waiver is
  recorded TWICE, and both halves are required — enforced by
  `scripts/gate-done-ac-ticked.mjs` (fail-closed in `.husky/pre-commit`):
  (1) an INLINE UPPERCASE token on the AC line itself:
        `WAIVED`   — the criterion is not required for this ticket.
        `DEFERRED` — the criterion is real, but its verification moved to a
                     named follow-up (name it in the Reason cell).
      Uppercase only: lowercase `deferred`/`waived` in ordinary AC prose is
      NOT a waiver, so a sentence like "the ruling is deferred to TKT-999"
      never marks a box waived.
  (2) a row in the `## AC waivers` section below, naming the AC by the id it
      carries on the line (AC1, AC2, …) with a reason, an approver and a date.
  A half-waiver is refused: an inline token with no row is an unexplained
  hole, and a row with no inline token is invisible to a reader scanning the
  AC list. `closed` tickets are exempt — canceled, superseded and merged are
  legitimate reasons for ACs to go unmet; only `done` is checked.
-->

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

<!-- FILES-TOUCHED REQUIREMENT (user directive 2026-10-13, binding on new tickets):
  Every `done` ticket MUST include a `## Files touched (TKT-XXX)` section
  listing every file modified or created while working on the ticket. This
  section:
  - Lists each file path with a brief description of the change
  - Includes the commit SHA(s) that introduced each change, formatted as
    `Refs: TKT-XXX` in commit messages or `SHA1` hex strings (40-char)
    alongside each file entry
  - Is placed after the Audit section (or at the end if no Audit exists)
  - Follows the append-only principle — never rewrite, reorder, or delete
    existing rows; supersede with a new dated entry if the scope changes
  - Serves as the canonical record of scope, complementary to the Decision
    log (which records why) and the Plan (which records what was planned)
  - Is checked by the Supervisor as part of the close-out gate: a `done`
    ticket found without a `## Files touched` section is incomplete and
    stays `in-progress` until the section is added
  - New tickets MUST include this section from the outset; it is not
    optional or addable after the fact
  - Exception: design-only / spec-only tickets may reference "no code
    changes" but must still list the artifacts (doc files, ADRs, etc.) that
    were created or modified, with commit SHAs where applicable -->

<Commands run and their evidence, e.g. `npx nx run @csprng/web:test` — output summary.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

<!-- AUDIT RULE:
  - QA result MUST be logged here, not only in `## Verification`.
    Each gate row names the owner agent, the exact command, the exit
    code / output summary, and the date.
  - Row ORDER is the gate order: test → static → **code review** → doc integrity → close.
    The doc-integrity gate is the FINAL gate and always sits immediately
    above the close-verdict row. It is READ-ONLY: it reports, it never
    edits, and every finding is classed REGRESSION (blocks) vs
    HISTORICAL-DISCLOSED (reported, never blocked, never rewritten) —
    a pre-existing finding is never a reason to rewrite history.
  - Every landing commit for this ticket MUST be listed here with its
    full SHA (`git log --format='%H %s'`) and one-line scope note.
    No SHA, no traceability; no traceability, no close.
  - The team-lead close verdict is a dated row citing the QA rows +
    the commit SHAs it closes on. Status flips to `done` only in the
    same commit that files this verdict.
-->

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- New-cluster gap: PVCs are node-local (`local-path`), so `k3d delete` / cluster delete binds empty — the hook's 404 → Kaniko repopulate path is the recovery, verified by AC10.
- Port `15500` for the hook's short-lived port-forward must be free; a collision surfaces as probe failure (exit 2), not a rebuild.
- Registry images besides `pgtest` (gateway/core/signal/ai/ops docker_build pushes) also live on the same PVC — eviction policy for stale local images is out of scope; 10Gi is headroom, not a cap.
- In-flight Slice 4 (`pgtest-kaniko` Tilt visibility) must land on this ticket before close; uncommitted at cut time.
