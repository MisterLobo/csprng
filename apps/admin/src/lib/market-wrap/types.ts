/**
 * Public types for the market-wrap module (TKT-316r).
 *
 * Wire discipline at HEAD (73bb0c8dc, byte-exact — never assumed):
 *
 * - GET `/v1/tenants/{slug}/stripe/market-wrap-pubkey` serves Transit's
 *   PUBLIC half as `application/octet-stream` DER bytes verbatim
 *   (DER SPKI — WebCrypto-compatible). The HTTP carrier resolves no JSON
 *   envelope, echoes no kid, no tenant id, and no base64 wrapper — the
 *   browser consumes the raw DER bytes and nothing else. `WrapPubkeyResp`
 *   below is the PINNED contract type from the dispatch brief; at this
 *   HEAD no HTTP byte on the pubkey path matches it, and nothing in this
 *   lane constructs one. It ships as the pinned seam for the dispatch
 *   ruling that trues the pubkey envelope byte-shape (or formally
 *   strikes the pin); until that ruling lands, the served reality is the
 *   DER ArrayBuffer from `fetch`, documented at the fetch site in the
 *   page module.
 * - POST `/v1/tenants/{slug}/stripe/market-wrap` accepts EXACTLY
 *   `{ct, wrap_kid}` with `ct` base64 in JSON (the edge decodes with
 *   `Convert.FromBase64String`; `ct` is the RSA-OAEP-SHA256 ciphertext —
 *   one modulus wide, 512 bytes at rsa-4096; non-empty, at most 65536
 *   bytes; the slug rides the URL path, never the body) and answers 200
 *   with `{wrapped: true}` (or, on any refusal, a code-class envelope the
 *   caller renders code-only — never `message`).
 *
 * The plaintext restricted key never enters any JSON serialization on the
 * paste path; only `WrapBody` fields cross the wire.
 */

/**
 * The POST body for `/v1/tenants/{slug}/stripe/market-wrap`. EXACTLY these
 * two keys — the edge refuses unknown keys (fail-closed 400) and the
 * slug never rides inside the body. `ct` is base64(RSA-OAEP-SHA256(ct));
 * `wrap_kid` is `tenant/<tid>/kek/market/v{n}` with the tid bound to the
 * caller's tenant row at core (kid-tid byte-compare, `v{n} >= 1`).
 */
export interface WrapBody {
  ct: string;
  wrap_kid: string;
}

/** The 200-accept envelope. Verdict is the HTTP status alone. */
export interface WrapPostResp {
  wrapped: boolean;
}

/** The value `computeWrap` returns — a ready-to-POST opaque cell. */
export interface WrapResult {
  ct: string;
  wrap_kid: string;
}

/**
 * The dispatch-pinned pubkey envelope type. Struck — exported,
 * unconstructed, as the pinned seam only.
 *
 * Trued to the current wire (2026-11-18): the pubkey endpoint serves
 * `application/octet-stream` DER SPKI bytes and carries none of these
 * fields. This interface was pinned by the TKT-316r dispatch brief as the
 * pubkey contract byte-exact against `73bb0c8dc`; the truth at HEAD is
 * that no HTTP byte on the pubkey path matches it, and no code path in
 * this lane parses, fabricates, or logs `tenant_id`, `pk_der_b64`, or
 * `kid`. The page module documents at the fetch site that the `DER
 * ArrayBuffer` is the real byte shape; the true-or-strike ruling remains
 * owed by dispatch. Nothing here invents a carrier that does not exist.
 */
export interface WrapPubkeyResp {
  tenant_id: string;
  pk_der_b64: string;
  kid: string;
}
