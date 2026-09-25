# Live Session Recording & Playback Architecture

> **Runtime**: R (Rust) for orchestration, G (Go) for artifact management, Web client for capture.
> **Crossrefs**: `webrtc-sfu.md` (SFU + L1 E2EE), `webrtc-group.md` (group E2EE, multi-party consent), `security.md` (disclosure rule), `crypto-layers.md` (L1-L4 key hierarchy), `temporal-workflows.md` (§1.6 live session lifecycle, §1.8 recording disclosure saga), `design-patterns.md` (Valet Key for pre-signed URLs), `adr/ADR-026-recording-key-hierarchy.md` (recording key hierarchy).

## Audience

- **architect**: approves recording model, consent flow, key escrow decisions.
- **backend-lead (Rust)**: owns recording orchestration on the signal runtime.
- **backend-lead (Go)**: owns artifact metadata, consent records, access control.
- **frontend-dev**: owns client-side capture, encryption, upload, playback.
- **security**: reviews consent model, L1 envelope handling, playback authorization.
- **devops-deploy**: owns SeaweedFS capacity for recording artifacts.

---

## 1. Purpose

Enable **consent-gated recording and playback** of live sessions while preserving scoped recording and SFU/Gateway guarantees: the SFU and Gateway hold no L1 content-frame keys and receive no plaintext media, while the recording service path stores only recording ciphertext, IV, metadata, and wrapped-key blobs—not plaintext recording DEKs. Per ADR-022 D4, Temporal's trusted key-management activities may derive and hold L1 key material long enough to distribute encrypted copies; that custody is outside the SFU/Gateway guarantee.

The design supports a **two-tier model**:

| Tier                       | Recording model | Who records                                         | Playback access                       |
| -------------------------- | --------------- | --------------------------------------------------- | ------------------------------------- |
| **Option A (non-premium)** | Host-only       | Host records; participants request copies from host | Host-mediated re-encryption + sharing |
| **Option B (premium)**     | Per-client      | Each participant records their own POV              | Deterministic DEK playback            |

Both tiers preserve the same scoped invariant: the SFU/Gateway media path receives no plaintext media, and the recording service path receives no plaintext recording DEKs.

---

## 2. System context

From `security.md` §5 (disclosure rule): session content discloses only by explicit per-artifact client-endpoint consent. No standing decryption right. No break-glass.

From `webrtc-sfu.md` §6.1 and ADR-022 D4: on the wire, the RTP payload is double-encrypted—L1 Insertable Streams ciphertext carried inside DTLS-SRTP. After the SFU terminates DTLS-SRTP, it sees RTP headers, the cleartext KID carried with the inner payload, and the inner L1 ciphertext—never plaintext frame content—and holds transport keying/state but no L1 content-frame keys. The signaling control plane holds the TURN L3 platform key. Per ADR-022 D4, Temporal's trusted key-management activities may derive and hold L1 key material long enough to distribute encrypted copies; that custody is outside the SFU-scoped guarantee.

From `temporal-workflows.md` §1.8: the "Session Recording Disclosure" saga already exists — session ends → prompt for consent → process recording → delete raw media if declined. This doc extends that saga with the actual capture, encryption, storage, and playback mechanics.

**Option A (non-premium) — host-mediated sharing**:

```text
Live session (L1 E2EE)
  → Host records decrypted frames locally
  → Host derives recDEK = DHKE(host_eph_priv, participant_eph_pub)
  → Host encrypts recording under recDEK
  → Host uploads ciphertext + IV to SeaweedFS
  → Participant requests copy from host
  → Host approves (consent check at server level)
  → Participant recovers eph_priv from wrapped key → derives recDEK = DHKE(participant_eph_priv, host_eph_pub)
  → Participant downloads ciphertext, decrypts with recDEK, plays
```

**Option B (premium) — per-client recording**:

```text
Live session (L1 E2EE)
  → Each client records decrypted frames locally
  → Each client derives recDEK = DHKE(my_eph_priv, other_eph_pub)
  → Each client encrypts recording under recDEK
  → Client uploads ciphertext + IV to SeaweedFS
  → Playback: server returns IV + pre-signed URL
  → Recipient derives recDEK via DHKE(eph_priv, other_eph_pub)
  → Recipient decrypts and plays
```

---

## 3. Recording model

### 3.1 Option A: Host-only recording (non-premium)

Each session has **one designated recorder** — the host. The host is the participant who creates/owns the session:

| Session type             | Host (recorder) |
| ------------------------ | --------------- |
| 1-1 (tutoring, coaching) | Provider        |
| 1-1 (counselling)        | Counsellor      |
| Small-group              | Organizer       |
| Webinar                  | Presenter       |
| Large-group / broadcast  | Presenter       |

**What the host captures**:

| Track                           | Source                                 | Post-L1 state           |
| ------------------------------- | -------------------------------------- | ----------------------- |
| Host local audio                | `getUserMedia` mic                     | Raw (before L1 encrypt) |
| Host local video                | `getUserMedia` camera                  | Raw (before L1 encrypt) |
| Remote audio (all participants) | `Consumer` → SRTP decrypt → L1 decrypt | Raw (after L1 decrypt)  |
| Remote video (all participants) | `Consumer` → SRTP decrypt → L1 decrypt | Raw (after L1 decrypt)  |

The host records the **composite session** — everything they hear and see during the session. This is the natural "session recording" from the host's perspective.

**Why host-only for non-premium**:

- **Storage efficiency** — one recording per session instead of N.
- **Simpler consent** — host controls distribution; participants request copies.
- **Aligned with verticals** — in tutoring/counselling/webinars, the provider/presenter is the natural recorder.

### 3.2 Option B: Per-client recording (premium)

Each participant records the session from their own perspective. Every participant is a recorder.

| Session type             | Who records                                         |
| ------------------------ | --------------------------------------------------- |
| 1-1 (tutoring, coaching) | Both provider and consumer                          |
| 1-1 (counselling)        | Both counsellor and client                          |
| Small-group              | All participants                                    |
| Webinar                  | Presenter (and optionally audience, if they opt in) |
| Large-group              | Presenter + active speakers (configurable)          |

**Why per-client for premium**:

- **Resilience** — if one participant's recording fails, others survive.
- **Natural POV** — each recording captures what that participant actually saw/heard.
- **Access** — every participant gets their own copy to review.

### 3.3 Key hierarchy

The recording key hierarchy is defined in [ADR-026](./adr/ADR-026-recording-key-hierarchy.md). Summary:

```
Identity enrollment, per-(person,tenant) (OPAQUE/PassKey)
  └─ KEK_identity → wraps CRK directly (no lt layer; ADR-026 §2 collapsed)
       └─ CRK (random 256-bit, per-(person,tenant), never reused across tenants)
            └─ srkKEK_p → wraps SRK (per-participant fan-out)
                 └─ SRK (random per session, escrowed wrapped only per ADR-001 exception (c))
                      └─ user_KEK → wraps eph_priv
                      └─ recDEK = HKDF-SHA256(DH bytes) (1-1 v1; groups need pairwise-or-MLS follow-on)
```

**Key properties**:

- CRK is random per-(person,tenant), wrapped directly with KEK_identity (lt-indirection collapsed, ADR-026 §2)
- recDEK is derived via authenticated DH + HKDF from ephemeral keypairs (raw DH never used directly; eph_pub signed, verify-before-DH)
- Cross-device: same per-(person,tenant) CRK → same recDEK on any device within that tenancy
- Server stores only wrapped keys (ADR-001 exception (c) escrow) + ciphertext + IV + metadata
- Zero PLAINTEXT key material at rest on the server (wrapped blobs persist, backups included)

See ADR-026 for full hierarchy, key types table, alternatives rejected, and consequences.

### 3.4 Tier selection

| Factor                | Option A (non-premium)                           | Option B (premium)             |
| --------------------- | ------------------------------------------------ | ------------------------------ |
| Storage cost          | 1× per session                                   | N× per session                 |
| Participant POV       | Host's viewport only                             | Own viewport                   |
| Host availability     | Must be online to fulfill share                  | Not required                   |
| Consent flow          | Host approves per-request                        | Per-participant at session end |
| Server sees plaintext | No                                               | No                             |
| Revocation            | Server blocks pre-signed URL (consent withdrawn) | Participant withdraws consent  |

---

## 4. High-level topology

```mermaid
flowchart TB
    subgraph HOST["Host Client (browser)"]
        CAP["MediaRecorder / Capture"]
        ENC["DHKE derive recDEK + encrypt"]
        SHARE["Approve share request"]
    end

    subgraph PARTICIPANT["Participant Client(s)"]
        REQ["Request copy from host"]
        DEC["DHKE derive recDEK + decrypt + playback"]
    end

    subgraph RTC["Signal Runtime (Rust)"]
        REC_ORCH["Recording orchestrator"]
        CONSENT_SVC["Consent manager"]
    end

    subgraph GATEWAY["Gateway (NestJS)"]
        PLAY_API["Playback API"]
    end

    subgraph CORE["Core (Go)"]
        ART_MGR["Artifact manager"]
        AUTHZ["Access control (tenant-scoped)"]
    end

    subgraph STORAGE["Storage"]
        S3["SeaweedFS (ciphertext, tenant-scoped)"]
        PG["Percona (metadata + IV, tenant-scoped)"]
    end

    subgraph CTL["Control plane"]
        TEMPORAL["Temporal (recording saga)"]
    end

    CAP -->|"raw frames (after L1 decrypt)"| ENC
    ENC -->|"ciphertext + IV"| S3
    ENC -->|"IV (mTLS)"| CORE
    CORE -->|"IV + metadata"| PG
    REC_ORCH -->|"consent events"| TEMPORAL
    TEMPORAL -->|"consent decision"| CORE
    REQ -->|"share request"| CORE
    CORE -->|"notify host"| SHARE
    SHARE -->|"approve (consent check)"| CORE
    PLAY_API -->|"request playback"| CORE
    CORE -->|"auth check (tenant + role + consent)"| AUTHZ
    CORE -->|"pre-signed URL"| S3
    S3 -->|"ciphertext"| DEC
    CORE -->|"IV + metadata"| DEC
    DEC -->|"DHKE derive recDEK → decrypt"| DEC
```

---

## 5. Components

### 5.1 Client capture (browser)

**Option A (host-only)**: The host's browser records the live session using `MediaRecorder`:

```text
Remote tracks (after L1 E2EE decode) + Host local tracks
  → MediaStreamTrack (composite)
  → MediaStream
  → MediaRecorder (WebM/Opus+VP8)
  → Blob chunks (ArrayBuffer)
```

**Option B (per-client)**: Each participant's browser records the same composite from their own perspective.

**Recording metadata** (captured alongside media):

- `session_id`, `room_id`, `participant_id` (opaque)
- Start/end timestamps
- Participant list (who was in the session)
- Recording format (codec, resolution, bitrate)

### 5.2 Client encryption + recDEK derivation

After the session ends, the recording client derives recDEK via DHKE and encrypts the blob:

```text
// Recover CRK (if not already in memory)
// On login: derive KEK_identity → unwrap CRK directly (no lt layer, ADR-026 §2)
// CRK is per-(person,tenant): same tenancy shares it across devices; second tenancy has its own CRK

// Derive srkKEK and unwrap SRK
srkKEK = HKDF(CRK, "csprng-srk-kek-v1")
SRK = AES-GCM-Decrypt(srkKEK, wrapped_srk)  // downloaded from server

// Derive user_KEK and unwrap eph_priv
user_KEK = HKDF(SRK, "csprng-user-kek-v1" || user_id)
eph_priv = AES-GCM-Decrypt(user_KEK, wrapped_eph_priv)  // downloaded from server

// Derive recDEK via DHKE with all other participants' public keys
// For 1-1: recDEK = DHKE(my_eph_priv, other_eph_pub)
// For groups: recDEK = DHKE-Combine(my_eph_priv, [all_other_eph_pubs])
recDEK = DHKE(eph_priv, other_eph_pub)

// Encrypt recording
IV = random(12 bytes)
ciphertext = AES-256-GCM(key=recDEK, iv=IV, data=recording_blob)

// Upload ciphertext to SeaweedFS (pre-signed URL)
PUT https://seaweedfs/csprng-artifacts/{tenant_id}/{artifact_id}
Body: [IV: 12 bytes][ciphertext + GCM tag]

// Send ONLY IV to server (over mTLS)
// Recording service path NEVER receives plaintext recDEK, eph_priv, SRK, CRK, or media — only ciphertext, IV, and metadata
POST /api/v1/recordings/{artifact_id}/iv
Body: { "iv": base64(IV) }
```

**Why DHKE-derived recDEK**:

- Zero PLAINTEXT key material on server — wrapped escrow blobs (`wrapped_srk`, `wrapped_eph_priv`, ADR-001 exception (c)) + signed public ephemeral keys only
- Any participant who holds their eph_priv can re-derive recDEK
- Cross-device: download wrapped eph_priv → unwrap with user_KEK → verify peer eph_pub signature → DH + HKDF → recDEK
- Revocation is bounded: withdraw consent/distribution (block pre-signed URLs) + delete the SeaweedFS object + delete wrapped keys per retention; already-distributed bytes are not revocable (ADR-026 §4)
- Wrapped-key escrow exists (per-participant `wrapped_srk` fan-out + `wrapped_eph_priv`); pure-ephemeral no-escrow applies to L1 media sessions, not recording artifacts

### 5.3 Host-mediated sharing (Option A)

With the CRK/SRK/KEK hierarchy, both Option A and Option B use the same recDEK. The participant can derive recDEK independently — no host re-encryption needed. Consent is distribution gating, not cryptographic: access control is enforced at the server level (pre-signed URLs, share approval, playback authorization — consent check), not the encryption level. A key holder can re-derive recDEK; the server governs who receives URLs and wrapped rows. (Multi-party group semantics OPEN per ADR-026 §8.)

Browser-facing recording-control notifications and approvals below are Socket.IO events. Clients supply the join ticket in Socket.IO `auth`; ADR-022 D2 is normative for transport, authentication, reconnection, and delivery.

```text
1. Participant sends share request (signed with their eph key)
   POST /api/v1/recordings/{artifact_id}/share-request
   Body: { "requester_participant_id": "p_abc", "signature": "..." }

2. Server validates signature (verifies requester identity)
   Server notifies host via Socket.IO: { "type": "recordingShareRequested", "requester": "p_abc" }

3. Host approves request (Socket.IO event: recordingShareApproved)
   Server marks artifact consent_status = granted for this participant

4. Server notifies participant: recording available
   Socket.IO: { "type": "recordingShareApproved", "artifact_id": "..." }

5. Participant downloads their wrapped eph_priv from server
   Participant derives user_KEK = HKDF(SRK, "csprng-user-kek-v1" || user_id)
   Participant unwraps: eph_priv = AES-GCM-Decrypt(user_KEK, wrapped_eph_priv)

6. Participant derives recDEK via DHKE
   recDEK = DHKE(eph_priv, other_eph_pub)

7. Participant downloads ciphertext from SeaweedFS (pre-signed URL)
   Participant decrypts: plaintext = AES-GCM(recDEK, IV, ciphertext)
```

**Why this is secure (bounded)**:

- Server enforces host consent before serving pre-signed URL (distribution gating, not cryptographic withholding)
- Participant derives recDEK independently — no host online needed after approval
- Cross-device: download wrapped eph_priv → unwrap → verify peer pub → DH + HKDF → recDEK → decrypt
- Each participant derives the same recDEK (DH is commutative; HKDF binds the sorted pubs, session, artifact)
- Revocation is bounded: withdraw + block URLs + delete object + delete wrapped keys per retention; already-distributed bytes are not revocable

### 5.4 Artifact manager (Go — core runtime)

The artifact manager handles:

1. **Metadata storage**: recording artifact record in `tenant_{id}.recording_artifacts` (tenant-scoped per ADR-025; never `public.recording_artifacts`).
2. **IV storage**: stores the AES-GCM IV (cannot decrypt without recDEK).
3. **Access control**: checks tenant membership, session participation, and consent before serving playback.
4. **Share request management**: validates signatures, routes requests to host, tracks copies.
5. **Pre-signed URL issuance**: generates time-bound SeaweedFS URLs for ciphertext download.

**Database schema** (new table, migration per `migration-policy.md`):

```sql
-- Tenant-scoped per ADR-025 (provision-time table; Go-first migration policy). Never public.*.
CREATE TABLE tenant_{id}.recording_artifacts (
    id              TEXT PRIMARY KEY,           -- ra_{opaque_random}
    session_id      TEXT NOT NULL,              -- s_{opaque}
    room_id         TEXT NOT NULL,              -- r_{opaque}
    participant_id  TEXT NOT NULL,              -- p_{opaque} — who recorded
    tenant_id       TEXT NOT NULL,              -- t_{opaque}
    org_id          TEXT,                       -- o_{opaque} (nullable for independent)

    -- Storage (tenant-scoped)
    object_ref      TEXT NOT NULL,              -- SeaweedFS key (prefixed by tenant_id)
    iv              TEXT NOT NULL,              -- base64, AES-GCM IV for recording encryption
    -- NOTE: Zero PLAINTEXT key material on server. Wrapped escrow (wrapped_srk fan-out,
    -- wrapped_eph_priv) lives in tenant_{id}.recording_session_keys /
    -- tenant_{id}.recording_ephemeral_keys per ADR-001 exception (c); recDEK = DH + HKDF(eph keys).

    -- Recording metadata
    started_at      TIMESTAMPTZ NOT NULL,
    ended_at        TIMESTAMPTZ NOT NULL,
    duration_seconds INTEGER NOT NULL,
    file_bytes      BIGINT NOT NULL,
    format          TEXT NOT NULL DEFAULT 'webm',  -- webm | mp4
    codec_audio     TEXT NOT NULL DEFAULT 'opus',
    codec_video     TEXT NOT NULL DEFAULT 'vp8',

    -- Consent
    consent_status  TEXT NOT NULL DEFAULT 'pending',  -- pending | granted | declined | withdrawn
    consented_at    TIMESTAMPTZ,

    -- Tier
    tier            TEXT NOT NULL DEFAULT 'A',  -- A (host-only) | B (per-client)

    -- Audit
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes (on tenant_{id}.recording_artifacts)
CREATE INDEX idx_recording_session ON tenant_{id}.recording_artifacts(session_id);
CREATE INDEX idx_recording_tenant ON tenant_{id}.recording_artifacts(tenant_id);
CREATE INDEX idx_recording_participant ON tenant_{id}.recording_artifacts(participant_id);
CREATE INDEX idx_recording_consent ON tenant_{id}.recording_artifacts(consent_status);
```

### 5.5 Consent manager (Rust — signal runtime)

The consent manager orchestrates the per-participant consent flow:

| Session mode       | Consent model                                                                           |
| ------------------ | --------------------------------------------------------------------------------------- |
| 1-1                | Both parties must grant consent (all-party)                                             |
| Small-group (3-8)  | All-party consent (default) or partial consent (configurable per tenant)                |
| Medium/Large-group | Partial consent — recording includes only consenting participants' media                |
| Webinar            | Presenter consent required; audience consent optional (their media excluded by default) |

**Consent states**:

```text
pending → granted → (upload completes)
pending → declined → (client deletes local recording)
granted → withdrawn → (artifact marked withdrawn, playback blocked)
```

**Partial consent handling**: if a participant declines, their media is excluded from the recording. Since recording is client-side:

- The recording client already has all media (local + remote tracks)
- On partial consent, the recording client mutes the declining participant's tracks before encryption
- The resulting recording contains only consenting participants

### 5.6 Playback flow

**Option A (non-premium) — participant views recording**:

```text
1. Participant receives approval notification (Socket.IO: recordingShareApproved)
   GET /api/v1/recordings/{artifact_id}/playback

2. Server checks authorization (tenant-scoped)
   - Recipient is tenant member (tenant_id match)
   - Host has granted consent for this participant
   - Consent status = granted (not withdrawn)

3. Server returns IV + pre-signed URL
   - Recording service path does NOT have recDEK or eph_priv (cannot decrypt)
   - Server returns the stored IV + metadata as-is

4. Participant downloads their wrapped eph_priv from server
   Participant derives user_KEK = HKDF(SRK, "csprng-user-kek-v1" || user_id)
   Participant unwraps: eph_priv = AES-GCM-Decrypt(user_KEK, wrapped_eph_priv)

5. Participant derives recDEK via DHKE
   recDEK = DHKE(eph_priv, other_eph_pub)

6. Participant fetches ciphertext from SeaweedFS
   GET {presigned_url}

7. Participant decrypts recording
   plaintext = AES-256-GCM(key=recDEK, iv=IV, data=ciphertext)

8. Participant plays via <video> element
   video.src = URL.createObjectURL(decrypted_blob)
```

**Option B (premium) — direct playback**:

```text
1. Recipient requests playback
   GET /api/v1/recordings/{artifact_id}/playback

2. Server checks authorization (tenant-scoped)
   - Recipient is tenant member (tenant_id match)
   - Recipient is session participant (participant was in the session)
   - Recipient has playback permission (role-based: participant, tenant admin, auditor)
   - Consent status = granted (not withdrawn)

3. Server returns IV + pre-signed URL
   - Recording service path does NOT have recDEK or eph_priv (cannot decrypt)
   - Server returns the stored IV + metadata as-is
   - Server issues pre-signed URL for SeaweedFS
     - Valet Key pattern (design-patterns.md §1.5)
     - TTL = 5 minutes
     - Scope: GET only, specific object_ref

4. Recipient downloads their wrapped eph_priv from server
   Recipient derives user_KEK = HKDF(SRK, "csprng-user-kek-v1" || user_id)
   Recipient unwraps: eph_priv = AES-GCM-Decrypt(user_KEK, wrapped_eph_priv)

5. Recipient derives recDEK via DHKE
   recDEK = DHKE(recipient_eph_priv, other_eph_pub)

6. Recipient fetches ciphertext from SeaweedFS
   GET {presigned_url}

7. Recipient decrypts recording
   plaintext = AES-256-GCM(key=recDEK, iv=IV, data=ciphertext)

8. Recipient plays via <video> element
   video.src = URL.createObjectURL(decrypted_blob)
```

**Why the recording service path never decrypts**: it handles only recording ciphertext, IV, metadata, and wrapped keys. Participants derive recDEK on demand via DHKE, which requires eph_priv; plaintext eph_priv is never sent to that service path. This preserves the scoped L1 E2EE guarantee for recording artifacts.

### 5.7 Temporal recording saga

Extends the existing "Session Recording Disclosure" saga (`temporal-workflows.md` §1.8):

**Option A (host-only)**:

```text
SessionEnded
  → Send consent prompt to host (Socket.IO event: recordingConsentRequired)
  → Wait for host response (timeout: 24h)
  → If host grants:
    → Wait for upload completion (artifact.uploaded event)
    → Mark artifact.consent_status = granted
  → If host declines:
    → Send delete-local-recording prompt to host
    → Mark artifact.consent_status = declined
  → If timeout:
    → Mark artifact.consent_status = declined (default-deny)
  → On share request:
    → Route to host for approval
  → Emit RecordingSessionComplete event
```

**Option B (per-client)**:

```text
SessionEnded
  → For each participant:
    → Send consent prompt (Socket.IO event: recordingConsentRequired)
    → Wait for response (timeout: 24h)
    → If granted:
      → Wait for upload completion (artifact.uploaded event)
      → Mark artifact.consent_status = granted
    → If declined:
      → Send delete-local-recording prompt
      → Mark artifact.consent_status = declined
    → If timeout:
      → Mark artifact.consent_status = declined (default-deny)
  → Emit RecordingSessionComplete event
```

**Compensation**: if a participant withdraws consent post-upload, the saga:

1. Marks `consent_status = withdrawn`
2. Blocks future playback (access control check)
3. Optionally deletes the artifact from SeaweedFS (configurable: hard delete vs. tombstone)

---

## 6. Connection flow

### 6.1 Option A: Host-mediated sharing sequence

```mermaid
sequenceDiagram
    participant P as Participant (browser)
    participant S as Signal Runtime (Socket.IO)
    participant T as Temporal
    participant G as Core (Go)
    participant H as Host Client (browser)
    participant Sea as SeaweedFS

    Note over S,T: Session ends → Temporal saga starts
    S->>H: {type: "recordingConsentRequired", session_id}
    H->>S: {type: "recordingConsent", granted: true}
    S->>T: ConsentGranted(host_participant_id)
    T->>G: RecordConsent(artifact_id, granted)
    G->>G: INSERT recording_artifacts (consent_status=granted, tier='A')

    Note over H,Sea: Host derives recDEK via DHKE and uploads
    H->>H: recDEK = DHKE(eph_priv, other_eph_pub)<br/>ciphertext = AES-GCM(recDEK, blob)
    H->>Sea: PUT {presigned_url} (ciphertext + IV)
    H->>G: POST /recordings/{id}/iv {iv}
    G->>G: UPDATE recording_artifacts<br/>SET iv, object_ref
    G->>H: 200 OK
    H->>S: {type: "recordingUploaded", artifact_id}
    S->>T: ArtifactUploaded(artifact_id)

    Note over P,H: Participant requests copy (consent check)
    P->>G: POST /recordings/{id}/share-request<br/>(signed with eph key)
    G->>G: verify signature, validate tenant
    G->>H: Socket.IO: {type: "recordingShareRequested", requester: "p_abc"}
    H->>G: {type: "recordingShareApproved"}
    G->>P: Socket.IO: {type: "recordingShareApproved", artifact_id}

    Note over P,Sea: Participant derives recDEK via DHKE and downloads
    P->>P: recDEK = DHKE(eph_priv, other_eph_pub)
    P->>Sea: GET {presigned_url}
    Sea-->>P: ciphertext
    P->>P: plaintext = AES-GCM(recDEK, iv, ciphertext)
```

### 6.2 Option B: Per-client recording upload sequence

```mermaid
sequenceDiagram
    participant C as Client (browser)
    participant S as Signal Runtime (Socket.IO)
    participant T as Temporal
    participant G as Core (Go)
    participant Sea as SeaweedFS

    Note over S,T: Session ends → Temporal saga starts
    S->>C: {type: "recordingConsentRequired", session_id}
    C->>S: {type: "recordingConsent", granted: true}
    S->>T: ConsentGranted(participant_id)
    T->>G: RecordConsent(artifact_id, granted)
    G->>G: INSERT recording_artifacts (consent_status=granted, tier='B')

    Note over C,Sea: Client derives recDEK via DHKE and uploads
    C->>C: recDEK = DHKE(eph_priv, other_eph_pub)<br/>ciphertext = AES-GCM(recDEK, blob)
    C->>Sea: PUT {presigned_url} (ciphertext + IV)
    C->>G: POST /recordings/{id}/iv {iv}
    G->>G: UPDATE recording_artifacts<br/>SET iv, object_ref
    G->>C: 200 OK
    C->>S: {type: "recordingUploaded", artifact_id}
    S->>T: ArtifactUploaded(artifact_id)
```

### 6.3 Option B: Playback sequence

```mermaid
sequenceDiagram
    participant R as Recipient (browser)
    participant G as Core (Go)
    participant Sea as SeaweedFS

    R->>G: GET /recordings/{id}/playback
    G->>G: authz check (tenant, session participant, consent)
    G->>Sea: presigned_url(object_ref, TTL=5min)
    Sea-->>G: url
    G-->>R: {iv, presigned_url, metadata}
    R->>Sea: GET {presigned_url}
    Sea-->>R: ciphertext
    R->>R: recDEK = DHKE(eph_priv, other_eph_pub)
    R->>R: plaintext = AES-GCM(recDEK, iv, ciphertext)
    R->>R: video.src = createObjectURL(plaintext)
```

---

## 7. Observability

### 7.1 Metrics (Prometheus)

| Metric                              | Type    | Labels                                           | Purpose                 |
| ----------------------------------- | ------- | ------------------------------------------------ | ----------------------- |
| `recording_uploads_total`           | Counter | tenant_id, status (success/fail)                 | Upload success rate     |
| `recording_upload_bytes`            | Counter | tenant_id                                        | Storage consumption     |
| `recording_consent_total`           | Counter | tenant_id, decision (granted/declined/withdrawn) | Consent rate            |
| `recording_playback_requests_total` | Counter | tenant_id, status (success/denied)               | Playback access pattern |
| `recording_playback_bytes`          | Counter | tenant_id                                        | Playback bandwidth      |
| `recording_artifact_age_seconds`    | Gauge   | artifact_id                                      | Artifact lifetime       |

### 7.2 Traces

- Upload trace: consent → DHKE derive recDEK → encrypt → upload → confirm.
- Playback trace: request → authz → presigned URL → DHKE derive recDEK → decrypt.
- Correlate with Temporal recording saga spans via `session_id` baggage key.

### 7.3 Logs

Structured JSON. Fields: `kid`, `artifact_id`, `session_id`, `participant_id`, `tenant_id`, `event`, `error`. No DEK bytes, no media metadata beyond format/codec.

---

## 8. Deployment topology (k8s)

No new containers required. Recording uses existing infrastructure:

| Component                    | Deployment           | Storage                                                                                                           |
| ---------------------------- | -------------------- | ----------------------------------------------------------------------------------------------------------------- |
| Client capture               | Browser (apps/web)   | —                                                                                                                 |
| Consent orchestration        | Signal pod (Rust)    | —                                                                                                                 |
| Artifact manager             | Core pod (Go)        | —                                                                                                                 |
| Ciphertext storage           | SeaweedFS (existing) | `artifacts/recordings/{tenant_id}/`                                                                               |
| Metadata + IV + wrapped keys | Percona (existing)   | `tenant_{id}.recording_artifacts` + `tenant_{id}.recording_session_keys` / `tenant_{id}.recording_ephemeral_keys` |

**SeaweedFS bucket policy** (tenant-scoped):

```text
artifacts/
  recordings/
    {tenant_id}/
      {artifact_id}     ← ciphertext blob
```

**Capacity planning** (per 1-1 session, 60 minutes):

| Format                        | Bitrate                         | Size/hour       |
| ----------------------------- | ------------------------------- | --------------- |
| WebM (VP8 + Opus)             | ~2.5 Mbps video + 32 kbps audio | ~1.1 GB/hour    |
| With 2 participants recording | 2 × 1.1 GB                      | ~2.2 GB/session |

For a 500-peer large-group webinar: 500 × 1.1 GB = ~550 GB (worst case). Mitigation: recording is per-participant; most participants in a webinar are audience (no recording). Only the presenter records by default.

---

## 9. Proto contracts

New proto file: `proto/csprng/recording/v1/recording.proto`. Follows TKT-058 shared-proto pipeline.

```protobuf
syntax = "proto3";

package csprng.recording.v1;

// Recording lifecycle events between Signal, Core, and Temporal.

message RecordingConsentRequest {
  string session_id = 1;
  string participant_id = 2;
  string artifact_id = 3;  // pre-allocated by Temporal
}

message RecordingConsentResponse {
  string artifact_id = 1;
  ConsentDecision decision = 2;
}

enum ConsentDecision {
  CONSENT_DECISION_UNSPECIFIED = 0;
  CONSENT_DECISION_GRANTED = 1;
  CONSENT_DECISION_DECLINED = 2;
}

message RecordingUploadedEvent {
  string artifact_id = 1;
  string participant_id = 2;
  string session_id = 3;
  string object_ref = 4;       // SeaweedFS key
  int64 file_bytes = 5;
  string format = 6;           // webm | mp4
  string codec_audio = 7;
  string codec_video = 8;
  int32 duration_seconds = 9;
}

message RecordingKeySubmission {
  string artifact_id = 1;
  bytes iv = 2;                // AES-GCM IV for recording encryption
}

message PlaybackRequest {
  string artifact_id = 1;
  string recipient_participant_id = 2;
}

message PlaybackResponse {
  string artifact_id = 1;
  string presigned_url = 2;    // SeaweedFS, TTL=5min
  bytes iv = 3;                // AES-GCM IV
  RecordingMetadata metadata = 4;
}

message RecordingMetadata {
  string session_id = 1;
  string room_id = 2;
  string participant_id = 3;   // who recorded
  string tenant_id = 4;
  int64 started_at_unix = 5;
  int64 ended_at_unix = 6;
  int32 duration_seconds = 7;
  string format = 8;
  string codec_audio = 9;
  string codec_video = 10;
}

message RecordingConsentWithdrawnEvent {
  string artifact_id = 1;
  string participant_id = 2;
  string session_id = 3;
}

service RecordingService {
  // Signal → Core: record consent decision
  rpc SubmitConsent(RecordingConsentRequest) returns (RecordingConsentResponse);

  // Signal → Core: notify upload complete
  rpc NotifyUploaded(RecordingUploadedEvent) returns (google.protobuf.Empty);

  // Client → Core: request playback
  rpc RequestPlayback(PlaybackRequest) returns (PlaybackResponse);

  // Signal → Core: consent withdrawn
  rpc WithdrawConsent(RecordingConsentWithdrawnEvent) returns (google.protobuf.Empty);
}
```

---

## 10. Capacity & scaling

### 10.1 Storage estimation

| Scenario                              | Sessions/day | Avg duration | Size/day        |
| ------------------------------------- | ------------ | ------------ | --------------- |
| 100 1-1 sessions (2 recordings each)  | 200          | 60 min       | ~220 GB         |
| 50 group sessions (4 recordings each) | 200          | 45 min       | ~165 GB         |
| 10 webinars (1 recording each)        | 10           | 90 min       | ~20 GB          |
| **Total**                             | **410**      | —            | **~405 GB/day** |

**Retention policy** (configurable per tenant; lifecycle deleter/tombstone/reconciler owner = follow-up ticket, 24h default-deny interim per ADR-026 §4):

- Default: 90 days
- Regulated verticals (counselling): 7 years (compliance)
- After retention: hard delete (ciphertext + IV + metadata)

### 10.2 SeaweedFS scaling

- Recording artifacts are large, write-once, read-rarely.
- SeaweedFS volume servers scale horizontally.
- Pre-signed URLs offload playback traffic from core/gateway.

### 10.3 Percona scaling

- `recording_artifacts` table grows by one row per participant per session.
- At 410 recordings/day = ~149K rows/year.
- Small table. Index on `(tenant_id, session_id)` for tenant-scoped queries.

---

## 11. Dependency & licensing review

All components are already in the stack:

| Component        | Package          | License    | Status     |
| ---------------- | ---------------- | ---------- | ---------- |
| MediaRecorder    | browser-native   | — (W3C)    | —          |
| Web Crypto API   | browser-native   | — (W3C)    | —          |
| AES-GCM (client) | `crypto.subtle`  | — (W3C)    | —          |
| SeaweedFS        | `seaweedfs`      | Apache-2.0 | ✅ Adopted |
| Pre-signed URLs  | SeaweedFS S3 API | Apache-2.0 | ✅ Adopted |

No new dependencies required.

---

## 12. Risks & mitigations

| Risk                                                                    | Mitigation                                                                                                                                                                                                   |
| ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Client loses recording before upload (crash, network loss)              | Recording is local until uploaded. If client loses it, the artifact stays in `pending` state. After 24h timeout, Temporal marks it declined.                                                                 |
| eph_priv lost client-side                                               | eph_priv is escrowed wrapped with user_KEK (ADR-001 exception (c)). If client loses local copy, can re-download and unwrap.                                                                                  |
| Participant records without consent (screen capture)                    | Out of scope for technical enforcement. Covered by terms of service + audit trail. The platform's guarantee is that server-side recording is impossible without client cooperation.                          |
| Playback pre-signed URL leak                                            | TTL = 5 minutes, scope = GET only, bound to specific object_ref. URL is useless without recDEK, which requires eph_priv (never leaves client).                                                               |
| Large-group recording storage explosion                                 | Per-participant recording. Audience in webinars don't record by default. Configurable per-tenant storage quotas.                                                                                             |
| Partial consent: how to exclude a participant's media                   | The recording client has all tracks (local + remote). Before encryption, it mutes the declining participant's tracks. The resulting recording contains only consenting participants.                         |
| Tenant admin cannot access recordings (participant-only DEK derivation) | Follow-up: L2 escrow. Store a copy of the recording encrypted under a DEK derived from L2 Transit (for tenant admin oversight). Tenant admin can derive with L2 but not with eph_priv (never leaves client). |

---

## 13. Open questions (for ADR / follow-up)

1. **L1-only vs L1+L2 escrow**: This design uses participant-only key derivation (recDEK = DHKE(eph_priv, other_eph_pub)). An alternative is L2 escrow: store a copy of the recording encrypted under a DEK derived from L2 Transit (for tenant admin oversight). **Decision needed**: L1-only (stricter) or L1+L2 escrow (tenant admin access)? (Recommendation: L1-only for v1, L2 escrow as opt-in per tenant.)

2. **Multi-participant recording reconciliation (Option B)**: In a group session, each participant records their own POV. Should the platform offer a "reconciled" recording (server-side merge of multiple angles)? This would require the server to decrypt and re-encode, which breaks the server-side non-guarantee. **Recommendation**: no server-side reconciliation. Each participant's recording is a separate artifact. Client-side tools can merge if needed.

3. **Transcription**: If a participant consents to recording, should the platform offer AI transcription (via P runtime)? The transcript is derived from the recording (which the client holds). The client could send the recording to P for transcription under a consent gate. **Recommendation**: follow-up ticket. Transcription is a separate artifact with its own consent.

4. **Real-time recording indicator**: Should participants be notified that recording is in progress? **Recommendation**: yes. Socket.IO event `recordingStarted` / `recordingStopped` fanned out to all peers. UI shows a recording indicator. This is a UX requirement, not a security requirement (the server can't prevent client-side screen capture).

---

## 14. Doc map

| Doc                                | Owns                                                                   |
| ---------------------------------- | ---------------------------------------------------------------------- |
| This file (`session-recording.md`) | Recording capture, encryption, storage, playback, consent flow, proto. |
| `webrtc-sfu.md`                    | SFU + L1 E2EE guarantee (why server can't record).                     |
| `webrtc-group.md` §6               | Group E2EE, multi-party consent model.                                 |
| `security.md` §5                   | Disclosure rule (per-artifact consent).                                |
| `crypto-layers.md`                 | L1-L4 key hierarchy, SRK→recDEK derivation.                            |
| `temporal-workflows.md` §1.6, §1.8 | Live session lifecycle, recording disclosure saga.                     |
| `design-patterns.md` §1.5          | Valet Key pattern for pre-signed URLs.                                 |
| `operations.md`                    | SeaweedFS deployment, self-hosted topology.                            |

---

_Last updated: 2026-09-22_
