# Embedding Service (TKT-106l)
"""OpenAI-compatible `/v1/embeddings` backed by a separately-launched serve process.

Architecture (ADR-018 D6, ADR-019 D1, TKT-106l decision log 2026-10-10):

    caller ──HTTP──▶ apps/ai ──HTTP──▶ the serve process (owns the weights)
                    (this module)       (launched separately, e.g. by
                                        apps/ai/scripts/serve-embeddings.sh)

This module holds NO inference engine on the production path. `apps/ai` is an
HTTP *client* of the serve process: it forwards the request to
`POST {EMBEDDING_BASE_URL}/v1/embeddings` and re-shapes the upstream envelope
into the OpenAI shape plus one addition — every datum carries the
`model_version` stamp `bge-base-en-v1.5@<hf-commit-sha>` that the parent
TKT-106 storage-ingest handoff keys its staleness flag on.

Hosting the engine inside this process is deliberately not done on the
production path: the parent's own acceptance wording is "`vllm serve` with the
selected embedding model", and the weights then keep their own deployment,
restart and scaling lifecycle instead of being coupled to the app's.

The one exception is development-only and explicitly selected (TKT-288): with
`EMBEDDING_BACKEND=fastembed` the pinned model is hosted IN-PROCESS by
`src/embedding_fastembed.py`, so a developer needs no separately-launched
`vllm serve` process at all. The default backend stays the vLLM HTTP client
described above, the fastembed path is reachable only through that one
environment variable, and no production manifest, image or deployment
references it.

One config surface (AC9): every knob lives in `EmbeddingConfig` and is
env-overridable under the `EMBEDDING_` prefix. The `VLLM_` prefix is deliberately
avoided — that is the serve process's own env namespace, and sharing it would
let one process silently read the other's settings.

GPU posture: the PRODUCTION path keeps its CPU posture (settled ruling, decision
log 2026-10-10) — the pinned model is ~1.2 GB of weights, and embedding runs at
provider registration/update time, never on the query path, which reads stored
vectors (ADR-019 D3). The DEV-ONLY fastembed backend is the one exception: it
runs ONNX Runtime in-process, and `EMBEDDING_FASTEMBED_CUDA` (default `auto`)
selects a CUDA device when the runtime offers one and a device is usable.

No database is touched anywhere in this module (AC10): the parent TKT-106 owns the
storage-ingest writer, and this lane's contract ends at `(vector, model_version)`.
"""

import abc
import logging
import os
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any, Final, Literal
from urllib.parse import urlsplit

import httpx
from fastapi import APIRouter, Request
from fastapi.responses import JSONResponse
from pydantic import BaseModel, ConfigDict, Field, ValidationError, field_validator

logger = logging.getLogger(__name__)

# ---------------------------------------------------------------------------
# The one model pin (ADR-019 D1, accepted). Occurs exactly once in apps/ai/src.
# ---------------------------------------------------------------------------

EMBEDDING_MODEL_ID: Final[str] = "BAAI/bge-base-en-v1.5"

#: Output dimensionality of the pinned model (ADR-019 D1: 768-dim float32).
EMBEDDING_VECTOR_DIM: Final[int] = 768

#: Stamp used until the deployment records the resolved HF commit revision.
UNRESOLVED_REVISION: Final[str] = "unknown"

#: Fallback upstream address. `localhost` only — never a cluster service name
#: (house rule: no hardcoded service names in code defaults).
DEFAULT_EMBEDDING_BASE_URL: Final[str] = "http://localhost:8000"

DEFAULT_SERVE_PORT: Final[int] = 8000

# Closed-vocabulary load-state reasons. These are the only strings that reach a
# probe response body, so an operator never sees a traced exception.
_REASON_NOT_PROBED: Final[str] = "not-probed"
_REASON_STOPPED: Final[str] = "service-stopped"
_REASON_UPSTREAM_UNREACHABLE: Final[str] = "upstream-unreachable"
_REASON_UPSTREAM_UNHEALTHY: Final[str] = "upstream-unhealthy"
_REASON_MODEL_NOT_SERVED: Final[str] = "model-not-served"
_REASON_CONFIG_ERROR: Final[str] = "config-error"
_REASON_READY: Final[str] = "ready"
# The fastembed backend's own reasons (TKT-288): the engine cannot be built at
# all, and the engine is still being built in the background.
_REASON_ENGINE_UNAVAILABLE: Final[str] = "engine-unavailable"
_REASON_LOADING: Final[str] = "loading"

#: The backend selectors `EMBEDDING_BACKEND` accepts (TKT-288). `vllm` is the
#: production HTTP client; `fastembed` is the dev-only in-process engine.
EmbeddingBackendName = Literal["vllm", "fastembed"]

_EMBEDDING_BACKENDS: Final[dict[str, EmbeddingBackendName]] = {
    "vllm": "vllm",
    "fastembed": "fastembed",
}

#: The CUDA selections `EMBEDDING_FASTEMBED_CUDA` accepts (TKT-288). `auto` is
#: fastembed's own default — CUDA when the installed ONNX Runtime offers the
#: CUDA execution provider and a device is usable, the CPU otherwise; `true`
#: requires CUDA; `false` never uses it.
EmbeddingCudaName = Literal["auto", "true", "false"]

_EMBEDDING_CUDA_SELECTIONS: Final[dict[str, EmbeddingCudaName]] = {
    "auto": "auto",
    "true": "true",
    "false": "false",
}

#: The boolean vocabularies `_bool_env` accepts, matched case-insensitively
#: after the value is trimmed.
_TRUTHY_ENV_VALUES: Final[frozenset[str]] = frozenset({"1", "true", "yes", "on"})
_FALSY_ENV_VALUES: Final[frozenset[str]] = frozenset({"0", "false", "no", "off"})


# ---------------------------------------------------------------------------
# Config surface
# ---------------------------------------------------------------------------


def _int_env(
    env: Mapping[str, str], key: str, fallback: int, minimum: int
) -> int:
    """Read an int knob, repairing (with a log) anything unusable."""
    raw = env.get(key)
    if raw is None or not raw.strip():
        return fallback
    try:
        value = int(raw.strip())
    except ValueError:
        logger.warning("embedding config: %s=%r is not an integer; using %d", key, raw, fallback)
        return fallback
    if value < minimum:
        logger.warning(
            "embedding config: %s=%d is below the minimum %d; using %d",
            key,
            value,
            minimum,
            fallback,
        )
        return fallback
    return value


def _float_env(
    env: Mapping[str, str], key: str, fallback: float, minimum: float
) -> float:
    """Read a float knob, repairing (with a log) anything unusable."""
    raw = env.get(key)
    if raw is None or not raw.strip():
        return fallback
    try:
        value = float(raw.strip())
    except ValueError:
        logger.warning("embedding config: %s=%r is not a number; using %s", key, raw, fallback)
        return fallback
    if value < minimum:
        logger.warning(
            "embedding config: %s=%s is below the minimum %s; using %s",
            key,
            value,
            minimum,
            fallback,
        )
        return fallback
    return value


def _str_env(env: Mapping[str, str], key: str, fallback: str) -> str:
    """Read a string knob; a blank value is treated as unset."""
    raw = env.get(key)
    if raw is None:
        return fallback
    return raw.strip() or fallback


def _optional_str_env(env: Mapping[str, str], key: str) -> str | None:
    """Read an optional string knob; unset and blank both mean "not set"."""
    raw = env.get(key)
    if raw is None:
        return None
    return raw.strip() or None


def _optional_int_env(env: Mapping[str, str], key: str, minimum: int) -> int | None:
    """Read an optional int knob; `None` means "let the engine decide"."""
    raw = env.get(key)
    if raw is None or not raw.strip():
        return None
    try:
        value = int(raw.strip())
    except ValueError:
        logger.warning("embedding config: %s=%r is not an integer; ignoring it", key, raw)
        return None
    if value < minimum:
        logger.warning(
            "embedding config: %s=%d is below the minimum %d; ignoring it",
            key,
            value,
            minimum,
        )
        return None
    return value


def _bool_env(env: Mapping[str, str], key: str, fallback: bool) -> bool:
    """Read a boolean knob, repairing (with a log) anything unusable.

    The truthy vocabulary is `1`/`true`/`yes`/`on` and the falsy one is
    `0`/`false`/`no`/`off`, both matched case-insensitively after the value is
    trimmed. Anything else falls back to `fallback` with a warning.
    """
    raw = env.get(key)
    if raw is None or not raw.strip():
        return fallback
    value = raw.strip().lower()
    if value in _TRUTHY_ENV_VALUES:
        return True
    if value in _FALSY_ENV_VALUES:
        return False
    logger.warning("embedding config: %s=%r is not a boolean; using %s", key, raw, fallback)
    return fallback


def _backend_env(
    env: Mapping[str, str], key: str, fallback: EmbeddingBackendName
) -> EmbeddingBackendName:
    """Read the backend selector; an unrecognised value is repaired to `fallback`.

    The value is trimmed and matched case-insensitively, exactly like the
    other knobs here.
    """
    raw = env.get(key)
    if raw is None:
        return fallback
    value = raw.strip().lower()
    if not value:
        return fallback
    selected = _EMBEDDING_BACKENDS.get(value)
    if selected is None:
        logger.warning(
            "embedding config: %s=%r is not a known backend; using %r",
            key,
            raw,
            fallback,
        )
        return fallback
    return selected


def _cuda_env(
    env: Mapping[str, str], key: str, fallback: EmbeddingCudaName
) -> EmbeddingCudaName:
    """Read the CUDA selection; an unrecognised value is repaired to `fallback`.

    The value is trimmed and matched case-insensitively, exactly like the other
    knobs here. The mapping onto fastembed's own `Device` enum lives in
    `embedding_fastembed.py` — this module stays importable without fastembed
    installed, so it holds the STRING and nothing more.
    """
    raw = env.get(key)
    if raw is None:
        return fallback
    value = raw.strip().lower()
    if not value:
        return fallback
    selected = _EMBEDDING_CUDA_SELECTIONS.get(value)
    if selected is None:
        logger.warning(
            "embedding config: %s=%r is not a known CUDA selection; using %r",
            key,
            raw,
            fallback,
        )
        return fallback
    return selected


@dataclass(frozen=True)
class EmbeddingConfig:
    """The one env-overridable config surface for the embedding path (AC9).

    Every field is either the ADR-019 D1 model pin (not env-overridable on
    purpose: the pin is a decision, not a deployment choice) or a resource knob
    with an asserted default. `serve_args()` derives the serve command from the
    same object, so the client-side gate and the serve-side sizing cannot drift
    apart.
    """

    vllm_base_url: str = DEFAULT_EMBEDDING_BASE_URL
    model_id: str = EMBEDDING_MODEL_ID
    model_revision: str = UNRESOLVED_REVISION
    # Serve-side resource knobs (CPU-path defaults, see module docstring).
    max_model_len: int = 512
    max_num_seqs: int = 8
    max_num_batched_tokens: int = 8192
    dtype: str = "auto"
    # App-side client knobs.
    client_pool_size: int = 8
    request_timeout_seconds: float = 30.0
    probe_timeout_seconds: float = 5.0
    max_inputs_per_request: int = 32
    max_input_chars: int = 8192
    # Backend selector (TKT-288). `vllm` (the default) is the production HTTP
    # client of the separately-launched serve process; `fastembed` is the
    # dev-only in-process engine.
    backend: EmbeddingBackendName = "vllm"
    # fastembed-only knobs (TKT-288). `None` means "fastembed's own default".
    fastembed_threads: int | None = None
    fastembed_batch_size: int = 256
    fastembed_cache_dir: str | None = None
    fastembed_local_files_only: bool = False
    # The CUDA selection (TKT-288). `auto` — the default — uses CUDA when the
    # installed ONNX Runtime offers the CUDA execution provider and a device is
    # usable; `true` requires it; `false` never uses it. This field holds the
    # STRING: the mapping onto fastembed's own `Device` enum lives in
    # `embedding_fastembed.py`, the only module that may import fastembed.
    fastembed_cuda: EmbeddingCudaName = "auto"

    @classmethod
    def from_env(cls, environ: Mapping[str, str] | None = None) -> "EmbeddingConfig":
        """Build the surface from the environment.

        `environ` is an injection point, not a convenience: tests pass an empty
        mapping so an ambient `.env` cannot decide what "the default" means.
        """
        env: Mapping[str, str] = os.environ if environ is None else environ
        max_model_len = _int_env(env, "EMBEDDING_MAX_MODEL_LEN", 512, minimum=1)
        max_num_batched_tokens = _int_env(
            env, "EMBEDDING_MAX_NUM_BATCHED_TOKENS", 8192, minimum=1
        )
        if max_num_batched_tokens < max_model_len:
            # vLLM will not schedule a sequence longer than the batch budget,
            # so an inconsistent pair would silently truncate every input.
            logger.warning(
                "embedding config: EMBEDDING_MAX_NUM_BATCHED_TOKENS=%d is below "
                "EMBEDDING_MAX_MODEL_LEN=%d; raising the batch budget to match",
                max_num_batched_tokens,
                max_model_len,
            )
            max_num_batched_tokens = max_model_len
        return cls(
            vllm_base_url=_str_env(
                env, "EMBEDDING_BASE_URL", DEFAULT_EMBEDDING_BASE_URL
            ).rstrip("/"),
            model_revision=_str_env(env, "EMBEDDING_MODEL_REVISION", UNRESOLVED_REVISION),
            max_model_len=max_model_len,
            max_num_seqs=_int_env(env, "EMBEDDING_MAX_NUM_SEQS", 8, minimum=1),
            max_num_batched_tokens=max_num_batched_tokens,
            dtype=_str_env(env, "EMBEDDING_DTYPE", "auto"),
            client_pool_size=_int_env(env, "EMBEDDING_CLIENT_POOL_SIZE", 8, minimum=1),
            request_timeout_seconds=_float_env(
                env, "EMBEDDING_REQUEST_TIMEOUT_SECONDS", 30.0, minimum=0.1
            ),
            probe_timeout_seconds=_float_env(
                env, "EMBEDDING_PROBE_TIMEOUT_SECONDS", 5.0, minimum=0.1
            ),
            max_inputs_per_request=_int_env(
                env, "EMBEDDING_MAX_INPUTS_PER_REQUEST", 32, minimum=1
            ),
            max_input_chars=_int_env(env, "EMBEDDING_MAX_INPUT_CHARS", 8192, minimum=1),
            backend=_backend_env(env, "EMBEDDING_BACKEND", "vllm"),
            fastembed_threads=_optional_int_env(
                env, "EMBEDDING_FASTEMBED_THREADS", minimum=1
            ),
            fastembed_batch_size=_int_env(
                env, "EMBEDDING_FASTEMBED_BATCH_SIZE", 256, minimum=1
            ),
            fastembed_cache_dir=_optional_str_env(env, "EMBEDDING_FASTEMBED_CACHE_DIR"),
            fastembed_local_files_only=_bool_env(
                env, "EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY", False
            ),
            fastembed_cuda=_cuda_env(env, "EMBEDDING_FASTEMBED_CUDA", "auto"),
        )

    @property
    def model_name(self) -> str:
        """The pin without its org namespace — the stored-vector key prefix."""
        return self.model_id.rsplit("/", 1)[-1]

    @property
    def model_version(self) -> str:
        """`bge-base-en-v1.5@<hf-commit-sha>` — the per-vector staleness key."""
        return f"{self.model_name}@{self.model_revision}"

    @property
    def serve_port(self) -> int:
        """Port the serve process listens on, derived from the client URL."""
        try:
            return urlsplit(self.vllm_base_url).port or DEFAULT_SERVE_PORT
        except ValueError:
            return DEFAULT_SERVE_PORT

    def serve_args(self) -> list[str]:
        """The argv (after `serve`) that reproduces this surface.

        Derived rather than hand-written in a manifest so a knob changed for the
        app side is changed for the serve side in the same breath.
        """
        return [
            "--model",
            self.model_id,
            "--served-model-name",
            self.model_id,
            "--task",
            "embed",
            "--dtype",
            self.dtype,
            "--max-model-len",
            str(self.max_model_len),
            "--max-num-seqs",
            str(self.max_num_seqs),
            "--max-num-batched-tokens",
            str(self.max_num_batched_tokens),
            "--port",
            str(self.serve_port),
        ]


# ---------------------------------------------------------------------------
# Wire contracts (the upstream is untrusted input: validate before use)
# ---------------------------------------------------------------------------


class EmbeddingRequest(BaseModel):
    """OpenAI-compatible request body. Float vectors only (boundary contract)."""

    model_config = ConfigDict(extra="forbid")

    model: str | None = Field(
        default=None, description="Ignored: the service serves the pinned model."
    )
    input: str | list[str]
    encoding_format: Literal["float"] = "float"
    user: str | None = None

    @field_validator("input")
    @classmethod
    def _check_input(cls, value: str | list[str]) -> str | list[str]:
        """Reject blank and empty inputs rather than ask the engine for a vec."""
        if isinstance(value, str):
            if not value.strip():
                raise ValueError("input must not be blank")
            return value
        if not value:
            raise ValueError("input list must not be empty")
        for item in value:
            if not item.strip():
                raise ValueError("input items must not be blank")
        return value


class EmbeddingDatum(BaseModel):
    """One embedding, stamped with the model_version that produced it."""

    object: Literal["embedding"] = "embedding"
    index: int
    embedding: list[float]
    model_version: str


class EmbeddingUsage(BaseModel):
    prompt_tokens: int
    total_tokens: int


class EmbeddingResponse(BaseModel):
    """The OpenAI-shaped envelope served to callers."""

    object: Literal["list"] = "list"
    data: list[EmbeddingDatum]
    model: str
    usage: EmbeddingUsage


class _UpstreamDatum(BaseModel):
    index: int
    object: str
    embedding: list[float]


class _UpstreamUsage(BaseModel):
    prompt_tokens: int = 0
    total_tokens: int = 0


class _UpstreamResponse(BaseModel):
    object: str
    data: list[_UpstreamDatum]
    model: str
    usage: _UpstreamUsage


# ---------------------------------------------------------------------------
# Structured errors (4xx for the caller's fault, 5xx for the upstream's)
# ---------------------------------------------------------------------------


class EmbeddingServiceError(Exception):
    """A failure that maps onto a structured response, never a traceback."""

    status_code: int = 500
    error_type: str = "internal_error"
    code: str = "embedding_error"

    def __init__(self, message: str) -> None:
        super().__init__(message)
        self.message = message


class ModelNotReadyError(EmbeddingServiceError):
    """The pinned model is not loaded on the far side of the client."""

    status_code = 503
    error_type = "service_unavailable"
    code = "model_not_ready"


class UpstreamUnavailableError(EmbeddingServiceError):
    """The serve process could not be reached or answered with a transport error."""

    status_code = 503
    error_type = "service_unavailable"
    code = "upstream_unavailable"


class UpstreamRejectedError(EmbeddingServiceError):
    """The serve process answered with a non-2xx status."""

    status_code = 502
    error_type = "upstream_error"
    code = "upstream_error"

    def __init__(self, message: str, status_code: int = 502) -> None:
        super().__init__(message)
        # A client-side rejection stays a 4xx at this boundary; anything else
        # is the upstream's fault and must not masquerade as ours.
        self.status_code = status_code if 400 <= status_code < 500 else 502


class UpstreamContractError(EmbeddingServiceError):
    """The serve process answered with something that is not its own contract."""

    status_code = 502
    error_type = "upstream_error"
    code = "upstream_contract_violation"


# ---------------------------------------------------------------------------
# Model load state
# ---------------------------------------------------------------------------


@dataclass(frozen=True)
class ModelLoadState:
    """Immutable snapshot of what `/healthz` and `/readyz` report."""

    ready: bool
    reason: str
    model_id: str
    model_version: str


# ---------------------------------------------------------------------------
# The shared seam (TKT-288)
# ---------------------------------------------------------------------------


class EmbeddingBackend(abc.ABC):
    """The seam both embedding backends satisfy (TKT-288).

    The vLLM HTTP client (`EmbeddingService`) and the dev-only in-process
    fastembed backend (`FastEmbedService`) both satisfy these seven members,
    so one route, one gRPC servicer and one composition root can serve
    either. `refresh()` is deliberately NOT part of the seam: the vLLM path's
    `refresh()` performs two HTTP probes against the upstream, and the
    fastembed path's is a local state check — the two are not the same
    operation, so neither is imposed on the other.
    """

    @property
    @abc.abstractmethod
    def config(self) -> EmbeddingConfig: ...

    @property
    @abc.abstractmethod
    def model_version(self) -> str: ...

    @property
    @abc.abstractmethod
    def is_ready(self) -> bool: ...

    @abc.abstractmethod
    def load_state(self) -> ModelLoadState: ...

    @abc.abstractmethod
    async def start(self) -> ModelLoadState: ...

    @abc.abstractmethod
    async def stop(self) -> None: ...

    @abc.abstractmethod
    async def embed(self, inputs: Sequence[str]) -> EmbeddingResponse: ...


# ---------------------------------------------------------------------------
# Client
# ---------------------------------------------------------------------------


class EmbeddingService(EmbeddingBackend):
    """HTTP client of the separately-launched embedding serve process.

    Not a server for the model: it opens a pooled client, probes the upstream,
    forwards one request per call and re-shapes the answer. `transport` exists
    so tests can substitute an in-process stub without a socket.
    """

    def __init__(
        self,
        config: EmbeddingConfig | None = None,
        transport: httpx.AsyncBaseTransport | None = None,
    ) -> None:
        self._config = config if config is not None else EmbeddingConfig.from_env()
        self._transport = transport
        self._client: httpx.AsyncClient | None = None
        self._reason: str = _REASON_NOT_PROBED

    @property
    def config(self) -> EmbeddingConfig:
        return self._config

    @property
    def model_version(self) -> str:
        return self._config.model_version

    @property
    def is_ready(self) -> bool:
        return self._reason == _REASON_READY

    def load_state(self) -> ModelLoadState:
        """Snapshot for the health endpoints."""
        return ModelLoadState(
            ready=self.is_ready,
            reason=self._reason,
            model_id=self._config.model_id,
            model_version=self._config.model_version,
        )

    def _open_client(self) -> httpx.AsyncClient:
        return httpx.AsyncClient(
            base_url=self._config.vllm_base_url,
            timeout=httpx.Timeout(self._config.request_timeout_seconds),
            limits=httpx.Limits(
                max_connections=self._config.client_pool_size,
                max_keepalive_connections=self._config.client_pool_size,
            ),
            transport=self._transport,
        )

    async def start(self) -> ModelLoadState:
        """Open the client and record the upstream's load state."""
        self._client = self._open_client()
        return await self.refresh()

    async def stop(self) -> None:
        """Close the client; the app must never go on claiming to be ready."""
        client, self._client = self._client, None
        self._reason = _REASON_STOPPED
        if client is not None:
            await client.aclose()

    async def refresh(self) -> ModelLoadState:
        """Probe the serve process and record the model's load state.

        Two probes, both cheap and both offline-safe:

        * `/health` — the serve process answers 200 only once its engine reports
          healthy, so this is a genuine load probe rather than a TCP check.
        * `/v1/models` — the served IDs must contain the pinned model, which is
          what stops a re-tagged deployment from serving vectors in the wrong
          space (ADR-019's model-upgrade risk).
        """
        try:
            if self._client is None:
                self._client = self._open_client()
        except (httpx.HTTPError, httpx.InvalidURL, ValueError) as exc:
            logger.warning("embedding: unusable upstream base URL: %s", exc)
            self._reason = _REASON_CONFIG_ERROR
            return self.load_state()

        client = self._client
        if client is None:  # pragma: no cover - assigned immediately above
            self._reason = _REASON_NOT_PROBED
            return self.load_state()

        health_reason = await self._probe_health(client)
        if health_reason is not None:
            self._reason = health_reason
            return self.load_state()

        models_reason = await self._probe_models(client)
        self._reason = models_reason if models_reason is not None else _REASON_READY
        return self.load_state()

    async def _probe_health(self, client: httpx.AsyncClient) -> str | None:
        """None when healthy, otherwise the reason to report."""
        try:
            response = await client.get("/health", timeout=self._config.probe_timeout_seconds)
        except httpx.HTTPError as exc:
            logger.warning("embedding: upstream /health unreachable: %s", exc)
            return _REASON_UPSTREAM_UNREACHABLE
        if response.status_code != 200:
            logger.warning("embedding: upstream /health returned %s", response.status_code)
            return _REASON_UPSTREAM_UNHEALTHY
        return None

    async def _probe_models(self, client: httpx.AsyncClient) -> str | None:
        """None when the pinned model is served, otherwise the reason."""
        try:
            response = await client.get(
                "/v1/models", timeout=self._config.probe_timeout_seconds
            )
            payload: Any = response.json()
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("embedding: upstream /v1/models unreadable: %s", exc)
            return _REASON_UPSTREAM_UNREACHABLE
        if response.status_code != 200:
            logger.warning("embedding: upstream /v1/models returned %s", response.status_code)
            return _REASON_UPSTREAM_UNREACHABLE
        if not isinstance(payload, dict):
            return _REASON_MODEL_NOT_SERVED
        raw_data: Any = payload.get("data")
        served: list[str] = []
        if isinstance(raw_data, list):
            served = [
                str(item.get("id"))
                for item in raw_data
                if isinstance(item, dict) and item.get("id")
            ]
        if self._config.model_id not in served:
            logger.warning(
                "embedding: upstream serves %r, the pin is %r",
                served,
                self._config.model_id,
            )
            return _REASON_MODEL_NOT_SERVED
        return None

    async def embed(self, inputs: Sequence[str]) -> EmbeddingResponse:
        """Forward the batch and return the stamped envelope."""
        if not self.is_ready:
            raise ModelNotReadyError(f"embedding model is not loaded ({self._reason})")
        client = self._client
        if client is None:
            self._reason = _REASON_NOT_PROBED
            raise ModelNotReadyError("embedding client is not started")

        body: dict[str, Any] = {
            "model": self._config.model_id,
            "input": list(inputs),
            "encoding_format": "float",
        }
        try:
            response = await client.post("/v1/embeddings", json=body)
        except httpx.HTTPError as exc:
            logger.warning("embedding: upstream /v1/embeddings unreachable: %s", exc)
            raise UpstreamUnavailableError(
                "upstream embedding request could not be completed"
            ) from exc

        if response.status_code != 200:
            logger.warning(
                "embedding: upstream returned HTTP %s: %.200s",
                response.status_code,
                response.text,
            )
            raise UpstreamRejectedError(
                f"upstream embedding request returned HTTP {response.status_code}",
                status_code=response.status_code,
            )

        try:
            upstream = _UpstreamResponse.model_validate(response.json())
        except ValidationError as exc:
            logger.warning("embedding: upstream envelope failed validation: %s", exc)
            raise UpstreamContractError(
                "upstream embedding response did not match its own contract"
            ) from exc

        if not upstream.data:
            raise UpstreamContractError("upstream embedding response carried no data")

        data: list[EmbeddingDatum] = []
        for datum in upstream.data:
            if len(datum.embedding) != EMBEDDING_VECTOR_DIM:
                # Storing a vector of the wrong width would poison every future
                # comparison, so the batch is refused instead of truncated.
                raise UpstreamContractError(
                    f"upstream datum {datum.index} returned {len(datum.embedding)} "
                    f"dimensions, expected {EMBEDDING_VECTOR_DIM}"
                )
            data.append(
                EmbeddingDatum(
                    index=datum.index,
                    embedding=datum.embedding,
                    model_version=self._config.model_version,
                )
            )
        return EmbeddingResponse(
            data=data,
            model=self._config.model_id,
            usage=EmbeddingUsage(
                prompt_tokens=upstream.usage.prompt_tokens,
                total_tokens=upstream.usage.total_tokens,
            ),
        )


# ---------------------------------------------------------------------------
# Route
# ---------------------------------------------------------------------------

router = APIRouter(prefix="/v1", tags=["embeddings"])


def service_from(request: Request) -> EmbeddingBackend | None:
    """Resolve the service the app composed, if it composed one."""
    candidate: Any = getattr(request.app.state, "embedding_service", None)
    return candidate if isinstance(candidate, EmbeddingBackend) else None


def _error(status_code: int, code: str, error_type: str, message: str) -> JSONResponse:
    return JSONResponse(
        status_code=status_code,
        content={"error": {"message": message, "type": error_type, "code": code}},
    )


def _as_inputs(value: str | list[str]) -> list[str]:
    return [value] if isinstance(value, str) else list(value)


@router.post("/embeddings")
async def create_embeddings(payload: EmbeddingRequest, request: Request) -> JSONResponse:
    """Embed one string or a batch of them, OpenAI-style.

    Validation, then forwarding, then re-shaping — the handler itself does no
    work, so the interesting behaviour stays unit-testable without HTTP.
    """
    service = service_from(request)
    if service is None:
        return _error(
            503, ModelNotReadyError.code, ModelNotReadyError.error_type, "model not loaded"
        )

    config = service.config
    inputs = _as_inputs(payload.input)
    if len(inputs) > config.max_inputs_per_request:
        return _error(
            400,
            "too_many_inputs",
            "invalid_request_error",
            f"at most {config.max_inputs_per_request} inputs per request, got {len(inputs)}",
        )
    for index, text in enumerate(inputs):
        if len(text) > config.max_input_chars:
            return _error(
                400,
                "input_too_long",
                "invalid_request_error",
                f"input at index {index} is {len(text)} characters, "
                f"the limit is {config.max_input_chars}",
            )

    try:
        result = await service.embed(inputs)
    except EmbeddingServiceError as exc:
        logger.warning("embedding: request rejected with %s: %s", exc.code, exc.message)
        return _error(exc.status_code, exc.code, exc.error_type, exc.message)

    return JSONResponse(content=result.model_dump())


# ---------------------------------------------------------------------------
# CLI: print the derived serve command (the pin stays in exactly one place)
# ---------------------------------------------------------------------------


def _print_serve_command() -> int:
    for arg in EmbeddingConfig.from_env().serve_args():
        print(arg)
    return 0


if __name__ == "__main__":  # pragma: no cover - exercised by the shell script
    import sys

    from dotenv import load_dotenv

    load_dotenv()

    args = sys.argv[1:]
    if args and args[0] in {"--print-serve-command", "print-serve-command"}:
        raise SystemExit(_print_serve_command())
    print(
        "usage: python -m src.embedding_service --print-serve-command",
        file=sys.stderr,
    )
    raise SystemExit(2)
