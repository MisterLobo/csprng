<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: TKT-289c — P (AI) runtime verifies Core JWT with the new asymmetric key

- **Type:** bugfix
- **Priority:** P0
- **Tags:** auth, crypto, verification, ai
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (author/cutter); backend-dev (implementer); backend-testing (testing); backend-qa (QA); backend-lead (closer)
- **Created:** 2026-10-23
- **Linked sessions:** docs/sessions/2026-10-23.md

## Goal

The P runtime (`apps/ai`, `EmbeddingAuthInterceptor`) verifies the forwarded Core bearer with HS256 only. When `CSPRNG_MINT_TRANSIT=1` arms the asymmetric mint, Core mints RS256 tokens, so P rejects every call with `signature invalid`. Make P verify RS256 using the public key Core caches in Valkey (`core:pubkey`), keeping the HS256 path for the unarmed case.

## Scope

- In scope: `apps/ai/src/embedding_servicer.py` (config + `_verify`), `apps/ai/pyproject.toml` (deps), tests under `apps/ai/tests/`.
- Out of scope: changing Core mint or Valkey key layout; building an HTTP JWKS route (ADR-037).

## Implementation details

- Add `redis` (redis-py) and `cryptography` to `apps/ai` deps (PyJWT needs `cryptography` for RS256).
- `EmbeddingServicerConfig.from_env`: when `CSPRNG_MINT_TRANSIT == "1"`, connect to Valkey via `REDIS_URL` and GET `core:pubkey`; store as `jwt_public_key_pem`. Fail closed (empty) on any error so P denies rather than accepts.
- `_verify`: if `jwt_public_key_pem` is set, verify RS256 with it (PyJWT, algorithms=["RS256"]); else verify HS256 with `jwt_secret` (existing). Accept only the alg matching the configured material.

## Acceptance criteria

- [ ] AC1: With `CSPRNG_MINT_TRANSIT=1` and Valkey holding `core:pubkey`, an RS256 token minted by Core passes P verification (exit 0).
- [ ] AC2: With Transit unset, the existing HS256 path still passes (no regression).
- [ ] AC3: `ruff`/`mypy`/tests green.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-23 | Migrate P to RS256 via Valkey `core:pubkey`, HS256 fallback when unarmed | ADR-037 caches the public key in Valkey; P already has `REDIS_URL`. Mirrors Core's armed/unarmed dispatch. | Keep HS256 forever (rejected: breaks when Transit armed); read key from env (rejected: diverges from ADR-037 caching contract) |

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- `redis-py` and `cryptography` are new deps; license check required (both MIT/BSD, OSS-friendly).
- If Valkey is unreachable at boot, P denies all calls (fail closed) — acceptable.

## Files touched (TKT-289c)

- `apps/ai/pyproject.toml`
- `apps/ai/src/embedding_servicer.py`
- `apps/ai/tests/...`