# Embedding Service gRPC Adapter (TKT-106z)
"""gRPC adapter serving the ADR-018b G->P embedding hop.

ADR-018b reorders the v1 discovery request path from N->P->G->N to
N->G->P->G->N. This module is the P side of that reorder: G is the
CLIENT of `csprng.search.v1.EmbeddingService/EmbedQuery` and P is the
SERVER. P dials nobody on this hop — the P->G direction is gone.

Two responsibilities, kept deliberately apart:

* `EmbeddingServicer.EmbedQuery` — BEARER-BLIND. It embeds the request's
  structured envelope into the 768-dim server space with the existing vLLM
  embedding service and returns the vector plus the SERVER's model stamp.
  It never sees the caller's token and never sees a tenant.
* `EmbeddingAuthInterceptor` — the ONLY bearer-aware component in P. It
  verifies the forwarded Core assertion independently (the same HS256
  secret G verifies with), derives the tenant from the verified claims as
  a LOCAL fact of the validation branch, and decides allow/deny. The
  derived tenant is consumed by exactly two things: the allow/deny
  decision and the per-request log record. It is never returned, never
  written into the embedding text, and never forwarded onward — P
  forwards nothing on this hop.

Fail-closed by construction (ADR-018b; TKT-106z F9/F43/F54):

* With no verification key configured, EVERY call is denied. P never
  skips validation, never falls back to accept and never uses a default
  secret — a source-controlled default would make a production
  misconfiguration silently accept dev-signed tokens.
* An EMPTY enforced set is a WIRING ERROR: it refuses every call with a
  non-authz status and a non-authz message, never with the authz literal.
  (G's precedent, `apps/core/internal/server/jwt_tenant_interceptor.go`.)
* A method OUTSIDE the enforced set is PASSED STRAIGHT THROUGH, with the
  context untouched. That is what leaves `grpc.health.v1.Health` (mesh
  liveness probes carry no bearer) and the Signal service working exactly
  as they did before this slice landed.

The denial message is byte-identical to the family's literal
`search not permitted` (`apps/core/internal/server/pipeline_wiring.go`):
P defines no second literal, because a differing literal would itself be
a hop-level oracle. The CAUSE never reaches the wire — it goes to P's own
log — and the TOKEN is never written anywhere at all.
"""

import logging
import os
import uuid
from collections.abc import Awaitable, Callable, Mapping
from dataclasses import dataclass
from typing import Any, Final

import grpc  # type: ignore[import-untyped]
import jwt
from csprng.search.v1 import search_pb2, search_pb2_grpc  # type: ignore[import-not-found]
from grpc import ServicerContext

from .embedding_service import (
    EmbeddingBackend,
    ModelNotReadyError,
    UpstreamContractError,
    UpstreamRejectedError,
    UpstreamUnavailableError,
)

logger = logging.getLogger(__name__)

# ---------------------------------------------------------------------------
# The authz surface
# ---------------------------------------------------------------------------

# Byte-identical to the family's literal (apps/core/internal/server/
# pipeline_wiring.go). P defines no second literal: a differing literal
# would itself be a hop-level oracle.
_AUTHZ_DENIAL_MESSAGE: Final[str] = "search not permitted"

# The EMPTY-enforced-set refusal is a WIRING ERROR, not a credential
# denial, so it carries its own status (INTERNAL, raised by the
# interceptor) and its own message. It must never reuse the authz literal.
_AUTH_WIRING_ERROR_MESSAGE: Final[str] = "embedding service auth wiring error"

# The single enforced method. The gRPC server also serves
# `grpc.health.v1.Health` (mesh liveness probes carry no bearer) and the
# Signal service, so the interceptor is method-scoped.
_DEFAULT_ENFORCED_METHOD: Final[str] = "/csprng.search.v1.EmbeddingService/EmbedQuery"

# The defaults are G's OWN defaults, so P's accept set equals G's by
# construction (apps/core/internal/authz/mint.go).
_DEFAULT_JWT_ISSUER: Final[str] = "csprng-core"
_DEFAULT_JWT_AUDIENCE: Final[str] = "csprng-core"
_DEFAULT_JWT_KID: Final[str] = "phase1-hs256"

# The role vocabulary is a TRANSCRIPTION of `authz.AllRoles()`
# (apps/core/internal/authz/matrix.go) — the seven role strings — not a
# re-derivation. `b1.platform_admin` is the ONLY B1-platform role, so it
# alone may carry a token without a `tenant_id`.
_ALL_ROLES: Final[frozenset[str]] = frozenset(
    {
        "b1.platform_admin",
        "b2.org_admin",
        "b2.org_member",
        "b2.org_viewer",
        "c.provider",
        "c.consumer",
        "c.independent",
    }
)
_B1_PLATFORM_ROLES: Final[frozenset[str]] = frozenset({"b1.platform_admin"})

# G carries the nil UUID for a B1-platform token that omits `tenant_id`
# (apps/core/internal/server/jwt_tenant_interceptor.go). P mirrors it, so
# the allowed log record's `tenant_id` field has one shape.
_NIL_TENANT_ID: Final[str] = str(uuid.UUID(int=0))


def _public_key_pem_from_env(env: Mapping[str, str]) -> str:
    """Read the Core JWT public key (SPKI PEM) for RS256 verification.

    When `CSPRNG_MINT_TRANSIT=1` is armed, Core mints RS256 tokens and caches
    the public key in Valkey under `core:pubkey`. P reads it from Valkey
    (REDIS_URL) so it matches ADR-037's caching contract. An explicit
    `CSPRNG_JWT_PUBLIC_KEY` env override (PEM) takes precedence (used by
    tests and air-gapped deployments). Returns "" when unarmed or unavailable
    so P fails closed to the HS256 path only when a secret is configured.
    """
    override = env.get("CSPRNG_JWT_PUBLIC_KEY", "").strip()
    if override:
        return override
    if env.get("CSPRNG_MINT_TRANSIT", "") != "1":
        return ""
    redis_url = env.get("REDIS_URL") or env.get("VALKEY_URL", "")
    if not redis_url:
        return ""
    try:
        import redis  # type: ignore[import-not-found]
    except ImportError:
        return ""
    try:
        client = redis.from_url(redis_url, socket_connect_timeout=5)
        raw = client.get("core:pubkey")
        if isinstance(raw, bytes | bytearray):
            return bytes(raw).decode("utf-8", errors="replace").strip()
        if isinstance(raw, str):
            return raw.strip()
    except Exception:  # noqa: BLE001 - fail closed, never accept
        return ""
    return ""

def _leeway_from_env(env: Mapping[str, str]) -> int:
    """Read `CSPRNG_JWT_LEEWAY_SECONDS`; default 0 (G's own default)."""
    raw = env.get("CSPRNG_JWT_LEEWAY_SECONDS", "0")
    try:
        seconds = int(raw)
    except (TypeError, ValueError):
        return 0
    return seconds if seconds > 0 else 0


def _read_bearer(metadata: Any) -> str:
    """Extract the bearer token from the invocation metadata.

    grpcio's aio metadata is a tuple of `_Metadatum` namedtuples with `str`
    keys and `str` values (NOT bytes, unlike the sync grpc runtime); the
    value is `"Bearer <token>"`. The token is returned to the verifier and
    to NOTHING else — it is never logged and never written anywhere.
    """
    for key, value in metadata or ():
        if key == "authorization":
            raw = value.decode() if isinstance(value, bytes) else str(value)
            if raw.startswith("Bearer "):
                token = raw[len("Bearer ") :].strip()
                if token:
                    return token
    return ""


@dataclass(frozen=True)
class EmbeddingServicerConfig:
    """The JWT knobs P needs to verify a forwarded Core assertion.

    Every knob arrives through the constructor: this module NEVER reads
    the environment at import time and NEVER imports `apps/ai/src/config.py`
    (that module performs `load_dotenv()` at import, which would make the
    servicer import-time environment-dependent). `from_env()` is called at
    the composition root (`apps/ai/src/app.py`), exactly as
    `EmbeddingConfig.from_env()` is.

    `enforced_methods` is CONSTRUCTOR-ONLY: it has NO environment
    variable. An env-overridable enforced set would let a misconfiguration
    WIDEN the gate, and the fail-closed rule only holds if a
    misconfiguration can narrow the gate, never open it.

    `jwt_kid` is carried as the Phase-2 key-id knob the RS256/JWKS
    migration will use. It is UNENFORCED today: G's Phase 1 accepts any
    non-empty `kid`, so a `kid` match would make P stricter than G and
    break the accept-set equality this slice exists to hold.
    """

    jwt_secret: str = ""
    jwt_public_key_pem: str = ""
    jwt_issuer: str = _DEFAULT_JWT_ISSUER
    jwt_audience: str = _DEFAULT_JWT_AUDIENCE
    jwt_kid: str = _DEFAULT_JWT_KID
    jwt_leeway_seconds: int = 0
    enforced_methods: tuple[str, ...] = (_DEFAULT_ENFORCED_METHOD,)

    @classmethod
    def from_env(
        cls, environ: Mapping[str, str] | None = None
    ) -> "EmbeddingServicerConfig":
        """Build the surface from the environment.

        `environ` is an injection point, not a convenience: tests pass their
        own mapping so an ambient `.env` cannot decide what a default is.
        Omitting it reads the process environment, which is what the
        production path does.
        """
        env: Mapping[str, str] = os.environ if environ is None else environ
        return cls(
            jwt_secret=env.get("CSPRNG_JWT_SECRET", ""),
            jwt_public_key_pem=_public_key_pem_from_env(env),
            jwt_issuer=env.get("CSPRNG_JWT_ISSUER", _DEFAULT_JWT_ISSUER),
            jwt_audience=env.get("CSPRNG_JWT_AUDIENCE", _DEFAULT_JWT_AUDIENCE),
            jwt_kid=env.get("CSPRNG_JWT_KID", _DEFAULT_JWT_KID),
            jwt_leeway_seconds=_leeway_from_env(env),
        )


class EmbeddingAuthInterceptor(grpc.aio.ServerInterceptor):  # type: ignore[misc]
    """The only bearer-aware component in P (ADR-018b; TKT-106z F27).

    It reads the caller's bearer from the invocation metadata, verifies it
    independently against the same HS256 secret G verifies with, derives
    the tenant from the verified claims, decides allow/deny, and emits the
    per-request log record.

    It holds the token for the length of the verification and for NOTHING
    else: the token is never logged, never written to stdout or stderr,
    never put into an exception message and never put into a gRPC status
    message or detail. Only the denial CAUSE is logged, and it is an
    operator-facing diagnosis ("issuer mismatch", "signature invalid", …).
    """

    def __init__(self, config: EmbeddingServicerConfig) -> None:
        self._config = config

    def _verify(self, bearer: str) -> tuple[str | None, str | None]:
        """Verify the bearer; return `(tenant_id, None)` or `(None, cause)`.

        The accept set EQUALS G's for the Core assertion
        (`authz.ValidateClaims`, apps/core/internal/authz/claims.go): HS256
        only; `exp` present and not past; `iss` as configured; `aud`
        containing the configured audience; a non-empty `sub`; a non-empty
        `roles` list whose every entry is a known role; and a `tenant_id`
        that is present and UUID-shaped UNLESS every role is a
        B1-platform role.

        The returned tenant is a LOCAL fact of this validation branch. It
        is consumed by the allow/deny decision and by the log record, and
        by nothing else.
        """
        if not bearer:
            return None, "no bearer"
        if not self._config.jwt_secret and not self._config.jwt_public_key_pem:
            # Fail closed: an unconfigured P denies EVERY call. It never
            # skips validation and never falls back to accept.
            return None, "no verification key configured"
        claims = None
        last_cause = "signature invalid"
        # Try RS256 first when a public key is configured (armed path),
        # then HS256 (unarmed path). A token verifies if either succeeds.
        if self._config.jwt_public_key_pem:
            try:
                claims = jwt.decode(
                    bearer,
                    self._config.jwt_public_key_pem,
                    algorithms=["RS256"],
                    issuer=self._config.jwt_issuer,
                    audience=self._config.jwt_audience,
                    leeway=self._config.jwt_leeway_seconds,
                    options={"require": ["exp"]},
                )
            except jwt.ExpiredSignatureError:
                return None, "expired"
            except jwt.InvalidIssuerError:
                return None, "issuer mismatch"
            except jwt.InvalidAudienceError:
                return None, "audience mismatch"
            except jwt.MissingRequiredClaimError as exc:
                if exc.claim == "exp":
                    return None, "missing exp"
                if exc.claim == "iss":
                    return None, "issuer mismatch"
                if exc.claim == "aud":
                    return None, "audience mismatch"
                return None, "missing claim"
            except jwt.InvalidTokenError:
                last_cause = "signature invalid"
        if claims is None and self._config.jwt_secret:
            try:
                claims = jwt.decode(
                    bearer,
                    self._config.jwt_secret,
                    algorithms=["HS256"],
                    issuer=self._config.jwt_issuer,
                    audience=self._config.jwt_audience,
                    leeway=self._config.jwt_leeway_seconds,
                    options={"require": ["exp"]},
                )
            except jwt.ExpiredSignatureError:
                return None, "expired"
            except jwt.InvalidIssuerError:
                return None, "issuer mismatch"
            except jwt.InvalidAudienceError:
                return None, "audience mismatch"
            except jwt.MissingRequiredClaimError as exc:
                if exc.claim == "exp":
                    return None, "missing exp"
                if exc.claim == "iss":
                    return None, "issuer mismatch"
                if exc.claim == "aud":
                    return None, "audience mismatch"
                return None, "missing claim"
            except jwt.InvalidTokenError:
                last_cause = "signature invalid"
        if claims is None:
            return None, last_cause

        subject = claims.get("sub")
        if not isinstance(subject, str) or not subject:
            return None, "missing sub"

        roles = claims.get("roles")
        if not isinstance(roles, list) or not roles:
            return None, "missing roles"
        for role in roles:
            if not isinstance(role, str) or role not in _ALL_ROLES:
                return None, "unknown role"

        tenant_id = claims.get("tenant_id")
        if not isinstance(tenant_id, str) or not tenant_id:
            # A B1-platform token may omit the tenant (G admits it and
            # carries the nil UUID); every other role must carry one.
            if all(role in _B1_PLATFORM_ROLES for role in roles):
                return _NIL_TENANT_ID, None
            return None, "missing tenant_id"
        try:
            uuid.UUID(tenant_id)
        except (ValueError, AttributeError, TypeError):
            return None, "tenant_id is not a UUID"
        return tenant_id, None

    async def intercept_service(
        self,
        continuation: Callable[[Any], Awaitable[Any]],
        handler_call_details: Any,
    ) -> Any:
        """Wrap the enforced method's behaviour with the bearer check.

        `intercept_service` MUST return an `RpcMethodHandler`, not a bare
        coroutine: grpcio reads `request_streaming` on the returned value,
        so a plain function surfaces as `UNKNOWN` with an AttributeError
        instead of the intended status. The abort therefore happens INSIDE
        the wrapped behaviour, where a `ServicerContext` exists — raising
        `AbortError` from here has no context to abort with.
        """
        handler = await continuation(handler_call_details)
        if handler is None:
            return None
        if not self._config.enforced_methods:
            # EMPTY ENFORCED SET — a WIRING ERROR, not a credential denial.
            # Refuse EVERY call with a NON-authz status; never the authz
            # literal. Without this branch every method is "not in" the
            # set, so every call would pass through unauthenticated.
            async def refuse(request: Any, context: Any) -> Any:
                await context.abort(
                    grpc.StatusCode.INTERNAL, _AUTH_WIRING_ERROR_MESSAGE
                )

            return grpc.unary_unary_rpc_method_handler(
                refuse,
                request_deserializer=handler.request_deserializer,
                response_serializer=handler.response_serializer,
            )
        if handler_call_details.method not in self._config.enforced_methods:
            # Outside the enforced set → PASS STRAIGHT THROUGH, context
            # untouched. That is what leaves the health check (mesh
            # liveness probes carry no bearer) and the Signal service
            # working exactly as before.
            return handler

        method = handler_call_details.method

        async def wrapped(request: Any, context: Any) -> Any:
            bearer = _read_bearer(handler_call_details.invocation_metadata)
            tenant_id, cause = self._verify(bearer)
            if cause is not None:
                # The CAUSE goes to P's log — the operator's only
                # diagnostic path. The TOKEN never does, and the cause
                # never reaches the wire.
                logger.warning(
                    "embedding service call denied",
                    extra={"method": method, "outcome": "denied", "cause": cause},
                )
                await context.abort(grpc.StatusCode.UNAUTHENTICATED, _AUTHZ_DENIAL_MESSAGE)
            logger.info(
                "embedding service call allowed",
                extra={"method": method, "tenant_id": tenant_id, "outcome": "allowed"},
            )
            return await handler.unary_unary(request, context)

        return grpc.unary_unary_rpc_method_handler(
            wrapped,
            request_deserializer=handler.request_deserializer,
            response_serializer=handler.response_serializer,
        )


class EmbeddingServicer(search_pb2_grpc.EmbeddingServiceServicer):  # type: ignore[misc]
    """gRPC adapter over the embedding service (the ADR-018b G->P hop).

    The servicer is a DISTINCT object from the embedding service: it is a
    gRPC adapter over the vLLM HTTP client that HOLDS the client without
    OWNING it. It has no `start()` and no `stop()` — it dials nothing and
    holds no channel, and that absence of the lifecycle pair is the
    structural signature of the reorder.

    The handler is BEARER-BLIND: it never sees the caller's token and
    never sees the tenant. The bearer is verified by
    `EmbeddingAuthInterceptor`, and the tenant derived there is a local
    fact of that validation branch.
    """

    def __init__(
        self,
        embedding_service: EmbeddingBackend,
        config: EmbeddingServicerConfig,
    ) -> None:
        self._embedding_service = embedding_service
        self._config = config
        self._auth_interceptor = EmbeddingAuthInterceptor(config)

    @property
    def auth_interceptor(self) -> EmbeddingAuthInterceptor:
        """The public seam: the interceptor the gRPC server attaches."""
        return self._auth_interceptor

    async def EmbedQuery(
        self,
        request: search_pb2.EmbedQueryRequest,
        context: ServicerContext,
    ) -> search_pb2.EmbedQueryResponse:
        """Embed the request's envelope into the 768-dim server space.

        The envelope is the ONLY input. The response carries the vector
        and the SERVER's model stamp — the value the embedding service
        reported, never a request-carried one. The `<revision>` in that
        stamp is deployment-supplied (the tree's default is "unknown").
        """
        envelope_text = _envelope_to_text(request.envelope)
        if not envelope_text.strip():
            # Fail closed: there is nothing to fall back to, and a silent
            # empty vector would be a wrong answer. The status is the
            # non-authz INVALID_ARGUMENT — never the authz literal, which
            # would make a malformed request look like a credential denial.
            logger.warning(
                "embedding service call rejected",
                extra={"method": "EmbedQuery", "outcome": "invalid", "cause": "empty envelope"},
            )
            await context.abort(
                grpc.StatusCode.INVALID_ARGUMENT,
                "embedding request carries no envelope content",
            )
        try:
            embedding_result = await self._embedding_service.embed([envelope_text])
        except ModelNotReadyError:
            logger.warning(
                "embedding service call failed",
                extra={"method": "EmbedQuery", "outcome": "unavailable", "cause": "model not loaded"},
            )
            await context.abort(grpc.StatusCode.UNAVAILABLE, "embedding model is not loaded")
        except UpstreamUnavailableError:
            logger.warning(
                "embedding service call failed",
                extra={
                    "method": "EmbedQuery",
                    "outcome": "unavailable",
                    "cause": "upstream unreachable",
                },
            )
            await context.abort(grpc.StatusCode.UNAVAILABLE, "embedding upstream is unreachable")
        except UpstreamRejectedError as exc:
            # A genuine client-side 4xx is the caller's problem; anything
            # else is the upstream's and must not masquerade as ours.
            rejected_code = (
                grpc.StatusCode.FAILED_PRECONDITION
                if exc.status_code < 500
                else grpc.StatusCode.UNAVAILABLE
            )
            logger.warning(
                "embedding service call failed",
                extra={
                    "method": "EmbedQuery",
                    "outcome": "unavailable",
                    "cause": "upstream rejected",
                },
            )
            await context.abort(rejected_code, "embedding upstream rejected the request")
        except UpstreamContractError:
            logger.warning(
                "embedding service call failed",
                extra={
                    "method": "EmbedQuery",
                    "outcome": "internal",
                    "cause": "upstream contract violation",
                },
            )
            await context.abort(
                grpc.StatusCode.INTERNAL, "embedding upstream violated its contract"
            )
        return search_pb2.EmbedQueryResponse(
            embedding=list(embedding_result.data[0].embedding),
            model_version=embedding_result.data[0].model_version,
        )


def _envelope_to_text(envelope: search_pb2.StructuredEnvelope) -> str:
    """Convert a structured envelope to a text representation for embedding.

    Per ADR-035 Option G: the envelope is embedded into 768-dim, not
    the query text. The envelope fields (service_type, subject_tags,
    time_window, language, audience, urgency) are serialized into a
    text representation for the embedding model.
    """
    import json

    parts: list[str] = []
    if envelope.service_type:
        parts.append(envelope.service_type)
    if envelope.subject_tags:
        parts.extend(envelope.subject_tags)
    if envelope.language:
        parts.append(envelope.language)
    if envelope.audience:
        parts.append(envelope.audience)
    if envelope.urgency:
        parts.append(envelope.urgency)
    if envelope.time_window:
        if envelope.time_window.start:
            parts.append(envelope.time_window.start)
        if envelope.time_window.end:
            parts.append(envelope.time_window.end)
    return " ".join(parts) if parts else json.dumps(
        {
            "service_type": envelope.service_type,
            "subject_tags": list(envelope.subject_tags),
            "language": envelope.language,
            "audience": envelope.audience,
            "urgency": envelope.urgency,
        }
    )
