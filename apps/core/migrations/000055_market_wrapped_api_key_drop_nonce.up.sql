-- 000055_market_wrapped_api_key_drop_nonce.up.sql
--
-- TKT-316r — drops the retired `nonce` column from
-- tenant_template.market_wrapped_api_key.
--
-- 000054 landed the cell under the struck 2026-11-17 construction
-- (HKDF(IKM=plaintext) -> AES-256-GCM, a 12-byte self-keyed nonce).
-- The 2026-11-18 user ruling strikes that construction: the browser
-- now wraps the restricted-key plaintext with a direct RSA-OAEP-SHA256
-- encryption against the tenant's OpenBao Transit exported public half.
-- That construction carries NO nonce — RSA-OAEP is randomized and the
-- ciphertext cell (`ct`, 512 B at rsa-4096) is the only byte-carrier
-- besides the kid. A leftover nonce column would be a vestigial,
-- misleading schema artifact (agents would populate it or assert on
-- it); dropping it is the Go-first twin of the trued Bun model
-- (internal/models/market_catalogue_bun.go) and the handler change
-- (apps/core/internal/server/catalog_admin_grpc.go).
--
-- Scope: the tenant_template reference shape only, mirroring 000054's
-- ruling — the dev-mode EnsureTenantSchema path rematerializes the
-- per-tenant copies from the Bun model, which is already nonce-free.
--
-- Data ruling: nonce was never populated by any code path outside the
-- struck construction, and the paste flow has never produced a row in
-- any deployed venue (the mint is fail-closed; TKT-316s draft; no
-- key has ever been wrapped). DROP COLUMN IF EXISTS still takes the
-- safe path for any test-venue row shape: committed rows keep their ct
-- and wrap_kid byte-for-byte; only the nonce cell is destroyed.

-- The `CHECK (octet_length(nonce) = 12)` inline constraint is wholly
-- dependent on this column and is dropped implicitly with it
-- (PostgreSQL drops constraints dependent only on the dropped column);
-- no explicit constraint name exists in 000054 (the CHECK is unnamed).
ALTER TABLE tenant_template.market_wrapped_api_key
    DROP COLUMN IF EXISTS nonce;

REVOKE INSERT ON tenant_template.market_wrapped_api_key FROM PUBLIC;
REVOKE UPDATE, DELETE ON tenant_template.market_wrapped_api_key FROM PUBLIC;
