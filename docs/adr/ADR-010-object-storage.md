# ADR-010: Object Storage — Universal File Upload and Envelope Ciphertext

- **Status:** accepted
- **Tags:** backend, security, database
- **Date:** 2026-09-06

## Context

SeaweedFS serves as the **universal object storage layer** for all binary/blob data in the system, not just envelope ciphertext. All file uploads — whether envelope ciphertext, confidential documents, session recordings, avatars, or general attachments — are stored in SeaweedFS via its S3-compatible API.

This design applies to all binary storage needs:

- **Size:** Binary blobs range from kilobytes (encrypted booking fields) to megabytes (document bodies, recordings). Percona's row storage and pg_tde are optimized for structured data, not large binary blobs.
- **Access pattern:** Most binary data is written once, read rarely (on data recovery or audit decryption), and deleted when the owning record is purged. Object storage's append-optimized design fits this better than row-oriented storage.
- **Blast radius:** A Percona compromise must not trivially expose binary data. Separating binary storage into its own tier means an attacker needs both Percona (metadata + key references) and the object store (actual data) to reconstruct content.
- **Operational independence:** Object storage can be scaled, replicated, and replaced independently of Percona. Using a single storage layer for all blob types simplifies operations.

## Decision

**SeaweedFS** with its S3-compatible API (port 8333), single volume namespace, Apache-2.0 licensing.

SeaweedFS is the designated object store per `docs/architecture/tech-stacks.md` §Object Storage. This ADR records the operational model and storage layout decisions.

## Storage Model

### Universal Object Storage

SeaweedFS is the single object storage layer for all binary/blob data:

| Data type              | storage_key prefix            | TTL              | Notes                     |
| ---------------------- | ----------------------------- | ---------------- | ------------------------- |
| Envelope ciphertext    | `envelopes/{tid}/{kid}/{eid}` | No automatic TTL | ADR-001 L2 envelope       |
| Confidential documents | `docs/{tid}/{eid}`            | No automatic TTL | L1 E2EE, consent-required |
| Session recordings     | `recordings/{tid}/{sid}`      | Configurable     | Only if consented         |
| Profile avatars        | `avatars/{tid}/{uid}`         | 90 days          | Replaced on upload        |
| General attachments    | `attachments/{tid}/{eid}`     | 30 days default  | Content-type restricted   |

### Namespace and Key Shape

Single SeaweedFS volume namespace. No bucket pre-creation required — SeaweedFS creates paths on first write.

**storage_key format for `envelopes/`:**

```
envelopes/{tenant_id}/{kid}/{envelope_id}
```

| Segment       | Source                                                                 |
| ------------- | ---------------------------------------------------------------------- |
| `envelopes`   | Fixed prefix — namespace partition                                     |
| `tenant_id`   | Tenant identifier (e.g., `t_9f3k`)                                     |
| `kid`         | Key ID from the envelope (e.g., `tenant/t_9f3k/org/o_7q2m/booking/v3`) |
| `envelope_id` | UUID of the envelope row in Percona                                    |

**Example full key:**

```
envelopes/t_9f3k/tenant/t_9f3k/org/o_7q2m/booking/v3/a1b2c3d4-e5f6-7890-abcd-ef1234567890
```

### Namespace Strategy

Single SeaweedFS bucket/namespace with path-based separation:

```
envelopes/       — L2 envelope ciphertext (ADR-001)
docs/            — confidential documents (L1 E2EE)
recordings/      — session recordings (consented)
avatars/        — profile images
attachments/     — general file uploads
```

Rationale: simpler operations, single backup policy, path-based IAM policies via S3 bucket policies. Split into separate buckets only if replication or TTL requirements diverge significantly.

### Percona Linkage

The `envelopes` table in each tenant schema stores the `object_ref` column (the SeaweedFS storage_key):

```sql
CREATE TABLE tenant_{tid}.envelopes (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kid             TEXT NOT NULL,
    purpose         TEXT NOT NULL,         -- booking|chat|doc|profile|...
    blind_index     JSONB NOT NULL,
    object_ref      TEXT NOT NULL,         -- SeaweedFS storage_key
    creator_id      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at      TIMESTAMPTZ            -- set on re-wrap
);
```

The split is intentional:

- **Percona (ADR-003):** `kid`, `purpose`, `creator_id`, `envelope_id`, `object_ref` — queryable, RLS-protected, auditable
- **SeaweedFS:** raw ciphertext blob — inaccessible without Percona metadata

### S3 API Configuration

| Setting             | Value                                          |
| ------------------- | ---------------------------------------------- |
| Endpoint            | `http://localhost:8333` (local dev)            |
| Region              | `us-east-1` (default, SeaweedFS is regionless) |
| Path-style          | Enabled (SeaweedFS does not support vhost)     |
| Access key          | From `SEAWEEDFS_ACCESS_KEY` env var            |
| Secret key          | From `SEAWEEDFS_SECRET_KEY` env var            |
| TLS                 | Terminated at Caddy (internal); TLS optional   |
| Max object size     | 100MB per upload (configurable)                |
| Content-Disposition | Forced for downloads                           |

**Content-Type whitelist:**

| Category        | Allowed types                             |
| --------------- | ----------------------------------------- |
| Structured data | `application/json`                        |
| Binary          | `application/octet-stream`                |
| Images          | `image/*` (jpeg, png, gif, webp, svg+xml) |
| Audio           | `audio/*` (mpeg, wav, ogg, webm)          |
| Video           | `video/*` (mp4, webm, quicktime)          |

Rejected content-types are logged with the `storage` audit tag and result in `400 Bad Request`.

```go
// S3 client configuration (aws-sdk-go-v2)
cfg, err := config.LoadDefaultConfig(ctx,
    config.WithCredentialsProvider(aws.NewCredentialsProvider(
        os.Getenv("SEAWEEDFS_ACCESS_KEY"),
        os.Getenv("SEAWEEDFS_SECRET_KEY"),
        nil,
    )),
    config.WithBaseEndpoint("http://localhost:8333"),
    config.WithAWSARNResolver(aws.ArnResolverFunc(
        func(s string) (aws.ARN, error) { return aws.ARN{}, nil }),
    ),
)
```

### What Is Stored

All binary data is stored as raw objects in SeaweedFS. The storage_key prefix determines the data type and retention policy.

| storage_key prefix | Stored as                 | TTL              | Notes                                        |
| ------------------ | ------------------------- | ---------------- | -------------------------------------------- |
| `envelopes/*`      | CBOR or JSON ciphertext   | No automatic TTL | L2-encrypted booking fields, session content |
| `docs/*`           | Raw binary (L1 encrypted) | No automatic TTL | Confidential document bodies                 |
| `recordings/*`     | Audio/video binary        | Configurable     | Only stored if session consent given         |
| `avatars/*`        | Image binary              | 90 days          | Replaced on re-upload                        |
| `attachments/*`    | Raw binary                | 30 days default  | General file uploads                         |

## Operations

### Replication Factor

SeaweedFS default replication is `001` (single copy). For production:

```json
{
  "defaultReplication": "001",
  "dataCenter": "dc1",
  "rack": "rack1"
}
```

Adjust replication to `010` (same rack, different data nodes) or `100` (cross-rack) based on durability requirements. Replication is configured at the volume level, not per-object.

### Retention

No automatic TTL in SeaweedFS. Retention is enforced via envelope deletion:

1. Application deletes the envelope row from Percona (soft delete via `deleted_at` or hard delete)
2. Background job purges orphaned SeaweedFS objects by scanning `envelopes` table for `object_ref` values no longer present
3. SeaweedFS garbage-collects unreferenced objects on next compaction cycle

### Cleanup Cascade

When an envelope is deleted from Percona:

```
DELETE FROM tenant_{tid}.envelopes WHERE id = ? AND kid = ?;
```

The `object_ref` becomes orphaned. The cleanup job (running as a scheduled Temporal workflow — see ADR-002) reconciles Percona `object_ref` values against SeaweedFS object listing and issues `DELETE Object` for any unreferenced keys.

Envelopes that fail to persist to SeaweedFS (write error) must not have their Percona row committed — the write to Percona and the upload to SeaweedFS are not in the same transaction, so application code must handle partial failure explicitly.

### Health Monitoring

| Check                         | How                                     |
| ----------------------------- | --------------------------------------- |
| SeaweedFS master is reachable | `curl http://localhost:9333/status`     |
| Volume is writable            | `PUT` a test object, then `DELETE` it   |
| Storage capacity              | `curl http://localhost:9333/dir/status` |

## Alternatives Rejected

| Alternative         | Reason Rejected                                                                                                                                                                                                                   |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **MinIO**           | AGPL-3.0 licensed. While production-proven and 100% S3-compatible, the AGPL license requires linking exceptions or a commercial license for internal use. Violates the OSS-friendly license constraint without a recorded waiver. |
| **R2 (Cloudflare)** | Not self-hostable. Violates the self-hosted infrastructure constraint.                                                                                                                                                            |
| **S3 (AWS)**        | Vendor lock-in. Egress costs, API rate limits, and regional availability create operational dependency incompatible with the self-hosted requirement.                                                                             |
| **Garage**          | AGPL-3.0, waiver-needed per `docs/architecture/license-policy.md`. Less mature than SeaweedFS for S3-compatible API coverage. Revisit if AGPL waiver is granted.                                                                  |

## Consequences

### Positive

- **Universal object storage:** Single storage layer for all binary data — no separate S3/MinIO for different upload types.
- **S3-compatible API:** Existing AWS SDK integrations work with minimal configuration changes. The S3 API surface is stable and well-understood.
- **Apache-2.0 licensed:** Permissive, no linking restrictions, recorded as cleared in `docs/architecture/license-policy.md`.
- **Self-hosted:** No vendor dependency, no egress costs, data residency under full control.
- **Operational simplicity:** Single binary, no JVM, embedded FUSE mount option for development.
- **Scalable:** Distributed architecture handles multi-TB volumes without manual sharding.
- **Separation of blast radius:** Percona compromise alone does not expose binary data.

### Negative

- **Eventual consistency:** SeaweedFS S3 API is eventually consistent for overwrites and deletes. Object reads immediately after write may return stale data. For envelope writes where Percona row commit implies success, the application must handle the window where SeaweedFS has not yet acknowledged the write.
- **Additional operator:** SeaweedFS master + volume servers must be monitored, backed up, and upgraded independently of Percona.
- **No native versioning:** SeaweedFS does not expose object versioning via S3 API. Re-wrapped ciphertext (on KEK rotation) overwrites in place. Historical versions are not retained automatically; if needed, implement version tracking in Percona.
- **Cleanup complexity:** Orphaned objects require a reconciliation job. A bug in deletion logic can leave stale ciphertext accessible longer than intended.

## References

- `docs/architecture/table-schemas.md` — `envelopes` table definition, `object_ref` column
- `docs/architecture/tech-stacks.md` §Object Storage
- `docs/architecture/license-policy.md` — SeaweedFS Apache-2.0 clearance (row 69)
- ADR-001 — E2EE scope and key hierarchy (L2 envelope discipline)
- ADR-003 — Data layer (Percona tenant schema, `kid` naming)
- ADR-002 — Temporal workflows (cleanup job scheduling)
