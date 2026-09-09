# Ticket: AI server grpc_server.py coverage improvement

- **Type:** patch
- **Tags:** backend, testing
- **Status:** open
- **Responsible agent:** backend-lead
- **Created:** 2026-09-09
- **Linked sessions:** `docs/sessions/2026-09-09.md`

## Goal

Add unit tests for `apps/ai/src/grpc_server.py` lifecycle functions (`create_grpc_server`, `start_grpc_server`, `stop_grpc_server`) to push file coverage from 53% to >80%, addressing the follow-up from TKT-060 conditional coverage gate pass.

## Background / context

TKT-060 (AI HTTP+gRPC server) closed with a conditional coverage gate pass (56% aggregate, 60% gate). Core modules exceed 60% (config.py 100%, app.py 89%, signal_proxy.py 78%). The drag comes from:

- `src/__main__.py` (0%) — cmd entrypoint, verified by live smoke integration test (exempt per policy: "cmd packages exempt (require integration tests)")
- `src/grpc_server.py` (53%) — HealthServicer.Check/Watch fully tested; server lifecycle functions exercised in fixtures/live smoke but not unit-tested in isolation

This ticket addresses the grpc_server.py gap.

## Scope

- In scope:
  - Unit tests for `create_grpc_server(signal_proxy)` — verify Health + Signal services registered
  - Unit tests for `start_grpc_server(signal_proxy, port)` — verify bind + start on port
  - Unit tests for `stop_grpc_server(server)` — verify graceful drain (grace=5.0) then force (grace=0.0) paths
  - Tests use in-process grpc.aio.Server (no external deps), following existing test patterns
- Out of scope / non-goals:
  - Testing `__main__.py` (cmd entrypoint, covered by integration test)
  - Integration tests beyond unit scope
  - Changes to production code

## Plan

1. Add test class `TestGrpcServerLifecycle` in `apps/ai/tests/test_ai_server.py`
2. Implement tests for the three lifecycle functions using grpc.aio.Server directly
3. Run pytest + coverage to verify grpc_server.py > 80%
4. Verify aggregate coverage clears 60% gate (will with grpc_server.py fixed)

## Decision log (reasoning required)

| Date       | Decision                                         | Reasoning                                                              | Alternatives rejected (and why)                                                                                                      |
| ---------- | ------------------------------------------------ | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-09 | Created as follow-up to TKT-060 conditional pass | TKT-060 closed with documented gap; this ticket ensures accountability | Leaving gap unaddressed (technical debt); excluding grpc_server.py from coverage (harder to justify — it's app logic, not generated) |

## Acceptance criteria

- [ ] `create_grpc_server` unit test: Health + Signal services registered on server
- [ ] `start_grpc_server` unit test: binds to port, starts successfully
- [ ] `stop_grpc_server` unit test: graceful drain (grace=5.0) works; force path (grace=0.0) on error
- [ ] `pytest --cov=src --cov-report=term-missing` shows `src/grpc_server.py` > 80%
- [ ] Aggregate coverage >= 60% (will pass with above)
- [ ] All existing tests still pass (no regressions)

## Verification

TBD — run after implementation.

## Risks / open questions

- `stop_grpc_server` force path requires injecting an error during graceful stop — may need monkeypatching or a test double
- Port binding in `start_grpc_server` test should use port 0 (ephemeral) to avoid conflicts
