<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-414c — Loki memberlist join target (lettered child of TKT-414)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx
- **Status:** draft
- **Responsible agent:** devops-deploy (implementer accountable for the next action)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Loki starts with a resolvable memberlist join target, stops polling a nonexistent Consul at `localhost:8500`, and becomes Ready so Tilt releases `tempo → mimir → grafana → otel-collector` and the host `4317` port-forward binds. No new component, credential, port or host dependency; native-dev file logging and Grafana credentials unchanged.

## Requirements

- **R1 — Non-empty memberlist join.** `infrastructure/kustomize/infra/observability/loki.yaml` `memberlist.join_members` contains `loki-memberlist:7946` — the headless `loki-memberlist` Service at `loki.yaml:106-128`, TCP 7946. The `loki` ClusterIP Service exposes only 3100/9095 (`loki.yaml:155-181`) and is explicitly not the join target. Supersedes: none.
- **R2 — No Consul dependency.** No new Consul manifest, env var, hostname or port is introduced; Loki's documented memberlist auto-selection for ring kvstores is the mechanism. Supersedes: none.
- **R3 — Byte-narrow fix.** Only the `join_members` value changes; no other Loki setting, TKT-414b collector config, Tilt stanza or dashboard is edited. Supersedes: none.
- **R4 — Hermetic proof.** Agents run text greps and `kubectl kustomize` renders only; the live restart and readiness check are user-run. Supersedes: none.
- **R5 — A-floor review.** A non-author devops-lead grades the one-line config fix (seven criteria, `A` floor) and files the grade in `## Audit`. Supersedes: none.

## Reproduction (bugfix requirement)

**Steps to reproduce (user-run, 2026-11-28):** after TKT-414b landed and `tilt up` was running, inspect `kubectl -n csprng logs sts/loki`; observe repeated `level=error ... caller=client.go:157 msg="error getting key" key=collectors/scheduler err="Get \"http://localhost:8500/v1/kv/collectors/scheduler\": context canceled"` at ~1 s intervals (user pasted timestamps `13:39:09Z`–`13:39:11Z`, tagged `verify` — no agent ran the cluster). Tilt UI showed Loki running but Tempo stuck waiting on Loki; `http://localhost:4317/` returned `ERR_CONNECTION_REFUSED`.

**Expected:** Loki's `/ready` succeeds, no `8500` polling, Tilt releases the dependency chain, and `4317` binds. **Actual:** Loki falls back to default Consul ring kvstore because `memberlist.join_members: []` at `loki.yaml:52-53`; readiness never succeeds and the chain stalls.

**Reproduces on:** [TKT-414b](../tickets/TKT-414b-otel-collector-tilt-wiring.md) close `6f8e1c3ec` / Tilt infra-only, 2026-11-28; log timestamps `13:39:09Z`–`13:39:11Z` (user-provided, `verify`).

**The fix:** change `memberlist.join_members: []` to a list containing `loki-memberlist:7946` in `infrastructure/kustomize/infra/observability/loki.yaml:52-53`. Loki docs: memberlist is auto-selected for ring kvstores only when at least one `join_members` entry is defined; the headless Service `loki-memberlist` already exposes TCP 7946 (`:106-122`) and `replication_factor: 1` is set.

## Background / context

TKT-413 made the observability stack start in both Tilt modes; TKT-414b added the OTEL Collector and the `allow_structured_metadata: false` fix. Neither AC checked Loki **readiness**, so the Consul fallback defect was not caught. `collectors/scheduler` is the Consul KV key Loki polls for scheduler/ring discovery; no Consul service exists in this cluster. This is a narrow config repair, not an ADR change — ADR-006a remains `accepted`.

## Scope

- In scope: the one-line `join_members` change in `loki.yaml`; this ticket and its index row.
- Out of scope / non-goals: other Loki settings, collector config, Tiltfile, Grafana, deployed cluster, live restart/readiness proof by agents, browser GET semantics on the gRPC port.
- Interface boundaries: TKT-413 owns the shared-infra Kustomize placement; TKT-414b owns the collector and the one-line Loki metadata fix already landed — this ticket changes a different line only. ADR-006a owns topology and is untouched.

## Implementation details

- Exact edit: replace `      join_members: []` with `      join_members: [loki-memberlist:7946]`. No alternative spelling is accepted.
- Do not add `consul:` config, a Consul Service, an env var, or a new port; memberlist auto-selection is the intended carrier.
- User runs `tilt trigger loki` if Tilt does not reapply the ConfigMap automatically; agents do not start or restart services.
- `http://localhost:4317/` is an OTLP gRPC endpoint; the correct user probe after unblocking is `nc -z localhost 4317`, not a browser GET.

## Prerequisites

- WHAT infra: none for the lane; read-only `kubectl kustomize` render only.
- WHO provisions it: not applicable.
- STOP LINE: if `kubectl` is unavailable, record exact missing command and use text bars only; never improvise a venue or touch the durable cluster.

## Plan

1. devops-deploy: land the one-line config change in one scoped commit after pre-flight ACCEPT.
2. devops-qa: run both AC bars verbatim; run doc-integrity gate; paste outputs.
3. QA gate: `A`-floor code review by devops-lead with per-criterion findings in `## Audit`.
4. Lead close-out: tick ACs from evidence, file SHAs, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Add `loki-memberlist:7946` as the sole memberlist join target. | Empty `join_members` leaves Loki's ring kvstore defaulting to Consul `localhost:8500`; the headless memberlist Service already exists and replication factor is 1, so a self-join is sufficient for single-binary dev. | Deploy Consul (rejected: new component, credential and port, out of scope); `inmemory` ring stores on each component (rejected: multiple explicit settings and divergence from the chart's memberlist setup); changing `scheduler_address` (rejected: doesn't address the ring kvstore default). |
| 2026-11-28 | Consolidate the duplicate TKT-415 draft into this lettered child; free the `415` number for reuse. | User ruling. TKT-415 was cut at `15c8a03e1` for the identical Loki memberlist fix; keeping TKT-414c preserves the TKT-414 family link and releases the numeric ID. TKT-415's `loki:7946` value is self-contradictory — the `loki` ClusterIP Service exposes only 3100/9095 (`loki.yaml:167-177`) and does not carry 7946, while the headless `loki-memberlist` Service does (`loki.yaml:106-128`) — so this ticket keeps `loki-memberlist:7946` rather than importing the broken value. The TKT-415 file is deleted and its README row replaced by this ticket's row in the same commit. | Keeping both drafts (rejected: duplicate scope and two owners for one line); adopting TKT-415's `loki:7946` verbatim (rejected: unresolved DNS/port mismatch); closing TKT-415 as a done tombstone (rejected: the user wants the number freed and reusable). |

## Acceptance criteria

- [ ] **AC1 — Join target present. (R1/R3)** Pass bar: `grep -Fq 'loki-memberlist:7946' infrastructure/kustomize/infra/observability/loki.yaml && ! grep -Fq 'join_members: \[\]' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Rendered overlay carries it. (R1/R4)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt414c-infra.yaml && grep -Fq 'loki-memberlist:7946' tmp/tkt414c-infra.yaml && echo OK` → exit `0`, output `OK`. Text-only fallback if `kubectl` absent: record `not-run` with exact missing command and use AC1.
- [ ] **AC3 — No new substrate. (R2/R3)** Pass bar: `files=$(git log --format= --name-only --grep='^Refs: TKT-414c$' 113beef90..HEAD | sed '/^$/d' | sort -u); printf '%s\n' "$files" | grep -qF 'infrastructure/kustomize/infra/observability/loki.yaml' || exit 1; printf '%s\n' "$files" | grep -vE '^(infrastructure/kustomize/infra/observability/loki\.yaml|docs/tickets/TKT-414c-.*\.md|docs/tickets/README\.md|docs/sessions/.*\.md)$' | grep -q . && exit 1 || echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — No live action by agents. (R4)** Pass bar: `grep -Fq 'NO-LIVE-ACTIONS: no tilt trigger, no kubectl apply, no service start was executed by this lane.' docs/tickets/TKT-414c-loki-memberlist-join.md && echo OK` → exit `0`, output `OK`. User's post-fix readiness check is the live proof, not an agent bar.
- [ ] **AC5 — Doc integrity + review. (R5)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet && sed -n '/^## Audit/,$p' docs/tickets/TKT-414c-loki-memberlist-join.md > tmp/tkt414c-audit.txt && ! grep -Fq 'To be filled' tmp/tkt414c-audit.txt && grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| devops-lead \| Code review — grade A' tmp/tkt414c-audit.txt && [ "$(grep -cE '\*\*[A-G] —' tmp/tkt414c-audit.txt)" -ge 7 ] && echo OK` → exit `0`, output `OK` at close; expected RED at draft on the placeholder.

## Files touched (TKT-414c)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `infrastructure/kustomize/infra/observability/loki.yaml` | one `join_members` line | pending |
| `docs/tickets/TKT-414c-loki-memberlist-join.md` | cut + close evidence | pending |
| `docs/tickets/README.md` | index row + status cells | pending |

## Risks / open questions

- **Live proof is user-run.** The user restarts/reloads Loki and verifies the `8500` errors stop, Loki `/ready` succeeds, and `nc -z localhost 4317` works; agents do not start services.
- **Provenance `verify`.** The pasted error text was not independently re-run by an agent; it is recorded as user evidence.
- **Browser probe.** A browser GET to `4317` is not a valid check for an OTLP gRPC endpoint even after the fix.

## Verification

_To be filled by devops-qa._

NO-LIVE-ACTIONS: no tilt trigger, no kubectl apply, no service start was executed by this lane.

## Audit

_To be filled by devops-lead at close with `grade A` and per-criterion findings._
