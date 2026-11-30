-- 000045_provider_evidence_submissions — TKT-331a: the ADR-040 D3
-- pre-attach pending submission record, tenant_template.
-- provider_evidence_submissions (Bun model models.ProviderEvidenceSubmission).
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/provider_evidence_submission.go, registered in
-- TenantModels() (apps/core/internal/models/tenant.go). The CREATE TABLE
-- below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.ProviderEvidenceSubmission)(nil))
-- (bun v1.2.18) — run against the registered model on 2026-11-09, which
-- emitted exactly:
--   CREATE TABLE "provider_evidence_submissions" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "submission_key" text NOT NULL,
--   "email_lookup" text, "encrypted_email" BYTEA, "requirement_set_key"
--   text NOT NULL, "status" text NOT NULL DEFAULT 'pending_review',
--   "rejection_reason" text, "created_at" TIMESTAMPTZ NOT NULL DEFAULT
--   now(), "updated_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
--   PRIMARY KEY ("id"), UNIQUE ("submission_key"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020 header
-- precedent: bare `tenant_template`, three-part names rejected by
-- Postgres); (2) IF NOT EXISTS added (migration-policy §3 idempotency);
-- (3) quoted identifiers unquoted and one column per line (000035/000042
-- transcription precedent); (4) base types uppercased to the file
-- convention (`text`→TEXT, `uuid`→UUID, `BYTEA` stays BYTEA —
-- byte-identical types, formatting only); (5) Bun's anonymous
-- `UNIQUE ("submission_key")` table constraint is given its conventional
-- generated name as a named CONSTRAINT (000016 precedent:
-- `CONSTRAINT audit_log_outbox_audit_log_id_key UNIQUE (audit_log_id)`)
-- — the ddlparity parity parser only accepts the CONSTRAINT-prefixed
-- table-constraint form. Column names, nullability, defaults, and
-- PK/UNIQUE membership are byte-identical to Bun's output.
-- The throwaway render probe lived at
-- apps/core/internal/models/zz_render_probe_test.go, ran once, and was
-- deleted after the run — never staged. The tenant-model parity gate
-- (TestTenantModelsParityWithTenantTemplate, whose named migration list
-- carries this file) proves model and SQL agree. Nothing here is
-- hand-invented beyond that transcription.
--
-- WHY: SubmitEvidence is a no-token pre-approval intake (ADR-040 D1–D3):
-- the caller is anonymous and holds no provider row, so a submission
-- cannot advance state on the membership row approval alone must mint
-- (ADR-038 D5/D6g, cited). This pending record is the reviewable
-- carrier submission persists instead — state and outcome only, never
-- evidence values (validated against the tenancy-resolved requirement
-- set and discarded, D3 obligation 3). submission_key UNIQUE inside the
-- tenant schema IS the (tenant, key) dedup D6 needs; a same-key second
-- submission resolves to the existing row. email_lookup carries no
-- UNIQUE by design: a tag-unique row would name a first submission's
-- existence on a same-email re-submission (an existence oracle), and
-- plaintext email lives on NO tenant table — the tag is the blind HMAC
-- and encrypted_email is the tenant-KEK ciphertext, decrypted only at
-- approval-send and the privileged admin view (ADR-040 D3 email pins).
-- status is pending_review | rejected only — release deletes the row
-- (D4), so no "released" value persists as a second grant record.
-- Tenancy is the schema (search_path), never a column and never RLS —
-- the same isolation as tenant_template.memberships (000025).

CREATE TABLE IF NOT EXISTS tenant_template.provider_evidence_submissions (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    submission_key TEXT NOT NULL,
    email_lookup TEXT,
    encrypted_email BYTEA,
    requirement_set_key TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending_review',
    rejection_reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT provider_evidence_submissions_submission_key_key UNIQUE (submission_key)
);
