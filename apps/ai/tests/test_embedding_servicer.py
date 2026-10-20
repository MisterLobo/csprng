# Embedding Service gRPC Tests (TKT-106z)
"""Tests for the ADR-018b G->P embedding hop (TKT-106z).

`P` serves `csprng.search.v1.EmbeddingService/EmbedQuery`: it verifies the
forwarded Core bearer INDEPENDENTLY (the ADR-018b C7 control), embeds the
request's structured envelope into the 768-dim server space, and returns the
vector plus the SERVER's model stamp.

Every test runs IN-PROCESS: no socket, no model, no network, no vLLM
process. The embedding service is a REAL `EmbeddingService` over an
`httpx.MockTransport` — the repo's own precedent
(`tests/embedding_stubs.py`) — so the upstream call count is observable and
a denial can be PROVEN to have computed nothing. The count is the control:
a check that aborted AFTER computing would still return no embedding, so
"no embedding in the response" proves nothing on its own.

The bearer is minted HERE, in the test file, because the negative cases
need tokens P must reject. `apps/ai/src` holds NO minting call site
(AC11's guard scans the source tree only).
"""

import ast
import inspect
import logging
import os
import sys
import time
from pathlib import Path
from typing import Any

import grpc
import httpx
import jwt
import pytest

# Ensure src is on path for imports (mirrors tests/test_ai_server.py).
sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import embedding_stubs
from csprng.search.v1 import search_pb2, search_pb2_grpc  # type: ignore[import-not-found]

from src.embedding_servicer import EmbeddingServicer, EmbeddingServicerConfig
from src.grpc_server import create_grpc_server
from src.signal_proxy import SignalProxy

# A signing key for the tests. It is at least 32 bytes so PyJWT does not
# warn about a short HMAC key, and it is a test-only value that exists
# nowhere else.
_SECRET = "test-only-hs256-signing-secret-value-32b"
_OTHER_SECRET = "a-different-test-signing-secret-value"

# The authz literal the family uses (apps/core/internal/server/pipeline_wiring.go).
# P must answer with this EXACT string, and with no other.
_DENIAL = "search not permitted"

# The empty-enforced-set refusal is a WIRING ERROR: its own status and its
# own message, never the authz literal.
_WIRING_ERROR = "embedding service auth wiring error"

_TENANT_ID = "11111111-2222-3333-4444-555555555555"

# Words that mark a value as credential-bearing. Used by the static guard
# below to catch a write of a bearer even on a path the runtime tests do
# not drive.
_CREDENTIAL_WORDS = (
    "token",
    "bearer",
    "authorization",
    "jwt",
    "secret",
    "password",
    "credential",
)


def _claims() -> dict[str, Any]:
    """A Core-shaped claim set — the shape G mints and G's validator accepts."""
    return {
        "sub": "user-1",
        "tenant_id": _TENANT_ID,
        "roles": ["c.consumer"],
        "aud": ["csprng-core"],
        "iss": "csprng-core",
        "exp": int(time.time()) + 300,
    }


def _mint(**overrides: Any) -> str:
    """Mint an HS256 assertion with the Core key; a `None` value REMOVES a claim."""
    claims = _claims()
    for key, value in overrides.items():
        if value is None:
            claims.pop(key, None)
        else:
            claims[key] = value
    return jwt.encode(claims, _SECRET, algorithm="HS256")


def _envelope() -> Any:
    """A minimal, PII-free structured envelope."""
    return search_pb2.StructuredEnvelope(
        service_type="math_tutoring",
        subject_tags=["algebra"],
        language="en",
        audience="children",
        urgency="immediate",
    )


class _Harness:
    """An in-process P server over a counting, stubbed embedding upstream.

    The counter increments on `POST /v1/embeddings` — the ONLY route that
    computes a vector — so "the embedding service was invoked zero times"
    is a fact about the upstream, not an inference from the response.
    """

    def __init__(self, config: EmbeddingServicerConfig) -> None:
        self._config = config
        self.embed_calls = 0
        self._service: Any = None
        self._server: Any = None
        self._channel: Any = None

    async def __aenter__(self) -> "_Harness":
        def handler(request: httpx.Request) -> httpx.Response:
            if request.url.path == "/v1/embeddings":
                self.embed_calls += 1
            return embedding_stubs.healthy_handler(request)

        service = embedding_stubs.make_service(handler)
        await service.start()
        servicer = EmbeddingServicer(embedding_service=service, config=self._config)
        server = await create_grpc_server(SignalProxy(), servicer)
        port = server.add_insecure_port("[::]:0")
        await server.start()
        self._service = service
        self._server = server
        self._channel = grpc.aio.insecure_channel(f"localhost:{port}")
        return self

    async def __aexit__(self, *exc_info: object) -> None:
        if self._channel is not None:
            await self._channel.close()
        if self._server is not None:
            await self._server.stop(grace=0.5)
        if self._service is not None:
            await self._service.stop()

    async def embed(self, bearer: str | None) -> Any:
        """Call EmbedQuery, with the bearer as `authorization` metadata."""
        metadata = () if bearer is None else (("authorization", f"Bearer {bearer}"),)
        stub = search_pb2_grpc.EmbeddingServiceStub(self._channel)
        request = search_pb2.EmbedQueryRequest(envelope=_envelope())
        return await stub.EmbedQuery(request, timeout=5.0, metadata=metadata)


@pytest.mark.asyncio
async def test_embedding_service_returns_768_dim_embedding() -> None:
    """AC3: the servicer returns the 768-dim vector the embedding service made."""
    async with _Harness(EmbeddingServicerConfig(jwt_secret=_SECRET)) as harness:
        response = await harness.embed(_mint())

    assert len(response.embedding) == 768
    assert harness.embed_calls == 1


@pytest.mark.asyncio
async def test_embedding_service_rejects_unverified_bearer(
    caplog: pytest.LogCaptureFixture,
) -> None:
    """AC4: P validates the forwarded bearer INDEPENDENTLY (the C7 control).

    Three sub-cases, and five properties asserted separately:

    (i)   signature — a token P cannot verify;
    (ii)  claims — a token validly signed by the Core key whose CLAIMS P
          rejects;
    (iii) an EMPTY enforced set — a wiring error, refused with its own
          non-authz status and message.

    (1) every authz denial aborts with UNAUTHENTICATED and a message
        byte-identical to the family's literal;
    (2) the embedding service is invoked ZERO times;
    (3) the denials are indistinguishable across causes;
    (4) no derived tenant reaches any consumer on a denied call;
    (5) the empty-set refusal carries INTERNAL and NOT the authz literal.
    """
    caplog.set_level(logging.INFO, logger="src.embedding_servicer")

    cases: dict[str, str] = {
        "foreign signature": jwt.encode(
            _claims(), _OTHER_SECRET, algorithm="HS256"
        ),
        "alg none": jwt.encode(_claims(), key="", algorithm="none"),
        "wrong issuer": _mint(iss="another-issuer"),
        "wrong audience": _mint(aud=["another-audience"]),
        "expired": _mint(exp=int(time.time()) - 60),
        "missing exp": _mint(exp=None),
        "missing sub": _mint(sub=None),
        "unknown role": _mint(roles=["c.not_a_role"]),
        "missing tenant_id": _mint(tenant_id=None),
        "unparseable tenant_id": _mint(tenant_id="not-a-uuid"),
    }

    async with _Harness(EmbeddingServicerConfig(jwt_secret=_SECRET)) as harness:
        for name, token in cases.items():
            with pytest.raises(grpc.RpcError) as excinfo:
                await harness.embed(token)
            # (1) the uniform authz denial.
            assert excinfo.value.code() == grpc.StatusCode.UNAUTHENTICATED, name
            assert excinfo.value.details() == _DENIAL, name
        # (2) the embedding service computed NOTHING.
        assert harness.embed_calls == 0

    # (3) indistinguishable across causes: every denial above carried the
    # same status code and the same byte-identical message (asserted in
    # the loop), so the two cause classes are uniform too.
    denied = [r for r in caplog.records if getattr(r, "outcome", None) == "denied"]
    assert len(denied) == len(cases)
    # (4) no derived tenant reaches any consumer on a denied call.
    for record in denied:
        assert not hasattr(record, "tenant_id")

    # (5) the EMPTY enforced set is refused with its own status and its own
    # message — never the authz literal.
    empty = EmbeddingServicerConfig(jwt_secret=_SECRET, enforced_methods=())
    async with _Harness(empty) as harness:
        with pytest.raises(grpc.RpcError) as excinfo:
            await harness.embed(_mint())
        assert excinfo.value.code() == grpc.StatusCode.INTERNAL
        assert excinfo.value.details() == _WIRING_ERROR
        assert excinfo.value.details() != _DENIAL
        assert harness.embed_calls == 0


@pytest.mark.asyncio
async def test_embedding_service_accepts_a_b1_platform_token_without_tenant_id() -> None:
    """AC5: P's accept set EQUALS G's — a B1-platform token needs no tenant.

    G admits such a token (`apps/core/internal/authz/claims.go`), and a P
    that required `tenant_id` unconditionally would deny every B1 admin
    search and silently degrade it to an empty result set.
    """
    token = _mint(roles=["b1.platform_admin"], tenant_id=None)

    async with _Harness(EmbeddingServicerConfig(jwt_secret=_SECRET)) as harness:
        response = await harness.embed(token)

    assert len(response.embedding) == 768
    assert harness.embed_calls == 1


@pytest.mark.asyncio
async def test_embedding_service_denies_when_no_verification_key_is_configured() -> None:
    """AC6: P FAILS CLOSED with no verification key — it never falls back to accept."""
    async with _Harness(EmbeddingServicerConfig(jwt_secret="")) as harness:
        with pytest.raises(grpc.RpcError) as excinfo:
            await harness.embed(_mint())

        assert excinfo.value.code() == grpc.StatusCode.UNAUTHENTICATED
        assert excinfo.value.details() == _DENIAL
        assert harness.embed_calls == 0


@pytest.mark.asyncio
async def test_embedding_service_denials_are_indistinguishable_across_causes(
    caplog: pytest.LogCaptureFixture,
) -> None:
    """AC7: three causes, one outcome — the cause appears only in P's log."""
    caplog.set_level(logging.INFO, logger="src.embedding_servicer")

    observed: list[tuple[grpc.StatusCode, str]] = []
    async with _Harness(EmbeddingServicerConfig(jwt_secret=_SECRET)) as harness:
        for token in (
            None,
            jwt.encode(_claims(), _OTHER_SECRET, algorithm="HS256"),
            _mint(iss="another-issuer"),
        ):
            with pytest.raises(grpc.RpcError) as excinfo:
                await harness.embed(token)
            observed.append((excinfo.value.code(), excinfo.value.details()))

    assert {code for code, _ in observed} == {grpc.StatusCode.UNAUTHENTICATED}
    assert {details for _, details in observed} == {_DENIAL}

    # The CAUSE is the operator's only diagnostic path — it reaches the log
    # and nothing else. The three causes are distinct in the log and
    # identical on the wire.
    causes = {
        getattr(record, "cause", None)
        for record in caplog.records
        if getattr(record, "outcome", None) == "denied"
    }
    assert causes == {"no bearer", "signature invalid", "issuer mismatch"}


@pytest.mark.asyncio
async def test_embedding_service_response_carries_server_model_stamp() -> None:
    """AC8: the response carries the SERVER's model stamp (provenance).

    The assertion is PROVENANCE, not a commit SHA: the stamp is the value
    the embedding service reported, and the request carries no model
    version at all. The `<revision>` is deployment-supplied — the tree's
    default is "unknown" — so no SHA is asserted here.
    """
    async with _Harness(EmbeddingServicerConfig(jwt_secret=_SECRET)) as harness:
        response = await harness.embed(_mint())

    assert response.model_version == embedding_stubs.stub_config().model_version
    assert "@" in response.model_version
    # The request carries NO model version: nothing could have been echoed.
    assert not hasattr(search_pb2.EmbedQueryRequest(), "model_version")


@pytest.mark.asyncio
async def test_embedding_service_never_writes_the_bearer(
    caplog: pytest.LogCaptureFixture,
    capsys: pytest.CaptureFixture[str],
) -> None:
    """AC10: the bearer is never written anywhere (the re-anchored guard).

    The static guard covers every `print` / `logger.<level>` call in the
    module, so a bearer written from a path the runtime test does not
    reach is caught too; the runtime half proves it on the denial path.
    """
    source_file = inspect.getsourcefile(EmbeddingServicer)
    assert source_file is not None
    source = Path(source_file).read_text(encoding="utf-8")
    tree = ast.parse(source)

    offenders: list[str] = []
    for node in ast.walk(tree):
        if not isinstance(node, ast.Call):
            continue
        func = node.func
        is_print = isinstance(func, ast.Name) and func.id == "print"
        is_logger = (
            isinstance(func, ast.Attribute)
            and func.attr
            in {"debug", "info", "warning", "warn", "error", "critical", "exception", "log"}
            and isinstance(func.value, ast.Name)
            and func.value.id in {"logger", "logging", "log"}
        )
        if not (is_print or is_logger):
            continue
        segment = ast.get_source_segment(source, node) or ""
        lowered = segment.lower()
        if any(word in lowered for word in _CREDENTIAL_WORDS):
            offenders.append(f"line {node.lineno}: {segment!r}")

    assert not offenders, (
        f"credential-bearing stdout/stderr writes in {source_file}: {offenders}"
    )

    caplog.set_level(logging.INFO, logger="src.embedding_servicer")
    secret_token = "eyJhbGciOiJIUzI1NiJ9.fake-bearer-value.must-never-be-logged"
    async with _Harness(EmbeddingServicerConfig(jwt_secret=_SECRET)) as harness:
        with pytest.raises(grpc.RpcError):
            await harness.embed(secret_token)

    captured = capsys.readouterr()
    assert secret_token not in captured.out
    assert secret_token not in captured.err
    for record in caplog.records:
        assert secret_token not in record.getMessage()
        assert secret_token not in repr(record.__dict__)
