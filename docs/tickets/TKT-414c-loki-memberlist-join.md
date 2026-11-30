<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-414c — Loki memberlist join target (lettered child of TKT-414)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx
- **Status:** done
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

**Reproduces on:** [TKT-414b](../tickets/TKT-414b-otel-collector-tilt-wiring.md) implementation landing `6f8e1c3ec` (close `3d17675a8`) / Tilt infra-only, 2026-11-28; log timestamps `13:39:09Z`–`13:39:11Z` (user-provided, `verify`).

**The fix:** change `memberlist.join_members: []` to a list containing `loki-memberlist:7946` in `infrastructure/kustomize/infra/observability/loki.yaml:52-53`. Loki docs (source URL pending, tagged `verify` — not independently retrieved by this lane): memberlist is auto-selected for ring kvstores only when at least one `join_members` entry is defined; the headless Service `loki-memberlist` already exposes TCP 7946 (`:106-122`) and `replication_factor: 1` is set.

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
2. devops-qa: run AC1–AC10 bars verbatim; paste outputs.
3. QA gate: `A`-floor code review by devops-lead with per-criterion findings in `## Audit`.
4. Lead close-out: tick ACs from evidence, file SHAs, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Add `loki-memberlist:7946` as the sole memberlist join target. | Empty `join_members` leaves Loki's ring kvstore defaulting to Consul `localhost:8500`; the headless memberlist Service already exists and replication factor is 1, so a self-join is sufficient for single-binary dev. | Deploy Consul (rejected: new component, credential and port, out of scope); `inmemory` ring stores on each component (rejected: multiple explicit settings and divergence from the chart's memberlist setup); changing `scheduler_address` (rejected: doesn't address the ring kvstore default). |
| 2026-11-28 | Consolidate the duplicate TKT-415 draft into this lettered child; free the `415` number for reuse. | User ruling. TKT-415 was cut at `15c8a03e1` for the identical Loki memberlist fix; keeping TKT-414c preserves the TKT-414 family link and releases the numeric ID. TKT-415's `loki:7946` value is self-contradictory — the `loki` ClusterIP Service exposes only 3100/9095 (`loki.yaml:167-177`) and does not carry 7946, while the headless `loki-memberlist` Service does (`loki.yaml:106-128`) — so this ticket keeps `loki-memberlist:7946` rather than importing the broken value. The TKT-415 file is deleted and its README row replaced by this ticket's row in the same commit. | Keeping both drafts (rejected: duplicate scope and two owners for one line); adopting TKT-415's `loki:7946` verbatim (rejected: unresolved DNS/port mismatch); closing TKT-415 as a done tombstone (rejected: the user wants the number freed and reusable). |
| 2026-11-28 | Pre-flight pass-1 HOLD fold: repair AC1's vacuous negative branch, split every compound AC into one outcome, replace the self-attested no-live-action bar with an artifact check, pin `--no-renames` and allowlist the TKT-415 deletion, correct the 414b SHA label, and tag the unpinned Loki-docs claim `verify`. | Both read-only lanes HOLDed at HEAD `cd7bc682a`. Byte-verified: the old AC1 carried literal backslashes (`od -c`), and `printf 'join_members: []\n' \| grep -Fq 'join_members: \[\]'` exited 1 while the unescaped form exited 0 — the negative half could never fail, so AC1 would pass with the defect still present. AC3's green depended on git's rename heuristic (`--name-status` shows `R061 TKT-415 → TKT-414c`; `--no-renames` shows `A`/`D`), so a lower-similarity fix commit would turn it red on a pre-existing condition. AC4 grepped the ticket's own NO-LIVE-ACTIONS sentence (old lines 78 and 99) and proved no behavior. Lifecycle also flagged compound boxes and the `6f8e1c3ec` "close" mislabel (close is `3d17675a8`). All rulings adopted; web search returned HTTP 402, so the Loki-docs claim is tagged `verify` rather than given a fabricated URL. | Leaving the escaped grep (rejected: vacuous bar, §2 pitfall 4); relying on rename detection (rejected: heuristic-dependent green, §3a); keeping the self-attested marker (rejected: vacuous, §2 pitfall 5); folding the draft→open flip into this fix commit before re-review (rejected: status must not advance ahead of ACCEPT). |
| 2026-11-28 | Replace the lifecycle reviewer and register TKT-414c in the parent TKT-414 child map. | User ruling: `project-manager` is the cutter/index owner, not a reviewer, so its pass-2 lane was stood down and `devops-lead` dispatched as the independent lifecycle reviewer. That lane returned ACCEPT on template/AC/detail quality but HOLD on one pointer defect: the parent's child map named only 414a/414b and its close bar said "both children", leaving this child's family pointer and family status cell with no carrier. Added the 414c row at `draft`/`pending` and widened the close bar and AC2 to all three children. The technical lane had already ACCEPTed at grade A−; no target AC or detail changed in this fold. | Keeping PM as reviewer (rejected by user: cutter cannot grade its own cut); leaving the parent map at two rows (rejected: false pointer and no auto-promotion status cell); renumbering back to 415 (rejected: 415 is freed). |
| 2026-11-28 | Pass-3 HOLD fold: allowlist the parent ticket path in AC5, widen AC9 to the TEMPLATE Audit-row shape, and record the landed SHAs in Files touched. | Both pass-3 lanes HOLDed at HEAD `f9a8e048f` on the same blocker: the child-map registration commit landed under this ticket's own `Refs:` footer, but `docs/tickets/TKT-414-core-logs-via-otel-collector.md` was missing from AC5's allowlist and Files touched, so AC5 was RED on a pre-existing landed path that no future config commit could clear (§3a, not deliverable-absent). Independently verified the path in the Refs range. Lifecycle also found AC9's unbolded literal rejects TEMPLATE's canonical `**Code review (QA stage) — grade A**` row shape — an avoidable false-RED at close. Fixed both, refreshed the session SHA cell, and corrected the parent's residual "two children" wording. | Reverting the landed child-map commit (rejected: history rewrite forbidden); leaving AC5 red and waiting for the config line (rejected: the blocker is not deliverable-absent); weakening AC9 to accept any row (rejected: keeps the grade-A/devops-lead floor). |
| 2026-11-28 | Promote `draft → open` after dual-lane ACCEPT; mirror the README and parent child-map status cells, tighten AC9's grade boundary, refresh the session SHA inventory, and clear the parent Scope's last "two child tickets" phrase. | Pass-4 unprimed lanes at one HEAD `5c383fded`: `devops-qa` technical ACCEPT (implementation details A−; all ten bars executable and non-vacuous; every RED is deliverable- or close-evidence-absent), `devops-lead` lifecycle ACCEPT (grade A; template/README/parent pointers clean). Per the standing auto-promotion ruling the flip rides the same change as its record, with README and family status cell mirrored. ACs stay unticked; implementation dispatch remains a fresh user ruling. Both non-blocking close advisories adopted: AC9 now requires a terminator after the grade so `grade A−` cannot tick it (L8 independently enforces the floor), and the session SHA cell lists all five landed commits. | Flipping before re-review (rejected: status must not advance ahead of ACCEPT); leaving AC9 loose (rejected: false green on A−); dispatching `devops-deploy` in this commit (rejected: dispatch needs a fresh user ruling at this HEAD). |
| 2026-11-28 | Close TKT-414c — flip `Status: done`, tick AC1–AC10, file close evidence. | All ten bars green: devops-qa QA-PASS at AC1–AC7 (verbatim `OK`, exit `0` each), AC8–AC10 green after the non-author `devops-lead` grade-A review filed at `88f06a4987b4ce29bbd3163131137d7e946e60e4`; implementation landed at `d6c7beb48b24146d9003a3e062ed40ec64ebbd18` as the one-line `loki.yaml:53` join-target fix. Final `node scripts/gate-doc-integrity.mjs --quiet` exit `0`, `REGRESSION=0`, `VERDICT: PASS`, with L8 reading the grade-A Audit row. 100% ACs met, so the ticket closes; README and parent child-map status cells mirror in the same commit. | Holding at `open` or `qa` (rejected: every gate is green and close evidence is recorded); closing before the review landed (rejected: AC8–AC10 were RED on the placeholder and L8 required the grade-A row); running the live restart ourselves (rejected: R4 and hard rule 5 keep readiness user-run). |

## Acceptance criteria

- [x] **AC1 — Join target token present. (R1/R3)** Pass bar: `grep -Fq 'loki-memberlist:7946' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC2 — Empty join_members absent. (R3)** Pass bar: `! grep -Fq 'join_members: []' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`. Fixed-string form with no backslashes: `grep -Fq 'join_members: \[\]'` is vacuous and never matches.
- [x] **AC3 — Rendered overlay carries it. (R1/R4)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt414c-infra.yaml && grep -Fq 'loki-memberlist:7946' tmp/tkt414c-infra.yaml && echo OK` → exit `0`, output `OK`. Text-only fallback if `kubectl` absent: record `not-run` with exact missing command and use AC1.
- [x] **AC4 — Implementation commit lands the config line. (R2/R3)** Pass bar: `git log --format= --name-only --no-renames --grep='^Refs: TKT-414c$' 113beef90..HEAD | grep -qF 'infrastructure/kustomize/infra/observability/loki.yaml' && echo OK` → exit `0`, output `OK`. `--no-renames` is pinned so the bar does not depend on git's rename heuristic.
- [x] **AC5 — No out-of-scope paths under the Refs range. (R2/R3/R4)** Pass bar: `files=$(git log --format= --name-only --no-renames --grep='^Refs: TKT-414c$' 113beef90..HEAD | sed '/^$/d' | sort -u); printf '%s\n' "$files" | grep -vE '^(infrastructure/kustomize/infra/observability/loki\.yaml|docs/tickets/TKT-414c-.*\.md|docs/tickets/TKT-414-core-logs-via-otel-collector\.md|docs/tickets/TKT-415-.*\.md|docs/tickets/README\.md|docs/sessions/.*\.md)$' | grep -q . && exit 1 || echo OK` → exit `0`, output `OK`. The TKT-415 path is allowlisted for the consolidation deletion; the parent TKT-414 path is allowlisted for the landed child-map registration.
- [x] **AC6 — No launch-path edits by this ticket. (R4)** Pass bar: `git log --format= --name-only --no-renames --grep='^Refs: TKT-414c$' 113beef90..HEAD | grep -E '(^|/)(Tiltfile|[^/]+\.sh|scripts/)' && exit 1 || echo OK` → exit `0`, output `OK`. Artifact-based replacement for a self-attested marker; the user's readiness check is the live proof, not an agent bar.
- [x] **AC7 — Doc-integrity gate clean. (R5)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet >/dev/null 2>&1 && echo OK` → exit `0`, output `OK`.
- [x] **AC8 — Audit placeholder replaced. (R5)** Pass bar: `sed -n '/^## Audit/,$p' docs/tickets/TKT-414c-loki-memberlist-join.md | grep -Fq 'To be filled' && exit 1 || echo OK` → exit `0`, output `OK`; expected RED at draft on the placeholder.
- [x] **AC9 — devops-lead grade A row filed. (R5)** Pass bar: `sed -n '/^## Audit/,$p' docs/tickets/TKT-414c-loki-memberlist-join.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| devops-lead \| \*{0,2}Code review( \(QA stage\))? — grade A\+?(\*\*)?([[:space:]]*\||$)' && echo OK` → exit `0`, output `OK`; expected RED at draft. Accepts the literal and TEMPLATE's bold shapes, and rejects a failing `grade A−` by requiring a terminator after the grade.
- [x] **AC10 — Seven per-criterion findings filed. (R5)** Pass bar: `[ "$(sed -n '/^## Audit/,$p' docs/tickets/TKT-414c-loki-memberlist-join.md | grep -cE '\*\*[A-G] —')" -ge 7 ] && echo OK` → exit `0`, output `OK`; expected RED at draft.

## Files touched (TKT-414c)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `infrastructure/kustomize/infra/observability/loki.yaml` | one `join_members` line | pending |
| `docs/tickets/TKT-414c-loki-memberlist-join.md` | cut + close evidence | pending |
| `docs/tickets/README.md` | index row + status cells | pending |
| `docs/tickets/TKT-414-core-logs-via-otel-collector.md` | child-map row + close bar + parent AC2 | `f9a8e048f` |
| `docs/sessions/2026-11-28.md` | Supervisor-owned session sections (not implementer scope) | `cd7bc682a`, `18750da02`, `f9a8e048f`, `71deaca8d`, `5c383fded` |

## Risks / open questions

- **Live proof is user-run.** The user restarts/reloads Loki and verifies the `8500` errors stop, Loki `/ready` succeeds, and `nc -z localhost 4317` works; agents do not start services.
- **Provenance `verify`.** The pasted error text was not independently re-run by an agent; it is recorded as user evidence.
- **Browser probe.** A browser GET to `4317` is not a valid check for an OTLP gRPC endpoint even after the fix.

## Verification

QA-PASS (`devops-qa`) — AC1–AC7 bars executed green; verbatim outputs:

- AC1: `grep -Fq 'loki-memberlist:7946' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → `OK`, exit `0`.
- AC2: `! grep -Fq 'join_members: []' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → `OK`, exit `0`.
- AC3: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt414c-infra.yaml && grep -Fq 'loki-memberlist:7946' tmp/tkt414c-infra.yaml && echo OK` → `OK`, exit `0` (`kubectl` present at `/usr/local/bin/kubectl`, no text-only fallback needed).
- AC4: `git log --format= --name-only --no-renames --grep='^Refs: TKT-414c$' 113beef90..HEAD | grep -qF 'infrastructure/kustomize/infra/observability/loki.yaml' && echo OK` → `OK`, exit `0`.
- AC5: Refs-range path allowlist bar → `OK`, exit `0` (no out-of-scope paths).
- AC6: launch-path edit guard → `OK`, exit `0` (no `Tiltfile`, script or `scripts/` edit).
- AC7: `node scripts/gate-doc-integrity.mjs --quiet >/dev/null 2>&1 && echo OK` → `OK`, exit `0`.

AC8–AC10 green after the filed review (non-author `devops-lead` grade A, seven findings in `## Audit`):

- AC8: Audit placeholder absent → `OK`, exit `0`.
- AC9: `devops-lead` grade-A row regex → `OK`, exit `0`.
- AC10: `[ "$(sed -n '/^## Audit/,$p' docs/tickets/TKT-414c-loki-memberlist-join.md | grep -cE '\*\*[A-G] —')" -ge 7 ] && echo OK` → `OK`, exit `0` (seven per-criterion findings).

Final doc-integrity gate: `node scripts/gate-doc-integrity.mjs --quiet` exit `0`, `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`, `VERDICT: PASS — no REGRESSION-class finding`. L8 sees the grade-A code-review row on this `done` ticket.

Implementation SHA: `d6c7beb48b24146d9003a3e062ed40ec64ebbd18` (`fix(loki): set memberlist join target to loki-memberlist:7946`, one line at `loki.yaml:53`). Review SHA: `88f06a4987b4ce29bbd3163131137d7e946e60e4` (`docs(tkt-414c): file devops-lead code review grade A`).

Live readiness (Loki `/ready` succeeds, no `localhost:8500` polling, `nc -z localhost 4317`) remains user-run by R4; no agent started or restarted a service.

NO-LIVE-ACTIONS: no tilt trigger, no kubectl apply, no service start was executed by this lane.

## Audit

| 2026-11-28 | devops-lead | Code review — grade A | One-line memberlist join target; all seven criteria A, evidence below |
**A — Quality: A.** Inline flow-list `join_members: [loki-memberlist:7946]` at `loki.yaml:53` matches sibling YAML list style (`otel-collector.yaml:48-54`: `receivers: [otlp]`, `processors: [batch]`); the target resolves to the headless `loki-memberlist` Service on TCP 7946 (`loki.yaml:106-122`), not the 3100/9095-only `loki` ClusterIP (`:155-181`). `kubectl kustomize` render clean, no warnings; no dead code or debug leftovers.
**B — Pragmatic: A.** `git show --stat d6c7beb48`: 1 insertion, 1 deletion — exactly the one pinned line. No new component, credential, port or host; AC5/AC6 green (no out-of-scope paths, no launch-path edits). Smallest change meeting the Goal.
**C — Secure: A.** No secrets, authz/tenant isolation or PII path touched. The join target is an in-cluster headless Service DNS name on the already-declared 7946 memberlist port — no new exposure or external endpoint. Replaces a nonexistent `localhost:8500` Consul fallback with a resolvable internal target; fail-closed by construction.
**D — Production-grade: A.** Deployable as committed: `kubectl kustomize infrastructure/kustomize/overlays/infra` renders the new value (AC3 OK), and the Service-DNS value is venue-agnostic — no env-specific hardcoding and no `if env==dev` seam. This is a static config value, not adapter code, so there is no seam to swap; mode parity is carried by the same Kustomize manifest in dev/Tilt and the infra overlay. Reasoning for the deliberately out-of-scope live exercise: two-mode reasoning holds at the artifact level — the hermetic dev/test exercise is the text + render bars (R4, AC1–AC3), while the live/prod readiness exercise is user-run by this ticket's own R4 and `## Scope`; hardening is infrastructure and explicitly not graded. `replication_factor: 1` supports the single-binary self-join.
**E — Testability: A.** Deterministic, read-only bars all executed green: AC1 `OK`, AC2 `OK` (fixed-string, non-vacuous — the pass-1 fold proved the old escaped form could never fail), AC3 render `OK`, AC4/AC5/AC6 commit-scope guards `OK`. Negative path covered: AC2 goes RED if the defect returns. Live readiness is user-run by design, not an agent bar.
**F — Goal & Scope conformance: A.** R1 join target present (`loki.yaml:53`); R2 no Consul dependency introduced; R3 byte-narrow; R4 hermetic proof. No stub and no contract drift — value matches the headless Service name/port exactly. Cause, not symptom: `join_members: []` caused the Consul fallback; supplying the real memberlist target removes the cause. AC5 confirms no out-of-scope paths landed.
**G — Hygiene & currency: A.** No deprecated API or unattended warning in the touched path; the named Go/TS/Rust instruments do not apply to a YAML value. Applicable instruments clean: kustomize render emitted no warnings, text greps green, and doc-integrity/uniqueness/session gates PASS (devops-qa QA-PASS). No deliberate exceptions recorded, so no removal trigger is needed.
