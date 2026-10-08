#!/usr/bin/env python3
"""Deterministic KDF fixture generator for TKT-248a AC6 (2026-10-08).

INDEPENDENT cross-check path: HKDF-SHA256 reimplemented here from stdlib
hmac/hashlib ONLY (RFC 5869 extract+expand spelled out, no shared code
with ring, node:crypto, or any other implementation in the repo). The
committed JSON carries test-only seeds — never real key material.

Correctness chain (each link checkable by a different party):
  1. RFC 5869 Appendix A TC1 anchor: this generator aborts unless its
     HKDF reproduces the TC1 OKM prefix (proves THIS file correct).
  2. Committed vectors below (proves the file ran, not that it was edited).
  3. `dr-vectors.spec.ts` asserts the TS chain (real WASM ring backend)
     reproduces every committed byte (proves ring agrees with THIS file).

Byte layouts mirror apps/web/src/lib/rtc/chain.ts exactly:
  session bytes = UTF-8(session string); u64 = 8-byte big-endian;
  info = ascii(label) [+ session bytes | epoch_u64be].
Regenerate: python3 apps/web/src/lib/rtc/fixtures/gen-dr-kdf-vectors.py
(verify the TC1 line prints OK, then run the dr-vectors suite).
"""

import hashlib
import hmac
import json
import sys

L = 32


def hkdf_sha256(salt: bytes, ikm: bytes, info: bytes, out_len: int = L) -> bytes:
    prk = hmac.new(salt, ikm, hashlib.sha256).digest()
    okm = b""
    t = b""
    counter = 1
    while len(okm) < out_len:
        t = hmac.new(prk, t + info + bytes([counter]), hashlib.sha256).digest()
        okm += t
        counter += 1
    return okm[:out_len]


def u64be(v: int) -> bytes:
    return v.to_bytes(8, "big")


def hx(b: bytes) -> str:
    return b.hex()


# --- Link 1: RFC 5869 Appendix A Test Case 1 anchor (L=42 full, L=32 prefix).
TC1_IKM = bytes([0x0B] * 22)
TC1_SALT = bytes.fromhex("000102030405060708090a0b0c")
TC1_INFO = bytes.fromhex("f0f1f2f3f4f5f6f7f8f9")
TC1_OKM42 = bytes.fromhex(
    "3cb25f25faacd57a90434f64d0362f2a"
    "2d2d0a90cf1a5a4c5db02d56ecc4c5bf"
    "34007208d5b887185865"
)
assert hkdf_sha256(TC1_SALT, TC1_IKM, TC1_INFO, 42) == TC1_OKM42, "TC1 anchor FAILED"
print("TC1 anchor: OK (RFC 5869 A.1 reproduced, L=42 byte-exact)", file=sys.stderr)

LABELS = {
    "signing_seed": b"csprng-dh-auth-v1",
    "root": b"csprng-root-v1",
    "chain": b"csprng-chain-v1",
    "epoch": b"csprng-epoch-v1",
    "media": b"csprng-media-v1",
    "root_update": b"csprng-root-update-v1",
    "chain_advance": b"csprng-chain-advance",
}

# --- Test-only inputs (fixed, labeled; NEVER production keys).
CRK_A = bytes.fromhex("a0" * 32)
CRK_B = bytes.fromhex("b0" * 32)
SHARED_0_A = bytes.fromhex("c0" * 32)
SHARED_0_B = bytes.fromhex("c1" * 32)
SHARED_ROT_A = bytes.fromhex("d0" * 32)
SESSION_A = "dr-fixture-session-01"
SESSION_B = "dr-fixture-session-02"


def build_chain(crk: bytes, session: str, shared_0: bytes, shared_rot: bytes) -> dict:
    sid = session.encode("utf-8")
    seed = hkdf_sha256(sid, crk, LABELS["signing_seed"])
    root0 = hkdf_sha256(sid, shared_0, LABELS["root"] + sid)
    chain = hkdf_sha256(sid, root0, LABELS["chain"])
    epochs = []
    cur = chain
    for ep in (0, 1):
        ek = hkdf_sha256(sid, cur, LABELS["epoch"] + u64be(ep))
        mk = hkdf_sha256(sid, ek, LABELS["media"])
        epochs.append({"epoch": ep, "epoch_key": hx(ek), "media_key": hx(mk)})
        cur = hkdf_sha256(sid, cur, LABELS["chain_advance"])
    new_root = hkdf_sha256(root0, shared_rot, LABELS["root_update"] + sid)
    new_chain = hkdf_sha256(sid, new_root, LABELS["chain"])
    new_ek = hkdf_sha256(sid, new_chain, LABELS["epoch"] + u64be(0))
    new_mk = hkdf_sha256(sid, new_ek, LABELS["media"])
    return {
        "session_id": session,
        "crk_hex": hx(crk),
        "shared_secret_0_hex": hx(shared_0),
        "signing_seed_hex": hx(seed),
        "root_key_0_hex": hx(root0),
        "chain_key_hex": hx(chain),
        "epochs": epochs,
        "rotation": {
            "new_shared_secret_hex": hx(shared_rot),
            "new_root_key_hex": hx(new_root),
            "new_chain_key_hex": hx(new_chain),
            "new_epoch_0": {"epoch_key": hx(new_ek), "media_key": hx(new_mk)},
        },
    }


fixture = {
    "meta": {
        "ticket": "TKT-248a",
        "ac": "AC6",
        "generator": "apps/web/src/lib/rtc/fixtures/gen-dr-kdf-vectors.py",
        "hkdf": "HKDF-SHA256 RFC 5869, L=32, pure-python stdlib (hmac/hashlib)",
        "seeds": "TEST-ONLY fixed inputs — never real key material",
        "rfc5869_tc1_okm42_hex": TC1_OKM42.hex(),
    },
    "chains": [
        build_chain(CRK_A, SESSION_A, SHARED_0_A, SHARED_ROT_A),
        build_chain(CRK_B, SESSION_B, SHARED_0_B, SHARED_ROT_A),
    ],
}

print(json.dumps(fixture, indent=2))
