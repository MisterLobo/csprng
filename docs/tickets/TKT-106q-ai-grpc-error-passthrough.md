<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: AI P-proxy gRPC error-code pass-through (discovery UNAVAILABLE masking)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, ai, observability
- **Status:** `open` (dispatched to Supervisor lane, user direct instruction 2026-10-18)
- **Responsible agent:** Supervisor
- **Agents (lifecycle):** author/cutter: Supervisor; implementer: Supervisor (pending work); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-18
- **Linked sessions:** `docs/sessions/2026-10-18.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation); scoped to the **P-proxy contract landed by TKT-106p** (re-closed twice, `d6e341b1`/`c4cbe265`) — implement-time defect found while investigating a live 2026-10-18 ~09:06 gateway incident report.

## Goal

P's `SemanticRetrieval` proxy stops flattening every downstream gRPC failure into `UNAVAILABLE`. Each backend `RpcError` surfaces through P **verbatim** (same `StatusCode`, same details), so the gateway's `translate()` mapping (`apps/gateway/src/discovery/backends.ts:307-334`) can serve the designed HTTP semantics: a rejected/expired JWT reaches the client as **401 `invalid_or_expired`**, not a lying **503 `upstream_unavailable`**; G `INVALID_ARGUMENT` reaches it as 400; genuine unreachability remains UNAVAILABLE → 503.

## Background / context

While investigating the user-reported gateway log (`discovery.ranked … outcome=backend_error code=UNAVAILABLE latency_ms=28`, request 2026-10-18 09:06:13), a direct probe against the live P (`:50053`, dummy bearer) returned:

```
RPC-ERROR code: UNAVAILABLE
details: core backend unreachable (SemanticRetrieval/Search): UNAUTHENTICATED - tenant context required
```

G correctly refused the invalid token with `UNAUTHENTICATED`; P's catch-alls (`apps/ai/src/semantic_retrieval_proxy.py:169-175` Retrieve, `:209-214` Search) abort **every** `grpc.RpcError` as `UNAVAILABLE`, so the gateway 503s auth failures as infra outages. The mask also invalidated incident triage: the 09:06:13 line could not distinguish "P down / G down / bad token / G error" from the gateway log alone. TKT-106p closed **twice** with this latent: its tests assert `UNAVAILABLE` + `"core backend unreachable" in details` — an assertion that passes EVEN WHEN core answers (the masked UNAUTHENTICATED), i.e. the suite certifies the masking instead of the contract.

## Scope

- In scope:
  - `Retrieve` + `Search` in `apps/ai/src/semantic_retrieval_proxy.py`: abort with the upstream's own code verbatim; honest detail prefix; docstring/comment updates stating the pass-through contract.
  - `apps/ai/tests/test_ai_server.py`: repair the two masking-certifying assertions; add hermetic pass-through tests (fake upstream core that aborts non-transport codes).
- Out of scope / non-goals:
  - `apps/gateway/**` — `translate()` already implements the per-code mapping this fix feeds; zero gateway changes.
  - `SignalProxy` (`apps/ai/src/signal_proxy.py`) — same catch-all pattern, different consumers/contract (signal enrichment); named handoff, not this lane.
  - Gateway process restart / live-stack bring-up — the fix is P-side; the user restarts the dev P in their own terminal (STOP LINE: the lane records the live-probe method and does not touch the user's process).

## Implementation details

- **Pass-through shape (both methods):** `except grpc.RpcError as e: await context.abort(e.code(), f"core backend failure (SemanticRetrieval/{METHOD}): {e.code().name} - {e.details()}")` — code copied verbatim from the downstream error; detail string names the method and carries the inner `details()`; no whitelist of "translatable" codes (callback: every code passes, including UNAVAILABLE itself so genuine unreachability still maps 503).
- **Proxy-side stub failures stay UNAVAILABLE:** the `not self._stub` aborts (`semantic_retrieval_proxy.py:162, 190`) are unchanged — a mis-initialized local proxy is P's own out-of-service state, correctly an infra 503.
- **Boundary (consumed interface — G's `SemanticRetrieval` server, owner: landed 106p/106b-j contracts):** this lane changes ONLY how P re-emits G's error status; it does not alter request/response shapes, the `authorization` metadata forward (`:198-201`), the re-embed step (`_reembed_envelope`), or G's interceptor. Re-embed exceptions (e.g. vLLM down) are NOT wrapped here — they surface as gRPC UNKNOWN on their own; noted as a named follow-up, not fixed in this lane.
- **Test repair:** the two reachability assertions switch from string-matching `"core backend unreachable"` (passes under masking) to code-level assertions; the down-core case keeps expecting `UNAVAILABLE` ONLY via verbatim pass-through of the client transport error.
- **Hermetic pass-through test:** in-process `grpc.aio.server` (the established `TestSemanticRetrievalProxy` pattern) hosting a fake core servicer that aborts `Search`/`Retrieve` with `UNAUTHENTICATED` (and a second code for the negative case); a `SemanticRetrievalProxy(target=fake_addr, embedding_service=None)` behind the same in-process server pattern; client call asserts the code arrives verbatim and the inner details text survives.

## Plan

1. Implement the pass-through in `semantic_retrieval_proxy.py` (Retrieve + Search) with honest detail prefix and docstring updates.
2. Update `test_ai_server.py`: repair the two assert-equal-code reachability tests; add hermetic pass-through tests for UNAUTHENTICATED (+ one more non-transport code, e.g. INVALID_ARGUMENT) for both methods.
3. Run gates: `npx nx run ai:test` and `npx nx run ai:lint` (ruff); paste evidence in `## Verification` and `## Audit`.
4. Live confirmation method (no stack mutation): scratch P on a spare port pointed at the live core, dummy-bearer probe → expect verbatim `UNAUTHENTICATED` (gateway `translate()` maps it to 401; gateway spec already pins that mapping — cite if present).
5. QA gate (owner: testing + QA agents): this lane has no Go code — `go vet ./...` is N/A; the Python gates are pytest + ruff above; record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-18 | Cut as `TKT-106q` under parent TKT-106 (lettered family child), scoped to the P-proxy error-emission contract; top-level ticket number REJECTED by user directive ("should be under 106") | The defect lives in the 106p P-proxy contract; the 106 family is the canonical home for search-pipeline work and the parent index keeps the lane traceable | `TKT-272` standalone top-level (rejected: user directive 2026-10-18); editing done TKT-106p in place to widen its scope (rejected: 106p is done/collapsed twice — reopening a closed contract ticket for a found defect is worse than a scoped child with its own close bar); opening a fresh letter under 106p's own number (rejected: lettered children attach to the numbered parent, not to lettered siblings — TKT-106a forme precedent all alphabet attach to TKT-106) |
| 2026-10-18 | Verbatim code pass-through, not a re-mapping whitelist | P is a transport-level proxy; it has no jurisdiction over auth semantics (it cannot distinguish "core said NO" from "network smashed") — any second mapping in the chain drifts from G's canonical codes; the gateway ALREADY implements the desired per-code HTTP mapping, so feeding it the true code is the minimal correct design; verbatim also preserves diagnostics (the inner details ride along) | Whitelist UNAUTHENTICATED/PERMISSION_DENIED/INVALID_ARGUMENT and keep catch-all UNAVAILABLE for the rest (rejected: every future non-listed code keeps lying as 503 — the exact failure being fixed); forwarding ONLY the code and dropping P's method prefix from details (rejected: the method name is the operator's clue for which leg died, keep it); wrapping re-embed HTTP failures to UNAVAILABLE here (rejected: out of this lane's contract, named follow-up) |
| 2026-10-18 | Test repair replaces the string assertion with code assertions; hermetic fake-core tests prove pass-through | The old assertion `"core backend unreachable" in details` certifies the MASKING — it turns green whether core is down or refused the caller, which is precisely how this shipped past 106p's closes twice | Keeping the string check alongside code checks (rejected: the string no longer exists with the honest prefix; asserting backwards compat of a lying message is wrong); only adding new tests without repairing the old ones (rejected: the old assertion would keep certifying masking-shaped UNAVAILABLE) |

## Acceptance criteria

- [ ] AC1: `Search` pass-through — a downstream `UNAUTHENTICATED` from core surfaces from P verbatim. Pass bar: `cd apps/ai && .venv/bin/python -m pytest tests/test_ai_server.py -k passthrough -v` → exit 0, `test_search_passes_through_unauthenticated` PASSED (hermetic fake-core server).
- [ ] AC2: `Retrieve` pass-through — same contract on the Retrieve leg (second non-transport code covered, e.g. `INVALID_ARGUMENT`). Pass bar: same suite → `test_retrieve_passes_through_*` PASSED.
- [ ] AC3: down-core connectivity contract preserved — a dead core target still surfaces `UNAVAILABLE` from P (via verbatim transport-error pass-through). Pass bar: `cd apps/ai && .venv/bin/python -m pytest tests/test_ai_server.py -k reachability_via_grpc -v` → exit 0 with code-level assertions (no `"core backend unreachable"` string assertion remains).
- [ ] AC4: no blanket re-coding remains — the pass-through is implemented as `context.abort(e.code(), …)` in both catch-alls. Pass bar: `rg -n "StatusCode.UNAVAILABLE" apps/ai/src/semantic_retrieval_proxy.py` → matches ONLY the two `not self._stub` aborts (proxy-initialization states), zero RpcError catch-alls.
- [ ] AC5: Python gates green — `npx nx run ai:test` → exit 0 (all suites), `npx nx run ai:lint` (ruff) → exit 0.
- [ ] AC6: doc-integrity gate green at close — `node scripts/gate-doc-integrity.mjs` → exit 0 (REGRESSION=0) at the closing commit.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<commands pasted at close>
```

## Files touched (TKT-106q)

- `apps/ai/src/semantic_retrieval_proxy.py` — verbatim error-code pass-through in `Retrieve` + `Search`; honest detail prefix; docstring/comment updates stating the pass-through contract. SHA: (pending implementation commit)
- `apps/ai/tests/test_ai_server.py` — repair the two masking-certifying reachability assertions; add hermetic pass-through tests. SHA: (pending implementation commit)
- `docs/tickets/TKT-106q-ai-grpc-error-passthrough.md` — this ticket. SHA: (cutting commit)
- `docs/tickets/README.md` — index row for TKT-106q. SHA: (cutting commit)

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (testing) | `npx nx run ai:test` | (pending paste) |
| (pending) | (qa) | `npx nx run ai:lint` (ruff) | (pending paste) |
| (pending) | (devops-qa) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | (pending) |
| (pending) | (team lead) | Close verdict + commits | (pending) |

## Risks / open questions

- **SignalProxy carries the same defect** (`signal_proxy.py` catch-all) — named follow-up for its owning lane; NOT fixed here.
- **Re-embed HTTP failures surface as UNKNOWN** (unhandled exception → grpc UNKNOWN → gateway 502 `upstream_error`): honest but blunt; explicit mapping remains a named follow-up.
- **Live-stack confirmation** requires the dev P process restarted by the user (their terminal); the ticket's hermetic tests carry the proof until then.
- The 09:06:13 incident's own UNAVAILABLE line remains best-explained as the P-restart connect race (28ms ≪ deadline); this fix makes any FUTURE such line carry the true cause.
