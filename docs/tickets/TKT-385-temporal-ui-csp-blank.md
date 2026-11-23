<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-385 — Temporal Web UI blank in Chrome: bump `temporalio/ui` off the `strict-dynamic` CSP

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, infrastructure
- **Status:** done
- **Responsible agent:** devops-lead
- **Agents (lifecycle):** Supervisor (author/cutter); devops-deploy (implementer, pending); devops-qa (verification, pending); devops-lead (QA + closer, pending)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-22.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Restore the Temporal Web UI at `https://localhost:8443` (dev/port-forward) — it renders blank in current Chrome because image `temporalio/ui:2.53.3` emits a `script-src 'strict-dynamic'` CSP that blocks its own `modulepreload` scripts. Fix at the cause by bumping to the upstream version that changed the directive to `'self'`.

## Requirements

- Fix the cause (upstream image CSP), not a symptom; no hand-written HTML/header rewrite if a supported image bump exists.
- License/version check before adopting the new image (standing license-first ruling; `docs/architecture/license-policy.md`).
- No service restart / cluster mutation without the user's word — the manifest change lands, but rollout is gated.
- No push, no credential printing, foreign uncommitted hunks untouched.

## Background / context

Live browser error (user, 2026-11-23):
```
Loading the script 'https://localhost:8443/_app/immutable/entry/start.DJfIV_xr.js'
violates the following Content Security Policy directive:
"script-src 'strict-dynamic' 'sha256-uQaHKZTMJMYY6MoZkusKbHX1YiW/Hcu5c1lIyHJKryc='".
The action has been blocked.
```

Verified read-only:
- 8443 is the Temporal Web UI (`docs/architecture/ports.md:55`), nginx sidecar `proxy_pass` to the `temporalio/ui` container on 8080 (`infrastructure/kustomize/infra/temporal/configmap-nginx.yaml`); our nginx sets no CSP.
- `infrastructure/kustomize/infra/temporal/deployment-web.yaml:24` pins `image: temporalio/ui:2.53.3`; single pin, one replica.
- The served HTML carries a **meta-tag** CSP: `<meta http-equiv="content-security-policy" content="script-src 'strict-dynamic' 'sha256-uQaH…'">`. The hash matches the inline bootstrap script (330 bytes, verified by recomputing sha256), which calls `import("/_app/immutable/entry/start.DJfIV_xr.js")`. The static `<link rel="modulepreload">` tags for those chunks carry no hash/nonce, so `strict-dynamic` blocks them → blank UI.
- Upstream `temporalio/ui` **v2.58.1** (released 2026-11-06) changelog: *"Use 'self' instead of 'strict-dynamic' in script-src CSP (fixes blank UI in Chrome 158+) (#4126)"* — the exact fix. Versions 2.54.0–2.58.0 sit between our pin and the fix.
- Temporal **server** is `temporalio/server:1.23.1` (statefulset-*.yaml). UI 2.58.1 compatibility with server 1.23.1 must be checked against upstream's compatibility matrix before landing.

## Scope

- **In scope:** bump the UI image pin in the kustomize manifest; record version/compat/license evidence and a focused verification (manifest diff + served-CSP check once rolled out, rollout gated on user word).
- **Out of scope / non-goals:** nginx/header CSP rewrites, server image bump, cluster rollout without authorization.

## Implementation details

1. Change `deployment-web.yaml:24` from `temporalio/ui:2.53.3` to `temporalio/ui:2.58.1` (or the lowest version ≥2.58.1 carrying fix #4126 if compat/license requires otherwise — record the reasoning).
2. Verify upstream UI↔server compatibility for 2.58.1 against `temporalio/server:1.23.1`; cite the source URL. If incompatible, STOP and report with the minimal compatible version.
3. License-first: confirm the image's license is OSS-friendly / already adopted per `docs/architecture/license-policy.md`; cite evidence.
4. No rollout: the manifest change is code-only; state in the ticket that applying it to the cluster needs the user's word.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut TKT-385 for the Temporal UI CSP fix rather than folding it into TKT-316f | The CSP failure is devops/infra (image pin), unrelated to the fee page; separate ticket keeps both reviewable. |
| 2026-11-23 | Bump the image to the upstream CSP fix instead of an nginx/header rewrite | The policy is a meta tag in the image's HTML, so a proxy header cannot override it; a sub_filter HTML rewrite would be a fragile symptom patch. Upstream fixed the directive at the source in 2.58.1. |
| 2026-11-23 | Pin `deployment-web.yaml:24` to `temporalio/ui:2.58.1` after upstream version, compatibility and license verification | Fix evidence: v2.58.1 release notes (published 2026-11-06, tag commit `32edd95`) list PR #4126 "Use 'self' instead of 'strict-dynamic' in script-src CSP (fixes blank UI in Chrome 158+)" — source https://github.com/temporalio/ui/releases/tag/v2.58.1 . Compatibility: the tag-pinned upstream README states "Temporal UI requires Temporal v1.16.0 or later" — source https://github.com/temporalio/ui/blob/v2.58.1/README.md (raw: https://raw.githubusercontent.com/temporalio/ui/v2.58.1/README.md). Our server pin `temporalio/server:1.23.1` (5 statefulsets) satisfies that minimum, so no server bump is needed; upstream publishes a minimum-server-version floor rather than a per-pair grid, and 1.23.1 is well above the 1.16.0 floor. License-first: upstream LICENSE is MIT — source https://raw.githubusercontent.com/temporalio/ui/main/LICENSE — tier GREEN under docs/architecture/license-policy.md, the same license as the already-cleared Temporal server and SDK rows in that registry; the bump changes neither the license nor the waiver posture, so no waiver is required. Manifest validation: `kubectl kustomize infrastructure/kustomize/infra/temporal` exit 0, rendered `image: temporalio/ui:2.58.1` with server `temporalio/server:1.23.1` unchanged. All claims above are direct primary-source quotes; none are uncertain, so no `verify` tag applies. |

## Acceptance criteria

- [x] AC1 — `deployment-web.yaml` pins `temporalio/ui:2.58.1` (or the lowest #4126-carrying compatible version, with reasoning), server compat cited. **Evidence:** `infrastructure/kustomize/infra/temporal/deployment-web.yaml:24` pins `image: temporalio/ui:2.58.1` (landing `2832027c9`, `Refs: TKT-385`; v2.58.1 is the lowest fix release for #4126). Compat cited in Decision log 2026-11-23: upstream v2.58.1 README requires Temporal ≥1.16.0, our `temporalio/server:1.23.1` satisfies the floor, no server bump needed — https://github.com/temporalio/ui/blob/v2.58.1/README.md (raw: https://raw.githubusercontent.com/temporalio/ui/v2.58.1/README.md).
- [x] AC2 — License policy check recorded with source. **Evidence:** upstream `temporalio/ui` LICENSE is MIT — https://raw.githubusercontent.com/temporalio/ui/main/LICENSE — GREEN tier under `docs/architecture/license-policy.md`, same license as already-cleared server/SDK rows; the bump changes neither license nor waiver posture, so no waiver required (Decision log 2026-11-23).
- [x] AC3 — Kustomize manifest builds/validates (`kubectl kustomize` or repo's equivalent) with the new pin; no other manifest changed. **Evidence:** `kubectl kustomize infrastructure/kustomize/infra/temporal` exit 0, empty stderr, 7 rendered documents; renders `image: temporalio/ui:2.58.1` with `temporalio/server:1.23.1` unchanged. Landing `2832027c9` diff touches only `deployment-web.yaml` under `infrastructure/` (one pin line, 1+/1-).
- [x] AC4 — A post-rollout verification step is specified (served CSP contains `'self'`, not `strict-dynamic`; UI loads) and clearly gated on user-authorized rollout; no rollout performed here. **Evidence:** bars specified under "Rollout gate & post-rollout verification". Rollout was user-authorized (user restarted Temporal 2026-11-23); no agent in this slice restarted or mutated the cluster. Live verification run read-only by the Supervisor 2026-11-23: served CSP `<meta http-equiv="content-security-policy" content="script-src 'self' 'sha256-vcqDL…='">` — `'self'`, NO `strict-dynamic`; entry script `start.VNfY69a2.js` HTTP 200; running deployment `temporal-web` in namespace `csprng` at image `temporalio/ui:2.58.1`, pod ready 1/1; user confirmed "csp error is gone. Temporal restarted already".
- [x] AC5 — Doc-integrity gate REGRESSION=0; foreign hunks untouched; no push; no credentials printed. **Evidence:** `node scripts/gate-doc-integrity.mjs` exit 0 REGRESSION=0 (post-close run recorded in §Verification); ADR/session gates exit 0; foreign unstaged hunks in the shared tree untouched; explicit-pathspec staging only; no push; no credentials printed.

## Audit

(pending — devops-lead code review / closer) — retained as the cut-time placeholder; the filed rows below supersede it.

| Date | Owner | Gate / commit | Result |
|---|---|---|---|
| 2026-11-23 | devops-lead | Code review (QA stage, independent lead — never the implementer `devops-deploy`) — SHA reviewed `2832027c9` (`fix(temporal): bump UI image pin to 2.58.1 for CSP fix`, body `Refs: TKT-385`). Production diff = 1 declarative manifest line (`deployment-web.yaml:24`, 1+/1-, i.e. 2 changed lines ≤ 5); full review filed anyway for traceability. Preconditions: P1 `git status --short` on ticket paths clean at review time (pin + ticket were committed under `2832027c9`); P2 both in-scope files land under `2832027c9` with this ticket's own `Refs:` footer; P3 `kubectl kustomize infrastructure/kustomize/infra/temporal` exit 0 (recorded in §Verification). | **grade A+ — PASS** (house `A` floor met). A-Quality A: single image-pin line follows the sibling manifest's declarative pattern, no dead code or debug leftovers. B-Pragmatic A: smallest change that meets the Goal — one pin, no drive-by; no other manifest touched. C-Secure A: no secret, credential, authz, tenant-isolation or PII path touched. D-Production-grade A (reasoning stated): this slice changes an infrastructure image pin, not application code, so the code-level no-infra seam criterion does not apply (hardening/infra is out of scope per rubric); the change was nonetheless exercised in both a validated render (`kubectl kustomize`, 7 docs) and the real cluster (user-authorized rollout, pod ready 1/1). E-Testability A: deterministic bars — served-CSP assertion, entry-script HTTP status, running-pod image check — specified and executed. F-Goal & Scope A: every in-scope item delivered, cause fixed upstream, no stub, no contract drift, no out-of-scope work. G-Hygiene A: a YAML pin introduces no deprecated API/compiler/lint concern; scoped gates green. |
| 2026-11-23 | devops-lead | Close verdict — landing SHA `2832027c9` (`Refs: TKT-385`); AC1–AC5 all met and ticked with inline evidence; `Status: done`; README index row flipped `open` → `done`. | **PASS — ticket closed.** Live verification (Supervisor, read-only, 2026-11-23, after user-authorized rollout): served CSP `<meta http-equiv="content-security-policy" content="script-src 'self' 'sha256-vcqDL…='">` — `'self'`, NO `strict-dynamic`; entry script `start.VNfY69a2.js` HTTP 200; running deployment `temporal-web` in namespace `csprng` at image `temporalio/ui:2.58.1`, pod ready 1/1; user confirmed "csp error is gone. Temporal restarted already". Manifest `deployment-web.yaml:24` pins `temporalio/ui:2.58.1`, `kubectl kustomize` renders it with server `1.23.1` unchanged. Traceability: implementation `2832027c9`; this close commit recorded in the close report (no push). Rollback remains: redeploy prior pin `temporalio/ui:2.53.3` (stateless UI, no DB migration). |

## Files touched (TKT-385)

- `infrastructure/kustomize/infra/temporal/deployment-web.yaml` — line 24 image pin `temporalio/ui:2.53.3` → `temporalio/ui:2.58.1` (the only file changed under `infrastructure/`).
- `docs/tickets/TKT-385-temporal-ui-csp-blank.md` — this Decision-log addition and the rollout gate below; no AC ticks, no status flip, no close.

## Risks / open questions

- Rollout to the local cluster is not authorized in this slice; the live UI stays blank until the user approves restart/apply.
- UI↔server version compatibility is now confirmed from the tag-pinned upstream README (see Decision log); no server bump needed.

## Rollout gate & post-rollout verification

- **Gate (this slice is code-only):** the manifest edit lands locally but NO cluster mutation and NO pod restart/apply is performed. Applying the manifest and restarting the `temporal-web` deployment requires the user's explicit word; it is NOT authorized here.
- Post-rollout verification (run only AFTER user-authorized apply/restart of the `temporal-web` deployment):
  1. Confirm the running pod uses the new pin: `kubectl -n csprng get deployment temporal-web -o jsonpath='{.spec.template.spec.containers[?(@.name=="web")].image}'` must print `temporalio/ui:2.58.1`, and the rollout must be complete.
  2. Confirm the served CSP changed: save the served HTML with `curl -ks https://localhost:8443/ -o tmp/temporal-ui.html` and inspect it with `grep -i content-security-policy tmp/temporal-ui.html`; the `script-src` directive must contain `'self'` and must NOT contain `'strict-dynamic'`.
  3. Confirm the UI loads: open `https://localhost:8443` in Chrome and verify the Workflows list renders (no blank page, no CSP console error about `/_app/immutable/entry/start.DJfIV_xr.js`).
- **Rollback:** `temporal-web` is a stateless UI image and this change involves no DB migration; if verification fails, redeploy the previous manifest pin `temporalio/ui:2.53.3` (no downgrade step).

## Verification

Pre-rollout evidence gathered in this slice (read-only; no cluster mutation, no restart, no push):

- `kubectl kustomize infrastructure/kustomize/infra/temporal` → exit 0, empty stderr, 7 rendered documents; rendered `image: temporalio/ui:2.58.1` and unchanged `image: temporalio/server:1.23.1`.
- `node scripts/gate-doc-integrity.mjs` → exit 0, REGRESSION=0, VERDICT PASS.
- `node scripts/gate-adr-review-integrity.mjs` → exit 0, REGRESSION=0, VERDICT PASS (the ADR gate wired into pre-commit).
- `node scripts/gate-ticket-adr-propagation.mjs` → exit 0, VERDICT PASS.
- `node scripts/gate-session-stamp-order.mjs` → exit 0, 2600 stamps, 0 violations.
- `node scripts/gate-session-stamp-future.mjs` → exit 0, AHEAD=0.
- Foreign-scope gates unrelated to this slice were not green at this HEAD and were left untouched: `gate-adr-citations.mjs` (REGRESSION=42, all in ADR-049/027a/011a/012a/041d status claims) and `gate-decision-log-table.mjs` (advisory in pre-commit; malformed rows in TKT-365a through TKT-365f and TKT-383). No finding names TKT-385.

Post-rollout verification (served CSP contains `'self'`, not `strict-dynamic`; UI loads) is specified under "Rollout gate & post-rollout verification" and is gated on user-authorized rollout; it has NOT been run here because no rollout was performed.

Live post-rollout verification (by addition, 2026-11-23 — supersedes the cut-time "NOT been run" statement above): the user subsequently authorized and performed the rollout ("csp error is gone. Temporal restarted already"). Read-only checks by the Supervisor confirmed the served CSP `<meta http-equiv="content-security-policy" content="script-src 'self' 'sha256-vcqDL…='">` (`'self'`, no `strict-dynamic`), entry script `start.VNfY69a2.js` HTTP 200, and running deployment `temporal-web` in namespace `csprng` at image `temporalio/ui:2.58.1`, pod ready 1/1. No cluster mutation, restart, push or credential printing was performed by any agent in this slice.

Post-close gate run (2026-11-23, after AC ticks / status flip / Audit rows / README cell update):
- `node scripts/gate-doc-integrity.mjs` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`.
- `node scripts/gate-adr-review-integrity.mjs` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=31 ADVISORY=0`, `VERDICT: PASS`.
- `node scripts/gate-session-stamp-order.mjs` → exit 0, `TOTAL: 2601 stamps across 81 file(s), 0 violation(s)`, `VERDICT: PASS`.
- `node scripts/gate-session-stamp-future.mjs` → exit 0, `TOTALS AHEAD=0 COMPARABLE=2600 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`.
