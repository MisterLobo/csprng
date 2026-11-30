<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Deploy OTEL Collector in shared infra and retarget Tilt's 4317 endpoint

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, dx, backend
- **Status:** done
- **Responsible agent:** devops-deploy (implementer accountable for the next action; blocked until ADR-006a is accepted)
- **Agents (lifecycle):** Supervisor — author/cutter, index row, round-1 fold; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (closer, pending); devops-deploy — implementer
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

An OTEL Collector runs under Tilt in **both** modes and becomes the single OTLP endpoint on `4317`: OTLP traces are forwarded to Tempo and OTLP logs to Loki, so Core's records (TKT-414a) are visible in Grafana. The host port number and Grafana endpoint stay byte-identical; native-dev file logging is unchanged; deployed-cluster manifests are untouched. Blocked on [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) reaching `accepted`.

## Requirements

- **R1 — Collector in shared infra.** Add `infrastructure/kustomize/infra/observability/otel-collector.yaml` (ConfigMap + Deployment + Service named `otel-collector`) and reference it from that directory's `kustomization.yaml`. The current orphan ConfigMap under `base/` is moved, not duplicated. Supersedes: none.
- **R2 — Pipelines.** ConfigMap keeps OTLP gRPC `0.0.0.0:4317`; traces exporter `otlp/tempo` at `tempo:4317` (insecure dev), logs exporter `loki` at `http://loki:3100/loki/api/v1/push`; drop the unresolved `jaeger:14250` and the unused metrics exporter with recorded reasons. No new port. Supersedes: none.
- **R3 — Tilt retarget.** Move the `4317` host port-forward from `tempo` to `otel-collector`; keep Grafana `port_forwards='3030:3000'` and all other stanzas intact. Supersedes: none.
- **R4 — Loki boots with boltdb-shipper.** Add exactly `allow_structured_metadata: false` to `loki.yaml`'s `limits_config`; keep the Collector on the plain push API, never Loki's native OTLP endpoint. Supersedes: none.
- **R5 — No new substrate.** No PVC, credential, new license row (OTel collector already `cleared` at `license-policy.md:79`), host port other than 4317, or deployed-cluster change. Supersedes: none.
- **R6 — Hermetic proof.** Agents run text bars and `kubectl kustomize` renders only; no `tilt up`, `kubectl apply`, `setup-local.sh` or service start. Supersedes: none.
- **R7 — A-floor review + gates.** Non-author devops-lead grades the config (seven criteria, `A` floor) with per-criterion findings in `## Audit`; `node scripts/gate-adr-review-integrity.mjs --staged` and `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet` are run and recorded. Supersedes: none.

## Background / context

`base/otel-collector-config.yaml` declares OTLP receivers and a `logs → loki` pipeline but is a ConfigMap with no Deployment; traces still target undeployed `jaeger`. ADR-006:66/:168 pins Tempo as the zero-translation OTLP receiver at 4317; ADR-006a supersedes that by reference. TKT-413 exposed `localhost:4317` as Tempo's forward. **Round-1 review defect:** placing the Collector under `base/` made it unreachable in infra-only — `Tiltfile:68` loads `overlays/infra` (→ `../../infra`) in non-staging, while `base` loads only in fullstack (`:335`) and staging (`:66`), with infra-only loading just `base/turn.yaml` (`:389`). The Collector therefore lives under shared infra so `overlays/infra` renders it in both modes. A user-run Loki also rejected its config (`boltdb-shipper` cannot store structured metadata), fixed by R4 without a TSDB migration.

## Scope

- In scope: new `infrastructure/kustomize/infra/observability/otel-collector.yaml`; its kustomization entry; removal of the orphan `base/otel-collector-config.yaml` ConfigMap and its `base/kustomization.yaml` entry; `Tiltfile` 4317 retarget; `docs/architecture/ports.md` 4317 note; `infrastructure/kustomize/infra/observability/loki.yaml` one-line config; this ticket and index row.
- Out of scope: Core code (TKT-414a), other observability manifests, Grafana `3030`, deployed cluster, new credentials/PVCs, live proof by agents.
- Interface boundaries: TKT-414a owns the log exporter; TKT-413 owns Loki/Grafana/Tempo and host ports; ADR-006a owns topology; no dispatch before acceptance.

## Implementation details

- `infra/observability/otel-collector.yaml` contains ConfigMap `otel-collector-config` (moved from `base/otel-collector-config.yaml` and then edited by the rules below, not byte-identical to the old file), Deployment + Service `otel-collector` exposing 4317/4318 in namespace `csprng`. Image: `otel/opentelemetry-collector-contrib` at a release tag with its `sha256:` digest recorded in the manifest comment; `devops-deploy` is the DRI for the exact tag/digest pair, sourced from the upstream release record, and a `STOP LINE` comment is required in the manifest if that digest cannot be verified. No `:latest`; Apache-2.0 is already `cleared` at `license-policy.md:79`, so no new license row is created.
- `base/kustomization.yaml`: remove the `otel-collector-config` ConfigMap generator entry; `infra/observability/kustomization.yaml`: add `otel-collector.yaml` to `resources:`.
- ConfigMap edits: receivers unchanged; traces exporter becomes `otlp/tempo: endpoint: tempo:4317, tls: insecure: true`; logs exporter stays `loki: endpoint: http://loki:3100/loki/api/v1/push`; metrics exporter removed with the decision-log reason (no MeterProvider installed today); `jaeger:14250` removed (Tempo has a Jaeger receiver at 14250 but the configured hostname `jaeger` has no Service).
- `Tiltfile`: delete `port_forwards='4317'` from the `tempo` `k8s_resource`; add shared `k8s_resource(workload='otel-collector', port_forwards='4317', resource_deps=['tempo','loki'])`. Grafana `3030:3000` untouched.
- `loki.yaml`: add `      allow_structured_metadata: false` inside `limits_config` (lines 44–50). User restarts Loki after this lands.
- `ports.md`: 4317 Purpose becomes "OTLP gRPC ingest — Collector → Tempo (traces) and Loki (logs)"; Notes keeps `OTEL_EXPORTER_OTLP_ENDPOINT`.

## Prerequisites

- WHAT infra: none for the lane; read-only `kubectl kustomize` renders and text greps.
- WHO provisions it: not applicable.
- STOP LINE: if `kubectl` is missing, record exact missing path and use text bars only. No agent runs `tilt up`, `kubectl apply` or `setup-local.sh`.

## Plan

1. devops-deploy: land manifest move, config, Tilt, Loki and ports edits in one scoped commit after ADR-006a is accepted.
2. devops-qa: run all AC bars, paste outputs; run doc gates.
3. QA gate: `A`-floor review by devops-lead with per-criterion findings in `## Audit`.
4. Lead close-out: tick ACs, file SHAs, flip `Status` in same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Collector replaces Tempo as the 4317 receiver; traces forwarded to Tempo. | User ruling; one endpoint for traces and logs, matching Core's existing env default. | Tempo direct (rejected: no log consumer); new host port for logs (rejected: user wants 4317). |
| 2026-11-28 | Drop the jaeger exporter and justify dropping metrics. | No Service named `jaeger` exists; no MeterProvider is installed in Core today (metrics.go records it). | Keeping jaeger (rejected: unreachable hostname); deploying Jaeger/Prometheus (rejected: new components out of scope). |
| 2026-11-28 | Set `allow_structured_metadata: false` in Loki's `limits_config`; keep the Collector on `/loki/api/v1/push`. | User-run Loki rejected its config: boltdb-shipper cannot store Structured Metadata or use native OTLP ingestion. | Migrate schema to `tsdb` (rejected: larger data-format change, deferred with owner devops-lead and trigger = first need for structured metadata); Loki native `/otlp/v1/logs` (rejected: same TSDB requirement). |
| 2026-11-28 | Round-1 fold: place the Collector under `infra/observability`, not `base/`, and reconcile E2/E3/Carrier bars. | Reviewers graded C: `base` is not loaded in infra-only, so the Collector and host 4317 forward were unreachable in the mode the ADR promises; E2 rendered the wrong overlay. | Keeping `base/` plus loading `base` in infra-only (rejected: violates TKT-413's "infra-only manages infra only" and adds a second overlay load); hand-fixing the ADR without the ticket propagation (rejected: round 2 would re-raise). |
| 2026-11-28 | Round-2 carry fold: make AC4's `resource_deps` string byte-identical to the plan. | Devops reviewer ACCEPTed the half at B+ but the AC greps `['tempo', 'loki']` while the plan writes `['tempo','loki']` — following the plan would make the bar fail. The E4 carrier misaddress was fixed in the ADR lane (`TKT-414b AC7`). | Keeping both spellings (rejected: unreachable bar); widening the grep with a regex (rejected: unnecessary ambiguity where a byte pin is available). |
| 2026-11-28 | Pre-flight pass-1 fold: correct the ADR-status grep literal, scope AC5 to this ticket's `Refs:` commits with a positive anchor and the index row, strengthen AC2/AC4 to ADR E2/E3, pin the collector image `@sha256:`, command the Audit bar, and rename AC8 to the text outcome it tests. | Both pre-flight lanes returned HOLD at C: `Status: accepted` never matched `**Status:** accepted`; `2ddf13fd..HEAD` swept 19 foreign paths and forbade the in-scope README row; AC4's `4317` grep was already green on tempo and its `ports.md` grep already green at HEAD; E2/E3 assertions and the digest pin had no bars. | Leaving broken literals (rejected: ungreenable); sweeping the shared range (rejected: foreign-lane drift); global greps (rejected: vacuous); duplicating the 4317 forward (rejected: Tilt conflict). |
| 2026-11-28 | Provenance note (`verify`): the user reported a live Loki `CONFIG ERROR` about `boltdb-shipper` vs Structured Metadata at 10:53Z on 2026-11-28. | The exact log text was pasted by the user, not independently re-run by an agent; it is consumed evidence for R4, tagged `verify`. The fix is the pinned one-line `allow_structured_metadata: false`; live restart remains the user's proof. | Treating the pasted error as agent-verified (rejected: no agent ran the cluster); TSDB schema migration (rejected: deferred, larger data-format change). |
| 2026-11-28 | Pre-flight pass-2 fold: satisfiable AC2 object assertions, exact image-pin ownership + STOP LINE, metrics-drop bar, sole-4317 global count, session-file allowlist, template-compatible Audit-row regex, and fenced AC4 heredoc. | Both pass-2 lanes returned HOLD at C+: the `-ge 3` name count was mathematically 2 under the pinned names; a literal `<tag>@sha256:<digest>` placeholder satisfied the old image grep; the Audit regex rejected the canonical template row; a `Refs:` close commit carrying a session section would false-red AC5. | Keeping an ungreenable count (rejected: bar can never pass); inventing a digest in the ticket (rejected: must come from the upstream release); whole-file greps (rejected: vacuous drift). |
| 2026-11-28 | Standing draft→open auto-promotion on pre-flight pass 3 ACCEPT from both read-only lanes at HEAD `f5eecc56`: composition grade B−, technical grade A−, overall B− (B− floor cleared). | Both halves ACCEPT at one HEAD; ADR-006a is accepted; all ADR carriers E2/E3/E4 have satisfiable, fail-closed bars with green/red probes. ACs stay unticked and no implementation lane was dispatched; the README index cell mirrors this flip in the same commit. | Holding `draft` pending a separate dispatch instruction (rejected: house rule auto-promotes); ticking ACs or setting in-progress/qa/done at promotion (rejected: bars are met at close). Advisory follow-ups: mirror the attribute-not-label duty locally, scope `kind:` greps to the Collector object, paste the upstream release URL + 64-hex digest at close. |
| 2026-11-28 | Post-implementation AC5 allowlist correction: include `docs/adr/ADR-006a-otel-collector-at-4317.md` in the off-scope-path filter. | The citation-only ADR amendment `ae573685` carries this ticket's `Refs:` footer but touches the ADR; without the allowlist entry AC5's negative grep would false-red at close even though the slice is in scope. The amendment changed no rule, grade or status, and its citations now resolve. | Widening the filter to all of `docs/adr/` (rejected: would mask genuine ADR drift); re-footing the amendment under another ticket (rejected: it was a TKT-414b close blocker). |
| 2026-11-28 | Implementer pins `otel/opentelemetry-collector-contrib:0.166.0@sha256:3e18fe04181de50bdd72e23ad4a4d6214b54351e63d496f1c58127cc4541ad7f` in the new manifest with a `STOP LINE` comment. | `devops-deploy` is the DRI for the exact tag/digest pair. Release tag `v0.166.0` was read from the upstream release record (`https://github.com/open-telemetry/opentelemetry-collector-releases/releases/tag/v0.166.0`, published 2026-11-24); the 64-hex digest is the multi-arch index `docker-content-digest` returned by `registry-1.docker.io/v2/otel/opentelemetry-collector-contrib/manifests/0.166.0` on 2026-11-28 (seven linux platforms; per-arch digests intentionally not used, so arm64 dev hosts still resolve). No `:latest`; Apache-2.0 was already `cleared` at `license-policy.md:79`, so no new license row. | Inventing or transcribing an unverified digest (rejected: must come from the upstream release record); per-arch digest (rejected: would break arm64 dev hosts); `:latest` or tag-only (rejected: mutable ref). |

## Acceptance criteria

- [x] **AC1 — ADR gate. (R1)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [x] **AC2 — Render includes Collector in both modes' shared overlay. (R1)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt414b-infra.yaml && [ "$(grep -c '^  name: otel-collector$' tmp/tkt414b-infra.yaml)" -ge 2 ] && grep -qxF '  name: otel-collector-config' tmp/tkt414b-infra.yaml && grep -qxF 'kind: Deployment' tmp/tkt414b-infra.yaml && grep -qxF 'kind: Service' tmp/tkt414b-infra.yaml && grep -qF 'endpoint: tempo:4317' tmp/tkt414b-infra.yaml && grep -qF 'http://loki:3100/loki/api/v1/push' tmp/tkt414b-infra.yaml && ! grep -qF 'jaeger:14250' tmp/tkt414b-infra.yaml && grep -qF 'otel-collector.yaml' infrastructure/kustomize/infra/observability/kustomization.yaml && ! grep -qF 'otel-collector-config' infrastructure/kustomize/base/kustomization.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC3 — Pipelines correct. (R2)** Pass bar: `grep -Fq 'endpoint: 0.0.0.0:4317' infrastructure/kustomize/infra/observability/otel-collector.yaml && grep -Fq 'endpoint: tempo:4317' infrastructure/kustomize/infra/observability/otel-collector.yaml && grep -Fq 'http://loki:3100/loki/api/v1/push' infrastructure/kustomize/infra/observability/otel-collector.yaml && ! grep -Fq 'jaeger:14250' infrastructure/kustomize/infra/observability/otel-collector.yaml && ! grep -Eq '^ *prometheus:|^ *metrics:' infrastructure/kustomize/infra/observability/otel-collector.yaml && grep -Fq '@sha256:' infrastructure/kustomize/infra/observability/otel-collector.yaml && grep -Fq 'STOP LINE' infrastructure/kustomize/infra/observability/otel-collector.yaml && ! grep -Fq ':latest' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC4 — Tilt retarget only. (R3/R5)** Pass bar: `grep -Fq "workload='otel-collector'" Tiltfile && grep -Fq "port_forwards='4317'" Tiltfile && grep -Fq "resource_deps=['tempo','loki']" Tiltfile && grep -Fq "port_forwards='3030:3000'" Tiltfile && row=$(sed -n '/^| 4317 /p' docs/architecture/ports.md) && printf '%s\n' "$row" | grep -Fq 'OTLP gRPC ingest — Collector → Tempo (traces) and Loki (logs)'` followed by this exact heredoc:

```bash
python3 - <<'PY'
lines=open('Tiltfile').read().splitlines()
tempo=next(i for i,l in enumerate(lines) if "workload='tempo'" in l)
collector=next(i for i,l in enumerate(lines) if "workload='otel-collector'" in l)
assert "port_forwards='4317'" not in "\n".join(lines[tempo:tempo+6])
assert "port_forwards='4317'" in "\n".join(lines[collector:collector+6])
assert len([l for l in lines if "port_forwards='4317'" in l]) == 1
print('PASS')
PY
```

Expected: exit `0`, output `PASS`. The global count asserts a sole 4317 host forward. (The plan's dependency list and this bar are byte-identical.)
- [x] **AC5 — No new substrate. (R5)** Pass bar: `files=$(git log --format= --name-only --grep='^Refs: TKT-414b$' 2ddf13fd..HEAD | sed '/^$/d' | sort -u); printf '%s\n' "$files" | grep -qF 'Tiltfile' || exit 1; printf '%s\n' "$files" | grep -vE '^(Tiltfile|infrastructure/kustomize/infra/observability/(loki|otel-collector)\.yaml|infrastructure/kustomize/infra/observability/kustomization\.yaml|infrastructure/kustomize/base/(kustomization|otel-collector-config)\.yaml|docs/architecture/ports\.md|docs/tickets/TKT-414.*\.md|docs/tickets/README\.md|docs/sessions/.*\.md|docs/adr/ADR-006a-otel-collector-at-4317\.md)$' | grep -q . && exit 1 || echo OK` → exit `0`, output `OK`. The positive `Tiltfile` anchor prevents a vacuous green when no `Refs:` commit exists; the allowlist includes the in-scope index row.
- [x] **AC6 — No live action. (R6)** Pass bar: `grep -Fq 'NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.' docs/tickets/TKT-414b-otel-collector-tilt-wiring.md && echo OK` → exit `0`, output `OK`.
- [x] **AC7 — Doc + ADR gates + review. (R7)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet && node scripts/gate-adr-review-integrity.mjs --staged && node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet && sed -n '/^## Audit/,$p' docs/tickets/TKT-414b-otel-collector-tilt-wiring.md > tmp/tkt414b-audit.txt && ! grep -Fq 'To be filled' tmp/tkt414b-audit.txt && grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| devops-lead \| \*{0,2}Code review( \(QA stage\))? — grade A' tmp/tkt414b-audit.txt && [ "$(grep -cE '\*\*[A-G] —' tmp/tkt414b-audit.txt)" -ge 7 ] && echo OK` → exit `0`, output `OK`.
- [x] **AC8 — Loki config carried in rendered overlay. (R4)** Pass bar: `grep -Fq 'allow_structured_metadata: false' infrastructure/kustomize/infra/observability/loki.yaml && kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt414b-loki.yaml && grep -qF 'allow_structured_metadata: false' tmp/tkt414b-loki.yaml && echo OK` → exit `0`, output `OK`. Text-only fallback if `kubectl` absent: record `not-run` with exact missing command; user's restart is the live proof.

## Files touched (TKT-414b)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `infrastructure/kustomize/infra/observability/otel-collector.yaml` | new ConfigMap + Deployment + Service | pending |
| `infrastructure/kustomize/infra/observability/kustomization.yaml` | add resource | pending |
| `infrastructure/kustomize/base/otel-collector-config.yaml` | removed (moved) | pending |
| `infrastructure/kustomize/base/kustomization.yaml` | remove orphan ConfigMap entry | pending |
| `Tiltfile` | retarget 4317 forward | pending |
| `docs/architecture/ports.md` | 4317 note | pending |
| `infrastructure/kustomize/infra/observability/loki.yaml` | one config line | pending |
| `docs/tickets/TKT-414b-otel-collector-tilt-wiring.md` | close evidence | pending |
| `docs/adr/ADR-006a-otel-collector-at-4317.md` | `ae573685` citation-only amendment | `ae573685` |
| `docs/tickets/README.md` | index status cell at close | pending |

## Risks / open questions

- **ADR-006a is a hard gate.** No implementation before user acceptance.
- **Loki tenant header** (`auth_enabled: true` vs Collector's absent tenant header) is ADR Deferred with owner devops-lead and trigger at render time; fail closed if push rejected.
- **One endpoint, two sinks.** Review must check dependency order and fail-closed config.
- **Shared tree.** Stage only listed paths.

## Verification

QA owner: devops-qa; QA-PASS at `a69983a2b`, re-run at `9a42bf0dd` after the foreign web revert. Team-lead re-read at review HEAD `e5a083945` (a later concurrent web fix touched no TKT-414b path; `git status --short -- <ticket paths>` was empty). All implementation bars were re-run green at the review HEAD:

- AC1 — `OK`, exit 0: ADR-006a `- **Status:** accepted (user, 2026-11-28)`.
- AC2 — `OK`, exit 0: `kubectl kustomize infrastructure/kustomize/overlays/infra` rendered green; rendered ConfigMap `otel-collector-config` (line 456), Service `otel-collector` (line 1162), Deployment `otel-collector` (line 2104); `endpoint: tempo:4317` and `http://loki:3100/loki/api/v1/push` present; no `jaeger:14250`; base generator entry gone.
- AC3 — `OK`, exit 0: receivers `0.0.0.0:4317`/`4318`, traces to `tempo:4317`, logs to the Loki push API, no jaeger/metrics exporter, digest pin and STOP LINE present, no `:latest`.
- AC4 — `OK` and `PASS`, exit 0: 4317 pinned on the Collector `k8s_resource` (`Tiltfile:244-245`), absent from Tempo's (`:237`), global count 1; Grafana `3030:3000` (`:256`) unchanged; ports.md row carries the Collector purpose and `OTEL_EXPORTER_OTLP_ENDPOINT`.
- AC5 — `OK`, exit 0: positive `Tiltfile` anchor present; every path under `Refs: TKT-414b` in `2ddf13fd..HEAD` is on the allowlist — no foreign substrate.
- AC6 — `OK`, exit 0: NO-LIVE-ACTIONS line present; no agent ran `tilt up`, `kubectl apply`, `setup-local.sh` or started a service.
- AC8 — `OK`, exit 0: `allow_structured_metadata: false` in `loki.yaml:45` and in the rendered overlays/infra output.
- AC7 gate halves — exit 0 each: `node scripts/gate-doc-integrity.mjs --quiet` (REGRESSION 0, HISTORICAL-DISCLOSED 308, PLACEHOLDER 1, UNDATED 1 — reported only); `node scripts/gate-adr-review-integrity.mjs --staged` (REGRESSION 0); `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet` (REGRESSION 0). The Audit-row half was red only until this review filed it.

Image provenance: `otel/opentelemetry-collector-contrib:0.166.0@sha256:3e18fe04181de50bdd72e23ad4a4d6214b54351e63d496f1c58127cc4541ad7f` (manifest `:104`) — upstream release `v0.166.0` (2026-11-24), multi-arch index digest from `registry-1.docker.io` on 2026-11-28, recorded with URL in the decision log; STOP LINE at `:5-9`. Apache-2.0 was already `cleared` at `license-policy.md:79`, so no new license row.

Live proof is user-run (R6 and house rule 5): `setup-local`/Tilt boot in infra-only and fullstack, Core records visible in Grafana's Loki datasource, and the user's Loki restart after the R4 config lands. No credential, PVC, new host port or deployed-cluster manifest was added; `4318` remains the pre-existing HTTP receiver, untouched by this ticket.

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

QA-stage code review (house rules → QA-stage code review): reviewer devops-lead, independent of the implementer devops-deploy and of the dev agent that wrote the change. Preconditions checked: ticket paths clean; every landing commit carries `Refs: TKT-414b`; toolchain green as recorded above. Grade: **A** — the A floor is cleared on all seven criteria.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | devops-qa | QA bars: AC1–AC6 and AC8 at `a69983a2b`, re-run at `9a42bf0dd` | exit 0, all bars green; see Verification |
| 2026-11-28 | devops-qa | Static / render: `kubectl kustomize infrastructure/kustomize/overlays/infra` | exit 0, clean render, no warnings |
| 2026-11-28 | devops-lead | Code review — grade A | Seven criteria A; per-criterion evidence below |
| 2026-11-28 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=308, PLACEHOLDER=1, UNDATED=1 reported only; no writes under docs/ |
| 2026-11-28 | devops-lead | Landing commit `6f8e1c3ec38618032d69a49e13282fcbe19f6c1b` | feat(observability): wire OTEL Collector at 4317 into shared infra — manifest move, config, Tilt, Loki, port map, ticket, index |
| 2026-11-28 | devops-lead | Landing commit `ae57368540cef0a4dbe7950a7ce1c5934c4b85b3` | docs(adr): citation-only ADR-006a amendment — no rule, grade or status change |
| 2026-11-28 | devops-lead | Landing commit `a69983a2b213374efd16cfd858620dbffac839dc` | docs(tickets): AC5 allowlist correction for the ADR citation path |
| 2026-11-28 | devops-lead | Close verdict + commits: `6f8e1c3ec38618032d69a49e13282fcbe19f6c1b`, `ae57368540cef0a4dbe7950a7ce1c5934c4b85b3`, `a69983a2b213374efd16cfd858620dbffac839dc`, `aa86f9977f378ad7d5b74906c5c2d6053537a304` | QA bars green, code review grade A filed above, doc-integrity gate exit 0 REGRESSION 0; ACs 8/8 ticked with recorded evidence; Status → done |

- **A — Quality:** New `otel-collector.yaml:11-139` follows the sibling `infra/observability/tempo.yaml:3-11` layout (ConfigMap, Service, Deployment with `app.kubernetes.io/{name,instance,managed-by}` labels) and renders cleanly (AC2 `OK`; rendered objects at lines 456, 1162, 2104). Config is coherent — `batch` on both pipelines, one exporter per signal — and dropped exporters carry recorded reasons at `:2-3` and `:35-36`. No dead manifest: the orphan `base/otel-collector-config.yaml` and its generator entry were removed in the same commit. No debug leftovers. Grade A.
- **B — Pragmatic:** Diff is 9 files, +154/−45, and every path is named in Scope `:34-35`; AC5 confirms no foreign path under the `Refs: TKT-414b` range. The `Gate-Override` on `6f8e1c3ec` truthfully declares a single logical topology change that legitimately spans manifests, Tiltfile, Loki, ports.md, ticket and index — not a batch of unrelated fixes. No speculative abstraction or drive-by refactor: only one Loki line (`loki.yaml:45`) and one ports row (`ports.md:29`) changed. Grade A.
- **C — Secure:** No credential or secret in any touched file. Image is digest-pinned (`:104`) with upstream release URL and multi-arch digest in the decision log and STOP LINE at `:5-9`; no `:latest` (AC3 `OK`). Rendered pod hardening at `tmp/tkt414b-infra.yaml:2122,2139-2152`: `runAsNonRoot`, uid/gid 10001, `readOnlyRootFilesystem`, `allowPrivilegeEscalation: false`, `capabilities.drop: ALL`. No PII path, authz bypass, new PVC, credential or port (AC5 `OK`). `tls.insecure: true` on `tempo:4317` is the ADR-006a D5 Tilt-dev-only topology, explicitly not a production claim; deployed-cluster rollout is Deferred at ADR-006a:99. Loki `auth_enabled: true` tenant header remains a named Deferred row with owner devops-lead and a fail-closed render-time trigger (ADR-006a:98) — not a silent bypass. ADR D7 fail-closed is Core-side (TKT-414a) and is not weakened here. Grade A.
- **D — Production-grade:** Both authorized modes are exercised declaratively. Infra-only loads `overlays/infra` at `Tiltfile:68`, whose `kustomization.yaml:17` inherits `../../infra`; fullstack adds `base` at `Tiltfile:342` and still loads the same shared overlay, so the one green render (AC2 `OK`) proves ConfigMap, Service and Deployment are present in both modes. The rendered config carries real OTLP receivers, the `tempo:4317` trace exporter and the Loki push API log exporter (no stub or hardcoded data), a `batch` processor (`10s`/`1024`), named ports, requests/limits and an immutable image pin — deployable as committed. There is no prod mode by design: ADR-006a D5 defers deployed cluster to a lettered amendment with owner and trigger (`:99`), and R6 plus house rule 5 bar agents from booting services, so live proof is user-run. This deliberate non-production state is stated with its reasoning; hardening (TLS/mTLS/KMS/retention) is infrastructure and is not graded. Grade A.
- **E — Testability:** Bars are deterministic and fail-closed: `kubectl kustomize` plus exact greps (AC2, AC8), and the AC4 heredoc asserts the 4317 forward is absent from Tempo's block, present on the Collector's, and occurs exactly once globally (output `PASS`, exit 0). Negative paths are covered (no jaeger, metrics, `:latest` or orphan base generator entry), and AC5's positive `Tiltfile` anchor prevents a vacuous pass when no `Refs:` commit exists. Every requirement R1–R6 maps to an AC; no new Go/TS logic was added, so no new unit coverage is owed. Grade A.
- **F — Goal & Scope:** Goal at `:16` is delivered: one 4317 OTLP intake in both modes, traces to Tempo, logs to Loki; host port and Grafana `3030:3000` byte-identical (AC4 `OK`), native file log untouched, deployed cluster untouched (AC5 `OK`). Every in-scope item at `:34` landed in `6f8e1c3ec`; no stub or TODO; no contract drift — ports.md keeps `OTEL_EXPORTER_OTLP_ENDPOINT`. Companion close resolved: ADR-006a accepted (AC1 `OK`) with D7 fail-closed owned by TKT-414a and not weakened here; Loki tenant header Deferred with owner and trigger (ADR-006a:98); no new port, credential or PVC (AC5 `OK`); `4318` is the pre-existing HTTP receiver, explicitly out of scope (ADR-006a:101) and carried unchanged. Grade A.
- **G — Hygiene & currency:** Touched paths are YAML, Tiltfile and docs, so no Go/TS/Rust deprecation instrument applies; the applicable instruments all passed: clean `kubectl kustomize` render, `gate-doc-integrity.mjs --quiet` exit 0 REGRESSION 0, `gate-adr-review-integrity.mjs --staged` exit 0 REGRESSION 0, `gate-adr-citations.mjs ... --quiet` exit 0 REGRESSION 0. No compiler/analyzer warning, stale API or `:latest` ref in touched paths; the two stale ADR citations were corrected by addition in `ae5736854` and their gate is green. No deliberate exception is taken. Grade A.
