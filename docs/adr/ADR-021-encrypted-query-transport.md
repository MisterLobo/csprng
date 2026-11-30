# ADR-021 — Encrypted Query Text Transport via Ephemeral DHKE

- **Status:** **`draft`** (2026-09-19 — deferred to prod hardening; ADR-019 D3 sufficient for launch)
- **Created:** 2026-09-19
- **Tags:** architecture, backend, security, crypto
- **References:** `docs/adr/ADR-019-server-semantic-retrieval.md` (D3 gap), `docs/tickets/TKT-106b-server-semantic-retrieval.md`, `docs/adr/ADR-009-auth-design.md`, `docs/architecture/tenancy-data.md`
- **Related tickets:** TKT-106b (server-side semantic retrieval), TKT-106a (client pipeline, in-progress)
- **Resolves:** ADR-019 D3 gap — server re-embedding requires query text but TKT-106b forbids plaintext text server-side

## Purpose

TKT-106b constrains the server payload to `{envelope, int8_vector, model_version}` — zero free-form text. But ADR-019 D3 requires the server to re-embed the query with bge-base for ANN, which requires text. This ADR resolves the gap: the client encrypts the raw query with an ephemeral shared secret derived via DHKE, and the server decrypts it for embedding only. The server never logs or persists the plaintext.

## Decisions (with reasoning)

### D1 — Handshake: per-session X25519 ECDH

**Recommendation:** Per-session X25519 ECDH key agreement, initiated on first client-gateway connection within a session.

_Rationale:_

- X25519 is the modern Curve25519 ECDH — fast (microseconds on modern CPUs), constant-time, widely audited (OpenSSL, libsodium, ring).
- Per-session keys limit blast radius: compromise of one session key exposes only that session's query.
- Ephemeral keys provide forward secrecy: past sessions remain secure even if long-term keys leak.

_Rejected:_

- Long-term DH keys (no forward secrecy)
- RSA key exchange (slower, larger keys, no FFS)
- Pre-shared keys (key distribution problem at scale)

### D2 — Key derivation: HKDF-SHA256

**Recommendation:** HKDF-SHA256 on the shared ECDH secret to derive an AES-256-GCM key.

_Rationale:_ Standard KDF for ECDH shared secrets (RFC 5869). Single shared secret → unique per-session AES key.

### D3 — Encryption: AES-256-GCM with random nonce

**Recommendation:** AES-256-GCM, 96-bit random nonce per query, authenticated encryption.

_Rationale:_

- GCM provides confidentiality + integrity (tampering detected)
- Random nonce: 96-bit collision probability negligible at query rates
- Key rotation per session limits total data under one key (~2^36 bytes before rekey — never reached)

### D4 — Transport: `encrypted_query` field in payload

**Recommendation:** Extend TKT-106b payload contract:

```ts
{
  envelope: ParsedEnvelope,
  int8_vector: number[],
  model_version: string,
  encrypted_query: {        // NEW — AES-GCM encrypted raw text
    ciphertext: string,     // base64
    nonce: string,          // base64, 12 bytes
    epk: string,            // base64, client ephemeral public key (X25519)
  }
}
```

_Rationale:_ Self-contained — server has everything needed to derive the shared secret and decrypt. No out-of-band key lookup.

### D5 — Server-side handling: decrypt → embed → drop plaintext

**Recommendation:** Server decrypts query immediately, computes bge-base embedding for ANN, then zeroes plaintext from memory. Logging is restricted to `{envelope, int8_vector, model_version, encrypted_query}` — never the decrypted text.

_Rationale:_ Plaintext exists only transiently during embedding. Logging/metrics only capture ciphertext + envelope.

### D6 — Server long-term keypair

**Recommendation:** Gateway holds a long-term X25519 keypair. Public key distributed to client on session init (authenticated channel). Private key stored in sealed secret / HSM-equivalent.

_Rationale:_ Long-term server key authenticates the exchange (client knows it's talking to the real server). Short-term client ephemeral keys provide forward secrecy.

### D7 — Key storage

**Recommendation:** Server private key in environment variable or sealed secret (K8s Sealed Secrets / OpenBao transit). Client keys never persisted — generated fresh per session.

## Threat model

| Threat                            | Mitigation                                                                              |
| --------------------------------- | --------------------------------------------------------------------------------------- |
| Passive eavesdropper on transport | TLS + AES-GCM encryption                                                                |
| Compromised server private key    | Forward secrecy — past client ephemeral keys not stored; only future sessions at risk   |
| Replay attack                     | Per-session key + random nonce; replayed ciphertext decrypts to garbage with wrong key  |
| Malicious client payload          | AES-GCM authentication detects tampering; envelope validation rejects malformed payload |
| Memory forensics on server        | Plaintext zeroed after embedding; short lifetime                                        |
| Key exfiltration from logs        | Plaintext never logged; only `encrypted_query` (ciphertext) logged                      |

## Acceptance criteria

- [ ] ADR reviewed by architect + backend-lead + security agent
- [ ] X25519 DHKE handshake design endorsed
- [ ] AES-GCM encryption scheme endorsed
- [ ] Key lifecycle (per-session ephemeral + long-term server key) endorsed
- [ ] Threat model reviewed and gaps addressed
- [ ] ADR-019 D3 amended to reference this ADR as the resolution
- [ ] TKT-106b AC updated: server receives `encrypted_query` field for re-embedding
- [ ] No new persistent plaintext query storage on server (verified via grep)

## Existing infrastructure (reuse, do not redefine)

ADR-021 builds on these established docs — key management is not reinvented:

| Doc                                            | What it provides                                                             |
| ---------------------------------------------- | ---------------------------------------------------------------------------- |
| `docs/architecture/key-hierarchy-lifecycle.md` | L1-L4 key hierarchy, DEK/KEK rotation, ceremony workflows, `kid` conventions |
| `docs/architecture/caching.md`                 | KEKs in OpenBao, HSM boundary rules, blind-index key TTL                     |
| `docs/tickets/TKT-004-crypto-layers-doc.md`    | 4-layer matrix, rotation rules, log redaction                                |
| `docs/tickets/TKT-070-OPAUTH-full-layer.md`    | OPAQUE key exchange, token lifecycle, session key derivation                 |

D6/D7 implementation reuses the L1 ephemeral key pattern from `key-hierarchy-lifecycle.md` and OpenBao Transit for server private key storage (no new secret manager needed).

## Deferred constructions (not decided in this ADR)

| #   | Deferred construction                                  | Rationale                                     |
| --- | ------------------------------------------------------ | --------------------------------------------- |
| 1   | Concrete crypto library (libsodium / ring / WebCrypto) | Implementation detail; security agent selects |
| 2   | Rekey threshold (queries per session)                  | Measurement-dependent                         |
| 3   | Client key generation in WASM vs JS                    | TKT-106a constraint                           |

## Risks / open questions

- **WASM crypto availability:** `ring` and `libsodium` have wasm32 targets, but WASM bundle size and startup cost must be measured against the <500ms latency budget.
- **Handshake latency:** One round-trip for DHKE on first query of a session. Mitigated by session reuse across multiple queries.
- **Server key rotation:** Long-term key rotation requires coordinated client update. Mitigated by including server public key in session init (clients don't pin).

Supersession pointer (trail only, no reasoning change): the `Resolves:` premise above is **void** under [ADR-035](./ADR-035-query-embedding-server-side-envelope.md) D7 (draft, 2026-10-17) — with no text at the server there is no plaintext to decrypt or zero. This ADR stays `draft` and is re-scoped to generic channel hardening.
