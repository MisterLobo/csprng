# Bearer-token disclosure regression test (TKT-106u residual)
"""Regression guard: P's SemanticRetrieval proxy must never write the
caller's bearer JWT to stdout.

TKT-106s landed `print(f"token: {bearer_token}")` in the Search leg of
`apps/ai/src/semantic_retrieval_proxy.py`. Every proxied request wrote a
live session bearer into the process's stdout — i.e. into container logs.
The TKT-106u security sign-off recorded the line as the C6-row residual;
the line is gone and this test is what keeps it gone.

The guard is deliberately narrow: it asserts that the *forwarding* path
(which legitimately holds the bearer in memory, to hand it to Core) never
*emits* it. Forwarding is unchanged and is asserted too, so a future
"fix" that deletes the forwarding instead of the log fails here.
"""

import ast
import inspect
import os
import sys
from pathlib import Path

import grpc  # type: ignore[import-untyped]
import pytest

# Ensure src is on path for imports (mirrors tests/test_ai_server.py).
sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

from csprng.search.v1 import search_pb2  # type: ignore[import-not-found]

from src.semantic_retrieval_proxy import SemanticRetrievalProxy

# A fake-but-clearly-fake bearer. If this string ever shows up in stdout,
# a real bearer would show up the same way.
_SECRET_TOKEN = "eyJhbGciOiJSUzI1NiJ9.fake-bearer-value.must-never-be-logged"

# Words that mark a value as credential-bearing. Used by the static guard
# below to catch a stdout write of a bearer even on a path the runtime
# tests do not drive.
_CREDENTIAL_WORDS = (
    "token",
    "bearer",
    "authorization",
    "jwt",
    "secret",
    "password",
    "credential",
)


class _Aborted(Exception):
    """Raised by the fake context to mimic grpc's abort semantics."""


class _FakeRpcError(grpc.RpcError):  # type: ignore[misc]
    """A grpc.RpcError carrying a code and details, like the aio variant."""

    def __init__(self, code: grpc.StatusCode, details: str) -> None:
        super().__init__(details)
        self._code = code
        self._details = details

    def code(self) -> grpc.StatusCode:
        return self._code

    def details(self) -> str:
        return self._details


class _RecordingStub:
    """Stand-in for the Core stub — records the metadata P forwarded."""

    def __init__(self) -> None:
        self.calls: list[tuple[object, float | None, object]] = []

    async def Search(
        self,
        request: search_pb2.SearchRequest,
        timeout: float | None = None,
        metadata: object = None,
    ) -> search_pb2.SearchResponse:
        self.calls.append((request, timeout, metadata))
        return search_pb2.SearchResponse()


class _RaisingStub:
    """Stand-in for the Core stub when the upstream call fails."""

    def __init__(self, error: grpc.RpcError) -> None:
        self._error = error

    async def Search(
        self,
        request: search_pb2.SearchRequest,
        timeout: float | None = None,
        metadata: object = None,
    ) -> search_pb2.SearchResponse:
        raise self._error


class _FakeContext:
    """Minimal ServicerContext: yields invocation metadata, records aborts."""

    def __init__(self, metadata: tuple[tuple[str, str], ...]) -> None:
        self._metadata = metadata
        self.aborted: tuple[grpc.StatusCode, str] | None = None

    def invocation_metadata(self) -> tuple[tuple[str, str], ...]:
        return self._metadata

    async def abort(self, code: grpc.StatusCode, details: str) -> None:
        self.aborted = (code, details)
        raise _Aborted(details)


def _search_request() -> search_pb2.SearchRequest:
    """A minimal, PII-free SearchRequest."""
    request = search_pb2.SearchRequest(top_n=5)
    request.envelope.service_type = "tutoring"
    request.model_version = "test"
    return request


@pytest.mark.asyncio
async def test_search_does_not_write_bearer_token_to_stdout(
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    """The bearer extracted for forwarding must never reach stdout.

    This is the direct regression: with `print(f"token: {bearer_token}")`
    in place, the caller's live session JWT landed in the container log on
    every request.
    """
    proxy = SemanticRetrievalProxy(target="localhost:1")
    stub = _RecordingStub()
    monkeypatch.setattr(proxy, "_stub", stub)

    context = _FakeContext((("authorization", f"Bearer {_SECRET_TOKEN}"),))
    await proxy.Search(_search_request(), context)

    captured = capsys.readouterr()
    assert _SECRET_TOKEN not in captured.out, (
        "the caller's bearer JWT was written to stdout"
    )
    assert _SECRET_TOKEN not in captured.err, (
        "the caller's bearer JWT was written to stderr"
    )
    assert captured.out == "", (
        f"the proxy's Search leg wrote to stdout: {captured.out!r}"
    )

    # The token is still FORWARDED to Core — only the log was removed.
    # A "fix" that dropped the forwarding instead of the print fails here.
    assert len(stub.calls) == 1
    assert stub.calls[0][2] == (("authorization", f"Bearer {_SECRET_TOKEN}"),)


@pytest.mark.asyncio
async def test_search_failure_path_does_not_write_bearer_token_to_stdout(
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    """The failure path must not echo the bearer either.

    The upstream error is surfaced through the abort message; nothing about
    the bearer may be written to stdout on that path either.
    """
    proxy = SemanticRetrievalProxy(target="localhost:1")
    monkeypatch.setattr(
        proxy,
        "_stub",
        _RaisingStub(_FakeRpcError(grpc.StatusCode.UNAUTHENTICATED, "tenant context required")),
    )

    context = _FakeContext((("authorization", f"Bearer {_SECRET_TOKEN}"),))
    with pytest.raises(_Aborted):
        await proxy.Search(_search_request(), context)

    captured = capsys.readouterr()
    assert _SECRET_TOKEN not in captured.out, (
        "the caller's bearer JWT was written to stdout on the failure path"
    )
    assert _SECRET_TOKEN not in captured.err, (
        "the caller's bearer JWT was written to stderr on the failure path"
    )
    assert context.aborted is not None
    assert context.aborted[0] == grpc.StatusCode.UNAUTHENTICATED


def test_proxy_module_has_no_credential_bearing_stdout_write() -> None:
    """Static guard: no stdout write in the proxy may carry a credential.

    The runtime tests above only drive the paths they exercise; this one
    covers every `print` / `logger.<level>` call in the module, so a bearer
    written from a leg they do not reach is caught too.
    """
    source_file = inspect.getsourcefile(SemanticRetrievalProxy)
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
        "credential-bearing stdout/stderr writes in "
        f"{source_file}: {offenders}"
    )
