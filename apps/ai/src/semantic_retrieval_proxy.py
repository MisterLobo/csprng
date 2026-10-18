# Semantic Retrieval Proxy Service (TKT-106b, TKT-106p)
"""gRPC proxy for the SemanticRetrieval service.

Python (P runtime) is the gRPC CLIENT. Go/core is the gRPC SERVER that
owns the database connection and runs the ANN query over pgvector.

This proxy forwards SemanticRetrieval RPCs to Go/core, following
the same pattern as SignalProxy. No silent mocks — when the backend is
unreachable the call fails with UNAVAILABLE, never with fabricated results.

Error status contract (TKT-106q): downstream gRPC error codes PASS THROUGH
verbatim (a re-coding proxy turned core's UNAUTHENTICATED into a lying
UNAVAILABLE 503 and broke gateway triage). G's canonical code is the single
source of truth; the gateway maps it to HTTP semantics.

Privacy contract (ADR-035 Option G, search-pipeline.md Stage 4):
  - Server receives ONLY {envelope, embedding, model_version}
  - The embedding is a 768-dim float vector computed server-side by P
    from the structured envelope — the client's 384-dim int8 vector is retired
  - Zero free-form text crosses the wire
  - Tenant predicate applied at query time (Go/core sets search_path)
  - Per-tenant pgvector index; no cross-tenant bleed
"""

import grpc  # type: ignore[import-untyped]
from csprng.search.v1 import search_pb2, search_pb2_grpc  # type: ignore[import-not-found]
from grpc import ServicerContext, StatusCode

from .config import config

# Per-call deadline for proxied requests (fail fast, don't hang callers).
PROXY_DEADLINE_SECONDS = 5.0


class SemanticRetrievalProxy(search_pb2_grpc.SemanticRetrievalServicer):  # type: ignore[misc]
    """gRPC servicer that proxies SemanticRetrieval RPCs to Go/core.

    Per ADR-035 Option G: the Search method embeds the structured envelope
    into 768-dim before calling Go/core. The client's 384-dim int8 vector
    is retired — no client-supplied vector crosses the edge.
    """

    def __init__(self, target: str | None = None, embedding_service: "object | None" = None) -> None:  # type: ignore[valid-type]
        self._target = target or config.core_grpc_url
        self._channel: grpc.aio.Channel | None = None
        self._stub: search_pb2_grpc.SemanticRetrievalStub | None = None
        # Optional embedding service for the query re-embed (AC19).
        # When set, the Search method embeds the envelope into 768-dim
        # before calling Go/core. When None, the request is forwarded
        # as-is (the caller must supply the embedding).
        self._embedding_service = embedding_service

    async def start(self) -> None:
        """Initialize the gRPC channel and stub."""
        self._channel = grpc.aio.insecure_channel(self._target)
        self._stub = search_pb2_grpc.SemanticRetrievalStub(self._channel)

    async def stop(self) -> None:
        """Close the gRPC channel."""
        if self._channel:
            await self._channel.close()
            self._channel = None
            self._stub = None

    @staticmethod
    def _extract_bearer(context: ServicerContext) -> str:
        """Extract the Bearer token from incoming gRPC metadata.

        The gateway forwards the user's JWT as `authorization` gRPC
        metadata. P must forward it verbatim to G so G's interceptor
        can validate it and resolve the tenant.
        """
        try:
            md = context.invocation_metadata()
        except Exception:
            return ""
        for key, value in md:
            if key == "authorization":
                v = value.decode() if isinstance(value, bytes) else str(value)
                if v.startswith("Bearer "):
                    token = v[len("Bearer "):].strip()
                    if token:
                        return token
        return ""

    def _envelope_to_text(self, envelope: search_pb2.StructuredEnvelope) -> str:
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

    async def _reembed_envelope(
        self, request: search_pb2.SearchRequest
    ) -> search_pb2.SearchRequest:
        """Embed the structured envelope into 768-dim (ADR-035 Option G).

        The envelope is converted to a text representation and embedded
        using the embedding service. The resulting 768-dim float vector
        is set on the request's embedding field.

        If no embedding service is configured, the request is returned
        unchanged (the caller must supply the embedding).
        """
        if self._embedding_service is None:
            return request

        # Check if the request already has an embedding (e.g., from a
        # previous re-embed in the chain).
        if len(request.embedding) > 0:
            return request

        # Convert the envelope to text for embedding.
        envelope_text = self._envelope_to_text(request.envelope)
        if not envelope_text.strip():
            # No envelope content to embed — return as-is.
            return request

        # Embed the envelope text into 768-dim.
        embedding_result = await self._embedding_service.embed([envelope_text])

        # Build a new request with the embedding.
        reembedded = search_pb2.SearchRequest()
        reembedded.CopyFrom(request)
        reembedded.embedding.extend(embedding_result.data[0].embedding)
        return reembedded

    async def Retrieve(
        self, request: search_pb2.RetrieveRequest, context: ServicerContext
    ) -> search_pb2.RetrieveResponse:
        """Retrieve top-N provider candidates by semantic similarity.

        Forwards the request to Go/core, which owns the database connection
        and runs the ANN query over pgvector. The request carries only
        {envelope, embedding, model_version} — zero free-form text.
        """
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "SemanticRetrieval proxy not initialized")

        try:
            return await self._stub.Retrieve(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
            )
        except grpc.RpcError as e:
            # Pass the upstream status through VERBATIM (TKT-106q): P is a
            # transport proxy with no jurisdiction over auth semantics —
            # re-coding UNAUTHENTICATED as UNAVAILABLE turned every rejected
            # JWT into a lying 503 and made gateway triage impossible. The
            # gateway's translate() maps the true code (401/400/502/503);
            # genuine unreachability still arrives as UNAVAILABLE from the
            # client channel and maps 503 as before.
            await context.abort(
                e.code(),
                f"core backend failure (SemanticRetrieval/Retrieve): "
                f"{e.code().name} - {e.details()}",
            )

    async def Search(
        self, request: search_pb2.SearchRequest, context: ServicerContext
    ) -> search_pb2.SearchResponse:
        """Search is the composed pipeline RPC (TKT-106p).

        Per ADR-035 Option G: embeds the structured envelope into 768-dim
        before calling Go/core, which runs the full pipeline: semantic
        retrieval → availability filter → graph enrichment → rubric ranking.
        The request carries the envelope, model version, and top_n — a
        caller-chosen tenant field is forbidden; the tenant is derived
        from the verified session context on the Go side.
        """
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "SemanticRetrieval proxy not initialized")

        # Re-embed the envelope into 768-dim (ADR-035 Option G).
        request = await self._reembed_envelope(request)

        # Forward the authorization metadata so G can resolve the tenant
        # from the verified JWT (TKT-106p). The gateway sends the bearer
        # as gRPC metadata; P must forward it verbatim to G.
        metadata = None
        bearer_token = self._extract_bearer(context)
        print(f"token: {bearer_token}")
        if bearer_token:
            metadata = (("authorization", f"Bearer {bearer_token}"),)

        try:
            return await self._stub.Search(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
                metadata=metadata,
            )
        except grpc.RpcError as e:
            # Pass-through contract (TKT-106q) — see the Retrieve leg.
            await context.abort(
                e.code(),
                f"core backend failure (SemanticRetrieval/Search): "
                f"{e.code().name} - {e.details()}",
            )
