<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-292 child — the G→P hop is routable in the deployed topology: `AI_GRPC_URL` reaches the AI Service, and the AI Service exposes P's gRPC port

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, backend
- **Status:** draft
- **Responsible agent:** devops-lead
- **Agents (lifecycle):** author/cutter: supervisor; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent ticket:** [TKT-292](TKT-292-g-p-embed-hop-degradation.md) (the G→P embed-hop degradation parent — the scope map this child implements)
- **Related:** [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md) (the P-runtime probe mismatch — `draft`, P1; **owns the probe-path half and is not edited by this ticket**), [TKT-060](TKT-060-ai-http-grpc-server.md) (the AI HTTP+gRPC server — `done`)

## Goal

The deployed G→P embed hop is routable. When this ticket is done: the Core Deployment sets `AI_GRPC_URL` to the AI Service's **gRPC** address, the AI Service exposes P's gRPC port alongside its HTTP port, and the `ai-config` ConfigMap carries the gRPC port so P binds and is reachable at the port the Service publishes.

## Background / context

The G→P hop dials a target that **no deployment ever sets**. The evidence:

1. **`AI_GRPC_URL` is read but never supplied.** `apps/core/internal/config/config.go:70` reads `AIGRPCURL: GetEnv("AI_GRPC_URL", "localhost:50053")`, and the value is consumed at `apps/core/internal/server/server.go:1060`. **No manifest sets it and no `env.example` carries it** — the Core Deployment's env block carries only `PORT` (`infrastructure/kustomize/base/core.yaml:27-32`), and the `core-config` ConfigMap carries only `PORT=8080` (`infrastructure/kustomize/base/kustomization.yaml:26-28`). **So in the deployed topology Core dials `localhost:50053` inside its own pod**, where nothing listens.
2. **The AI Service publishes only the HTTP port.** `infrastructure/kustomize/base/ai.yaml:53-65` publishes `port: 8080 → targetPort: 8080` and the container declares only `containerPort: 8080` (`:24-26`). P's gRPC server binds `0.0.0.0:{GRPC_PORT}` at `apps/ai/src/grpc_server.py:73-75`, with `GRPC_PORT` defaulting to **50053** (`apps/ai/src/config.py:42`) — and that port is neither a containerPort nor a Service port. **The repo's own port map records this:** `docs/architecture/ports.md:64` — *"| 50053 | TCP | ai | FastAPI in-process gRPC (health + Signal proxy) | Env `GRPC_PORT`; **pod exposes HTTP only** |"*.
3. **The `ai-config` ConfigMap carries only `PORT`.** `infrastructure/kustomize/base/kustomization.yaml:32-34` generates `ai-config` with `PORT=8080` alone, so `GRPC_PORT` is never supplied to the AI container and P falls back to its code default.

**What this defect produces, and what it does not.** With the target unreachable, the hop cannot produce a timeout: a **refused** connection returns `UNAVAILABLE` quickly, and P's own not-ready and upstream-unreachable paths abort in ~2 ms (`apps/ai/src/embedding_servicer.py:412-427`). **So this defect yields `UNAVAILABLE`, not the `DeadlineExceeded` the parent ticket investigated** — it is **not** the cause of the reported line, and it is cut as its own child precisely so a latency fix cannot be credited with fixing it. It is, however, the reason the deployed path cannot work **at all**, and it is the more severe of the two: one empties a result set under load, the other empties it always.

**The probe-path half belongs to another ticket.** The AI Deployment's liveness **and** readiness probes target `/health` on 8080 (`infrastructure/kustomize/base/ai.yaml:33-44`), and `apps/ai/src/app.py` serves `/healthz` (`:116`), `/readyz` (`:127`) and `/metrics` (`:138`) — **no `/health` route exists**. That mismatch is [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md)'s scope (`draft`, P1, owner `devops-lead`), and **this ticket neither edits that ticket nor its probe block.** The two are coordinated: this ticket makes the **gRPC** face routable; TKT-060a makes the **probe** correct.

**A separate, uncovered probe defect is noted and NOT fixed here.** The **Core** Deployment's readiness probe targets `/ready` (`infrastructure/kustomize/base/core.yaml:39-44`), and Core serves `/readyz` (`apps/core/internal/server/server.go:668`) — so Core's readiness probe 404s in the deployed topology too. **TKT-060a is scoped to the P runtime, so this is not its scope**, and it is recorded in this ticket's `## Risks` as a named follow-up for the Core deployment lane rather than being folded in here: it is Core's own probe, not the G→P hop's routability, and folding it would make this child's close bar cover two defects.

## Scope

- In scope:
  - **The Core Deployment's `AI_GRPC_URL`** — the env var the Core container reads (`apps/core/internal/config/config.go:70`), set to the AI Service's **gRPC** address, in `infrastructure/kustomize/base/core.yaml`.
  - **The `core-config` ConfigMap's `AI_GRPC_URL`** — the value the Deployment references, in `infrastructure/kustomize/base/kustomization.yaml`.
  - **The AI Service's gRPC port** — a published `port`/`targetPort` pair for P's `GRPC_PORT`, in `infrastructure/kustomize/base/ai.yaml`.
  - **The AI container's gRPC `containerPort`** — the matching declaration beside the existing HTTP one.
  - **The `ai-config` ConfigMap's `GRPC_PORT`** — so P binds the port the Service publishes.
- Out of scope / non-goals:
  - **The probe paths.** The AI Deployment's `/health` probes are [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md)'s, and the Core Deployment's `/ready` probe is a named follow-up recorded in `## Risks`. **This ticket edits neither probe block.**
  - **Core's default target value.** `localhost:50053` (`apps/core/internal/config/config.go:70`) is the **local-dev** default and `apps/core/.env` sets it explicitly for the native path; the deployed value is set by the manifest, not by changing the code default.
  - **P's bind port.** `GRPC_PORT`'s default of 50053 (`apps/ai/src/config.py:42`) is P's and is unchanged; this ticket makes the port **published and supplied**, not different.
  - **The embedding behaviour** — the deadline propagation, the admission limit, the shed status, the bounded executor, the off-loop tokenizer and the warmup are [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md)'s.
  - **The G-side log classification, the budget's configurability and the channel tracing** are [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md)'s.
  - **A mesh, a sidecar or a proxy on the G→P path.** There is none in this repo — no `NetworkPolicy`, no Istio, no Linkerd, no Envoy (verified: zero hits outside the Temporal nginx and OpenBao unseal sidecars, neither on this path) — and this ticket adds none.
  - **`docs/architecture/ports.md`'s 50053 row.** Its "pod exposes HTTP only" note becomes stale when this ticket lands; the correction is a docs edit recorded in `## Risks`, not a code change here.

## Implementation details

- **The address form.** `AI_GRPC_URL` is a gRPC **target**, not a URL with a scheme: the dial passes it straight to `grpc.NewClient` (`apps/core/internal/server/embedding_client.go:50`), and gRPC-Go's default resolver treats a bare `host:port` as `dns:///host:port`. **The deployed value is therefore `ai.<namespace>.svc.cluster.local:50053`** — the AI Service's in-cluster DNS name and the gRPC port this ticket publishes — **not** `http://…`, **not** `https://…`, and **not** the HTTP port 8080. **The namespace is `csprng`** (`infrastructure/kustomize/base/ai.yaml:5`), so the value is `ai.csprng.svc.cluster.local:50053`.
- **Where the value lives.** The `ai-config` ConfigMap is the AI service's own configuration (`infrastructure/kustomize/base/kustomization.yaml:32-34`), and the `core-config` ConfigMap is Core's (`:26-28`). **`AI_GRPC_URL` belongs in `core-config`** — it is a **Core** configuration value (`apps/core/internal/config/config.go:70`), read by the Core container — and the Core Deployment references it by `configMapKeyRef`, exactly as it references `PORT` today (`infrastructure/kustomize/base/core.yaml:27-32`). **`GRPC_PORT` belongs in `ai-config`** — it is the AI container's own bind port (`apps/ai/src/config.py:42`).
- **The Service's port.** The AI Service publishes `8080` as `name: http` today (`infrastructure/kustomize/base/ai.yaml:60-63`). The gRPC port is added as a **second** entry with its own `name: grpc` — the Service's `name` field is the one the Service uses to disambiguate multi-port Services, and the two ports must not share a name. **The HTTP port entry is unchanged**; the gRPC entry is additive.
- **The containerPort.** The AI container declares `containerPort: 8080` with `name: http` (`infrastructure/kustomize/base/ai.yaml:24-26`). The gRPC `containerPort` is declared beside it with `name: grpc` and the value from `GRPC_PORT`.
- **The port value is 50053.** P's code default is 50053 (`apps/ai/src/config.py:42`), the repo's port map records 50053 for ai (`docs/architecture/ports.md:64`), and the Service publishes it. **`GRPC_PORT` is supplied explicitly** in `ai-config` so that the published port and the bound port are **the same value by declaration**, not by coincidence of two defaults — a silent divergence here would be exactly the class of defect this ticket exists to remove.
- **The scope boundary on the hop.** The **routing** is this ticket's; the **protocol and the deadline** are not. `AI_GRPC_URL` names a host and a port; the hop's request shape, its bearer forwarding (`apps/core/internal/server/pipeline_wiring.go:419-427`) and its deadline are [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md)'s and the parent's.
- **The scope boundary on P's own configuration.** `GRPC_PORT` is **P's** env var (`apps/ai/src/config.py:42`) and this ticket **supplies** it; it does not change P's code, its default, or its bind behaviour.

## Plan

1. Record in this ticket's decision log: the target address form, the namespace, the port value's single source, and the coordination with [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md) — each with the alternatives rejected.
2. Add `AI_GRPC_URL` to the `core-config` ConfigMap and reference it from the Core Deployment's env block, as a `configMapKeyRef` beside `PORT`.
3. Add `GRPC_PORT` to the `ai-config` ConfigMap, and the gRPC `containerPort` and Service `port`/`targetPort` entry (with its own `name: grpc`) to `ai.yaml`.
4. Render the manifests and confirm the wiring resolves: `kubectl kustomize infrastructure/kustomize/base` → the rendered output carries `AI_GRPC_URL` on the Core Deployment and the gRPC port on the AI Service.
5. Apply the rendered manifests in the cluster (or the sanctioned local venue) and confirm Core reaches P's gRPC face.
6. Record the two named follow-ups — the Core Deployment's `/ready` probe, and `docs/architecture/ports.md`'s 50053 row — with their owners, in `## Risks`.
7. QA gate (owner: testing + QA agents): run the manifest-rendering and wiring checks, and the repo's scoped infra suite; record the results in `## Audit`.
8. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 with `REGRESSION=0`; record the result in `## Audit` immediately above the close-verdict row.
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-22 | **THE DEPLOYED TARGET IS `ai.csprng.svc.cluster.local:50053` — A BARE gRPC TARGET WITH NO SCHEME — AND THE PORT IS DECLARED IN ONE PLACE AND SUPPLIED TO BOTH SIDES.** | `AI_GRPC_URL` is passed straight to `grpc.NewClient` (`apps/core/internal/server/embedding_client.go:50`), and gRPC-Go's default resolver treats a bare `host:port` as `dns:///host:port`, so the value is a **target**, not a URL. The namespace is `csprng` (`infrastructure/kustomize/base/ai.yaml:5`) and P's gRPC port is 50053 (`apps/ai/src/config.py:42`), which is also what `docs/architecture/ports.md:64` records. **The port is declared once and supplied to both sides** — `GRPC_PORT` in `ai-config` (which the AI container binds) and the Service's `targetPort` — so the published port and the bound port are the same value **by declaration**. Two independent defaults that happen to agree today are exactly the pair that silently diverges the next time one of them changes. | `http://ai:8080` (REJECTED: that is the **HTTP** face — the embedding hop is gRPC, and the AI Service's HTTP face is the FastAPI app, not the embedding service); `http://ai:50053` (REJECTED: gRPC-Go's default resolver does not read an `http://` scheme as a gRPC target — the scheme must be absent or a gRPC scheme); `ai:50053` without the namespace (REJECTED: it resolves only inside the ai namespace, and Core lives in `csprng` too but relying on the search-path default is a second thing to get right); the IP of a pod (REJECTED: pods are ephemeral and the Service is the stable name); the gRPC port published but the container not declaring the matching `containerPort` (REJECTED: the `containerPort` declaration is what makes the port discoverable and is the convention every other port in these manifests follows — the AI Service's HTTP port has one). |
| 2026-10-22 | **THIS TICKET MAKES THE gRPC FACE ROUTABLE AND DOES NOT TOUCH EITHER PROBE BLOCK — THE AI PROBE IS TKT-060a's, AND THE CORE PROBE IS A NAMED FOLLOW-UP.** | Two probe mismatches exist and **neither is this ticket's scope**. The AI Deployment probes `/health` on 8080 while the app serves `/healthz` (`infrastructure/kustomize/base/ai.yaml:33-44`; `apps/ai/src/app.py:116,127,138`) — that is [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md)'s exact subject, and it is `draft` with an owner. The **Core** Deployment probes `/ready` while Core serves `/readyz` (`infrastructure/kustomize/base/core.yaml:39-44`; `apps/core/internal/server/server.go:668`) — and **TKT-060a is scoped to the P runtime**, so the Core probe is covered by **nothing**. **Editing another lane's probe block from this lane is exactly the interleave the concurrency protocol forbids**, and folding the Core probe in would give this child two close bars. The Core probe is therefore recorded in `## Risks` with a named owner and a named follow-up. | Editing the AI probe block here (REJECTED: it is TKT-060a's scope and its owner; two lanes editing one file's adjacent lines is the interleave the protocol escalates rather than resolves); editing the Core probe block here (REJECTED: it is a different defect — Core's own readiness, not the G→P hop's routability — and it deserves its own cut with its own close bar); fixing neither and leaving the Core probe unrecorded (REJECTED: an uncovered probe defect that nobody owns is how it stays broken; recording it with an owner is the whole point of naming it). |
| 2026-10-22 | **THE DEFECT IS CUT SEPARATELY FROM THE PARENT'S LATENCY WORK BECAUSE IT PRODUCES A DIFFERENT SYMPTOM — `UNAVAILABLE`, NOT `DEADLINE_EXCEEDED` — AND A LATENCY FIX CANNOT BE CREDITED WITH FIXING IT.** | With the target unreachable the hop cannot time out: a refused connection returns `UNAVAILABLE` quickly, and P's not-ready and upstream-unreachable paths abort in ~2 ms (`apps/ai/src/embedding_servicer.py:412-427`). **The parent ticket's reported line is `DEADLINE_EXCEEDED`, which only a slow P produces** — so this defect is real, severe and **not** the cause of the reported line. Cutting it separately keeps the two findings from being conflated: the latency work fixes a load-dependent emptiness, this fixes an always-empty deployment, and a reader must be able to tell which landed. | Folding it into the parent as one AC (REJECTED: two lanes, two close bars, and the AC would be satisfied by whichever half landed — an AC that a latency fix satisfies is not a routing AC); folding it into [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md) or [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md) (REJECTED: both are runtime slices; neither touches a manifest); leaving it uncut because the deployed path is not the one the report came from (REJECTED: the deployed path is **always** empty, which is worse than the reported condition and would be lost). |

## Acceptance criteria

- [ ] AC1: **The Core Deployment sets `AI_GRPC_URL` to the AI Service's gRPC target.** Pass bar: **Condition 1 (the ConfigMap carries it):** `rg -n "AI_GRPC_URL" infrastructure/kustomize/base/kustomization.yaml` → exit 0. **Condition 2 (the Deployment references it):** `rg -n "AI_GRPC_URL" infrastructure/kustomize/base/core.yaml` → exit 0, **and** the reference is a `configMapKeyRef` — the operator shows the block. **Condition 3 (the value is the gRPC target, not the HTTP face):** the value's port is **50053**, and it is **not** `http://` and **not** `:8080` — the operator shows the value. The conditions are evidenced separately.
- [ ] AC2: **The AI Service publishes P's gRPC port, and the AI container declares it.** Pass bar: **Condition 1 (the container port):** `rg -n "containerPort: 50053" infrastructure/kustomize/base/ai.yaml` → exit 0. **Condition 2 (the Service port):** `rg -n "targetPort: 50053" infrastructure/kustomize/base/ai.yaml` → exit 0. **Condition 3 (the HTTP port is untouched):** `rg -n "targetPort: 8080" infrastructure/kustomize/base/ai.yaml` → exit 0. **Condition 4 (the two Service ports have distinct names):** the Service's `ports` list carries a `name:` on each entry and the two names differ — the operator shows the list. The conditions are evidenced separately.
- [ ] AC3: **P binds the published port, by declaration.** Pass bar: **Condition 1 (the ConfigMap supplies it):** `rg -n "GRPC_PORT" infrastructure/kustomize/base/kustomization.yaml` → exit 0. **Condition 2 (the value is 50053):** the operator shows the literal. **Condition 3 (the AI container consumes it):** `rg -n "GRPC_PORT" infrastructure/kustomize/base/ai.yaml` → exit 0. The conditions are evidenced separately.
- [ ] AC4: **The rendered manifests carry the wiring.** Pass bar: `kubectl kustomize infrastructure/kustomize/base > tmp/tkt292c-rendered.yaml` → exit 0, **and** `rg -n "AI_GRPC_URL" tmp/tkt292c-rendered.yaml` → exit 0, **and** `rg -n "50053" tmp/tkt292c-rendered.yaml` → exit 0, **and** `rg -n "name: grpc" tmp/tkt292c-rendered.yaml` → exit 0. **All four conditions evidenced separately** — the render must succeed, or the bar proves nothing.
- [ ] AC5: **Neither probe block is edited by this ticket, and the Core probe defect is recorded with an owner.** Pass bar: **Condition 1 (the AI probe block is unchanged):** `rg -n "path: /health$" infrastructure/kustomize/base/ai.yaml` → **exit 0** — the AI probe is **still** `/health`, because correcting it is [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md)'s edit and this ticket must not make it. **Condition 2 (the Core probe defect is recorded):** `rg -n "ready" docs/tickets/TKT-292c-ai-grpc-service-routability.md` → exit 0, matching a **named follow-up** for the Core Deployment's `/ready` vs `/readyz` mismatch, with a **named owner**. The conditions are evidenced separately.
- [ ] AC6: **The parent's scope map records this child's landing.** Pass bar: `rg -n "TKT-292c" docs/tickets/TKT-292-g-p-embed-hop-degradation.md` → exit 0, **and** the parent's `## Files touched` section carries a row for `docs/tickets/TKT-292c-ai-grpc-service-routability.md` with this child's landing SHA.

## Verification

Commands run and their evidence (the implementer pastes its own outputs at close):

```
<command 1>  → <exit 0 + summary>
```

### Cut-time bar runs — 2026-10-22 (the bars are proven RUNNABLE; a red bar here is red because the work has not been done)

```
AC1  rg -n "AI_GRPC_URL" infrastructure/kustomize/base/kustomization.yaml → exit 1 (no match — RED BY DESIGN: the ConfigMap does not carry it)
AC1  rg -n "AI_GRPC_URL" infrastructure/kustomize/base/core.yaml         → exit 1 (no match — RED BY DESIGN: the Deployment does not set it)
AC2  rg -n "containerPort: 50053" infrastructure/kustomize/base/ai.yaml → exit 1 (no match — RED BY DESIGN: the container port is not declared)
AC2  rg -n "targetPort: 50053" infrastructure/kustomize/base/ai.yaml     → exit 1 (no match — RED BY DESIGN: the Service does not publish the gRPC port)
AC2  rg -n "targetPort: 8080" infrastructure/kustomize/base/ai.yaml      → exit 0 (the HTTP port is present at :62 — GREEN: it must stay unchanged)
AC3  rg -n "GRPC_PORT" infrastructure/kustomize/base/kustomization.yaml  → exit 1 (no match — RED BY DESIGN: the ConfigMap does not supply it)
AC3  rg -n "GRPC_PORT" infrastructure/kustomize/base/ai.yaml             → exit 1 (no match — RED BY DESIGN: the container does not consume it)
AC4  kubectl kustomize infrastructure/kustomize/base > tmp/tkt292c-rendered.yaml → exit 0 (the render succeeds today — GREEN: the bar needs a renderable input)
AC4  rg -n "AI_GRPC_URL" tmp/tkt292c-rendered.yaml            → exit 1 (no match — RED BY DESIGN)
AC4  rg -n "50053" tmp/tkt292c-rendered.yaml                  → exit 1 (no match — RED BY DESIGN)
AC5  rg -n "path: /health$" infrastructure/kustomize/base/ai.yaml       → exit 0 (the AI probe is present at :35 and :42 — GREEN: AC5 requires it to REMAIN, because it is TKT-060a's edit)
AC6  rg -n "TKT-292c" docs/tickets/TKT-292-g-p-embed-hop-degradation.md → exit 0 (the parent's scope map names this child — GREEN: the map is in place; the landing-SHA row is what the AC additionally requires at close)
```

## Files touched (TKT-292c)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-292c-ai-grpc-service-routability.md` | The cut — the deployment child of the G→P embed-hop degradation family | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-22 | supervisor (cutter) | The cut — the deployment child of the G→P embed-hop degradation family | **No manifest was changed and no test suite was run** for this slice — a `draft` ticket whose AC bars are RED BY DESIGN until the implementer lands them; the cut-time bar runs are recorded in `## Verification`. The defect was established by reading the tree, not by inference: `AI_GRPC_URL` is read at `apps/core/internal/config/config.go:70` and consumed at `apps/core/internal/server/server.go:1060` but is set in **no** manifest and **no** `env.example`; the AI Service publishes only 8080 (`infrastructure/kustomize/base/ai.yaml:53-65`) while P binds `GRPC_PORT` (default 50053, `apps/ai/src/config.py:42`); and `ai-config` carries only `PORT` (`infrastructure/kustomize/base/kustomization.yaml:32-34`). **The repo's own port map already records the gap** — `docs/architecture/ports.md:64` says the pod "exposes HTTP only". The ticket records that this defect yields `UNAVAILABLE`, **not** the reported `DeadlineExceeded`, so it is explicitly **not** credited as the cause of the parent ticket's finding. The cut's own gates (doc-integrity, decision-log table, ticket uniqueness, scope clarity, audit placeholder, touched requirement, session stamp order/future) are recorded in the cutter's report. |

## Risks / open questions

- **The Core Deployment's readiness probe is broken and NO ticket covers it.** `infrastructure/kustomize/base/core.yaml:39-44` probes `/ready`; Core serves `/readyz` (`apps/core/internal/server/server.go:668`). [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md) is scoped to the **P runtime**, so this is uncovered. **Owner: `devops-lead`** — it needs its own cut; it is recorded here rather than folded into this child's close bar. **Until it is cut, Core's readiness never passes in the deployed topology.**
- **The AI probe block is deliberately left broken by this ticket.** `/health` on 8080 (`ai.yaml:33-44`) stays until [TKT-060a](TKT-060a-p-runtime-health-probe-mismatch.md) lands. **This ticket's AC5 pins that the block is UNCHANGED**, so a reader does not read the ticket as having fixed it.
- **`docs/architecture/ports.md:64`'s 50053 row becomes stale when this ticket lands** — its "pod exposes HTTP only" note will no longer be true. **Owner: `devops-doc`**; the correction is a docs edit outside this ticket's scope, recorded here so it is not lost.
- **The AI pod is a single replica with a 2000m CPU limit** (`infrastructure/kustomize/base/ai.yaml:10`, `:45-51`), so it is a single point of failure for the whole search path — and the parent ticket's measurements show its embed capacity is the search path's throughput ceiling. **Owner: `devops-lead`; out of scope here.**
- **The namespace is baked into the manifest.** `ai.csprng.svc.cluster.local:50053` names the `csprng` namespace explicitly (`ai.yaml:5`), so an overlay that moves the AI Service to another namespace must update the value too. **The overlay set was checked: `infrastructure/kustomize/overlays/` sets no `ai-config` or `core-config` values, so no overlay currently contradicts it.**
- **P's readiness is a one-shot probe** (`apps/ai/src/embedding_service.py:668`, `:677-708`), so an AI pod that starts before its upstream is up answers `UNAVAILABLE` forever until it is restarted. That is P-side and belongs to [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md)'s neighbourhood; it is noted here because the deployed topology is where it bites.
- Workspace is dirty with other lanes' work; stage only owned files — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
