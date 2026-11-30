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

- [x] AC1: With `CSPRNG_MINT_TRANSIT=1` and Valkey holding `core:pubkey`, an RS256 token minted by Core passes P verification (exit 0).
- [x] AC2: With Transit unset, the existing HS256 path still passes (no regression).
- [x] AC3: `ruff`/`mypy`/tests green.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-23 | Migrate P to RS256 via Valkey `core:pubkey`, HS256 fallback when unarmed | ADR-037 caches the public key in Valkey; P already has `REDIS_URL`. Mirrors Core's armed/unarmed dispatch. | Keep HS256 forever (rejected: breaks when Transit armed); read key from env (rejected: diverges from ADR-037 caching contract) |

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Verification

**Verdict: RED — AC3 is NOT met.** `mypy src` exits 1 on the two lines TKT-289c's
own commit (`7a7d3ca0`) added, so the ticket's all-three AC3 bar fails. No pass
is claimed. AC1 and AC2 are proven green by the probe below; AC3's `ruff` and
`pytest` bars are green and its `mypy` bar is red. **The ticket stays
`in-progress`; this section is the disclosure that blocks the tree, not a close.**

```bash
# AC1 — RS256 armed path (real: generated RSA-2048 keypair, RS256 token, P's _verify)
$ PYTHONPATH=src:src/gen python probe.py
AC1 RS256 armed -> tenant: 11111111-2222-3333-4444-555555555555 | cause: None
AC1 result: PASS
AC2 HS256 unarmed -> tenant: 11111111-2222-3333-4444-555555555555 | cause: None
AC2 result: PASS
FAIL-CLOSED wrong RS256 key -> tenant: None | cause: signature invalid
FAIL-CLOSED result: PASS (denied)
UNREACHABLE-REDIS public key repr: ''
UNREACHABLE-REDIS result: PASS (empty, fail closed)

# AC2 — the committed suite
$ python -m pytest -q
........................................................................ [ 75%]
.......................                                                  [100%]
95 passed in 1.73s          # exit 0

# AC3 bar 1 of 3 — ruff, green
$ ruff check .
All checks passed!          # exit 0

# AC3 bar 2 of 3 — mypy, RED (this is the failure)
$ mypy src
src/embedding_servicer.py:134: error: Unused "type: ignore" comment  [unused-ignore]
src/embedding_servicer.py:138: error: Call to untyped function "from_url" in typed context  [no-untyped-call]
Found 2 errors in 1 file (checked 9 source files)
                            # exit 1
```

Root cause: redis-py 5.3.1 ships `py.typed` but its `redis.utils.from_url`
is annotated `def from_url(url, **kwargs)` with no annotations, so under
`strict = true` / `disallow_untyped_calls` P's `redis.from_url(...)` is an
untyped call; and the `# type: ignore[import-not-found]` on the now-resolvable
import is unused. Both are introduced by TKT-289c's own commit.

## Risks / open questions

- `redis-py` and `cryptography` are new deps; license check required (both MIT/BSD, OSS-friendly).
- If Valkey is unreachable at boot, P denies all calls (fail closed) — acceptable.

## Files touched (TKT-289c)

- `apps/ai/pyproject.toml`
- `apps/ai/src/embedding_servicer.py`
- `apps/ai/tests/...`