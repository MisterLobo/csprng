# ADR-013: Document Signing (E-Signature)

- **Status:** proposed
- **Tags:** backend, compliance, security, integration
- **Date:** 2026-09-07

## Context

The platform handles sensitive documents requiring legally binding e-signatures:

- Client intake forms (PII-containing)
- Consent agreements
- Legal consultation documents
- Business contracts

These require:

- ESIGN/UETA compliance (US)
- eIDAS compliance (EU)
- Full audit trail (who signed, when, from where)
- Tenant isolation (per-org signing data)
- Self-hosted (data sovereignty)

### Candidates Under Evaluation

| Tool          | License            | Verified | Stars | Self-Hosted  | ESIGN | eIDAS    | Audit Trail | PDF LTV     | API     |
| ------------- | ------------------ | -------- | ----- | ------------ | ----- | -------- | ----------- | ----------- | ------- |
| **DocuSeal**  | AGPL-3.0           | ✅       | 14.9k | ✅ Docker    | ✅    | ✅ (SES) | ✅          | via @libpdf | REST    |
| **OpenSign**  | AGPL-3.0           | ✅       | 7.0k  | ✅ Docker    | ✅    | ❌       | ✅          | ❌          | REST    |
| **EU DSS**    | LGPL-2.1           | ✅       | 1.0k  | ✅ Java lib  | ✅    | ✅       | ✅          | ✅          | Library |
| **LibreSign** | AGPL-3.0           | ✅       | 804   | ✅ Nextcloud | ✅    | ✅       | ✅          | ✅          | REST    |
| **PDFSigner** | GPLv3 + Commercial | ⚠️       | 77    | ✅ Go/API    | ✅    | ✅       | ✅          | ✅          | REST    |

**License Notes:**

- **PDFSigner:** Dual license (GPLv3 + Commercial). GPLv3 has copyleft implications — modifications must be open-sourced. Commercial license required for proprietary use. **Legal review needed before adoption.**

---

## Decision

### Chosen: DocuSeal (Primary) + OpenSign (Alternative)

**Primary: DocuSeal**

- Highest GitHub stars (14.9k) — most community trust
- Most active development
- Full eIDAS targeting (SES)
- Docker-ready, AGPL
- Modern stack (Next.js, Prisma)

**Alternative: OpenSign**

- Better API-first design
- OTP verification for guest signers
- Templates built-in
- Good choice if API integration is priority

**Library: EU DSS** (for advanced crypto needs)

- When eIDAS QES or PAdES LTV required
- Library, not full platform
- Use alongside DocuSeal/OpenSign for specific flows

### Not Selected

| Tool      | Reason                                             |
| --------- | -------------------------------------------------- |
| LibreSign | Requires Nextcloud — adds complexity               |
| PDFSigner | Dual license (GNU/commercial) — compliance concern |

---

## Platform Integration

### 1. Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                     Platform (per tenant)                    │
│  ┌─────────────┐    ┌──────────────┐    ┌───────────────┐  │
│  │   OpenBao   │    │  DocuSeal/   │    │   Audit Log   │  │
│  │  (key store)│    │  OpenSign    │    │  (tenancy)    │  │
│  └─────────────┘    └──────────────┘    └───────────────┘  │
└─────────────────────────────────────────────────────────────┘
```

**Signing keys stored in OpenBao** — not in DocuSeal/OpenSign internal storage.

### 2. Tenant Isolation

Two options:

**Option A: Single DocuSeal + Multi-Tenant Namespaces** (Recommended)

```
DocuSeal instance (single deploy)
├── Org A workspace (isolated documents, signers, audit)
├── Org B workspace
└── Org C workspace
```

- Simpler ops
- DocuSeal supports workspaces

**Option B: Per-Org DocuSeal Instances**

```
DocuSeal (org_a.example.com)
DocuSeal (org_b.example.com)
DocuSeal (org_c.example.com)
```

- Harder isolation
- Higher infra cost
- Use when strict data residency required

### 3. Key Management

**Current:** OpenBao running with `-dev-tls`

**For signing:**

```go
// Use OpenBao for key storage, not DocuSeal's internal keys
type SigningKeyManager struct {
    vault *vault.Client
}

func (s *SigningKeyManager) GetSigningKey(orgID string) ([]byte, error) {
    // Fetch signing key from OpenBao PKI backend
    secret, err := s.vault.Get(fmt.Sprintf("pki/sign/%s", orgID))
    return secret.PrivateKey, err
}
```

### 4. API Integration

```go
// Platform service wraps DocuSeal API
type SigningService struct {
    docuseal   *docuseal.Client
    entitlement EntitlementService  // from ADR-012
    vault      *vault.Client
}

func (s *SigningService) SendForSignature(ctx context.Context, req *SignRequest) (*SignResponse, error) {
    // 1. Check entitlement (premium feature?)
    entitled, err := s.entitlement.CheckFeature(ctx, req.OrgID, "document_signing")
    if err != nil || !entitled {
        return nil, ErrPremiumFeatureRequired
    }

    // 2. Upload document to DocuSeal
    doc, err := s.docuseal.Documents.Create(&docuseal.CreateDocumentInput{
        Title: req.Title,
        File:  req.PDFBlob,
    })

    // 3. Create signing request
    signReq, err := s.docuseal.SigningRequests.Create(doc.ID, &docuseal.CreateSigningRequestInput{
        Signers:           req.Signers,
        Message:           req.Message,
        SendAt:            req.SendAt,
        ExpiresAt:         req.ExpiresAt,
        SigningOrder:      req.Ordered ? "sequential" : "parallel",
    })

    // 4. Log audit event
    s.audit.Log(ctx, &AuditEvent{
        Action:    "document.sent_for_signature",
        OrgID:     req.OrgID,
        DocumentID: doc.ID,
        Signers:   req.Signers,
    })

    return &SignResponse{
        SigningRequestID: signReq.ID,
        SigningURL:      signReq.SigningUrl,
    }, nil
}
```

### 5. Webhook for Completion

```go
// DocuSeal/OpenSign webhook handler
func (h *WebhookHandler) HandleDocuSeal(w http.ResponseWriter, r *http.Request) {
    var event docuseal.WebhookEvent
    json.NewDecoder(r.Body).Decode(&event)

    switch event.Type {
    case "document.completed":
        // Document fully signed — trigger next workflow
        h.workflow.Signal(ctx, "document:signed:"+event.DocumentID, nil)

        // Update audit log
        h.audit.Log(ctx, &AuditEvent{
            Action:     "document.completed",
            DocumentID: event.DocumentID,
            SignedAt:   event.CompletedAt,
        })

    case "document.rejected":
        // Signer rejected — notify sender
        h.notify.Reject(ctx, event.DocumentID, event.RejectedBy)

    case "document.expired":
        // Expire the signing request
        h.audit.Log(ctx, &AuditEvent{
            Action:     "document.expired",
            DocumentID: event.DocumentID,
        })
    }
}
```

---

## Comparison Detail

### DocuSeal vs OpenSign

| Aspect                  | DocuSeal                    | OpenSign         |
| ----------------------- | --------------------------- | ---------------- |
| **Stars**               | 14.9k                       | 7.0k             |
| **Stack**               | Next.js, Prisma, PostgreSQL | Node.js, MongoDB |
| **eIDAS**               | ✅ SES target               | ❌               |
| **Templates**           | ✅                          | ✅               |
| **OTP verification**    | ❌                          | ✅               |
| **API**                 | REST                        | REST             |
| **Webhook support**     | ✅                          | ✅               |
| **Embedded signing**    | ✅                          | ✅               |
| **Active development**  | Very active                 | Active           |
| **Compliance maturity** | Targeting full eIDAS        | ESIGN-focused    |

### When to Use Which

| Scenario                   | Recommendation |
| -------------------------- | -------------- |
| EU clients, eIDAS needed   | DocuSeal       |
| US-only, API-first         | OpenSign       |
| ESIGN-only, OTP for guests | OpenSign       |
| Advanced PAdES/LTV         | EU DSS library |
| Complex signing workflows  | DocuSeal       |

---

## Compliance Properties

### ESIGN Act Requirements

| Requirement                           | How Met                                |
| ------------------------------------- | -------------------------------------- |
| **Intent to sign**                    | Click-to-sign, signing ceremony        |
| **Consent to conduct electronically** | Consent checkbox on document           |
| **Attribution**                       | Signed by email, IP logged             |
| **Record retention**                  | Completed docs stored with audit trail |

### eIDAS Requirements (for EU)

| Requirement                              | How Met (DocuSeal)                    |
| ---------------------------------------- | ------------------------------------- |
| **SES (Simple Electronic Signature)**    | ✅ DocuSeal targets                   |
| **AdES (Advanced Electronic Signature)** | Future roadmap                        |
| **QES (Qualified Electronic Signature)** | Requires HSM + EU Trust List provider |
| **Audit trail**                          | Timestamps, signer events             |
| **Long-term validity (LTV)**             | PAdES via @libpdf (DocuSeal)          |

### For QES: EU DSS

If EU-qualified signatures required:

- Use **EU DSS library** alongside DocuSeal
- Sign with HSM-backed keys (OpenBao PKI)
- Validate against EU Trusted List

### License Compliance

| Tool          | License            | Copyleft                            | Commercial Use                                        | Status          |
| ------------- | ------------------ | ----------------------------------- | ----------------------------------------------------- | --------------- |
| **DocuSeal**  | AGPL-3.0           | Network use triggers source sharing | Requires commercial license for proprietary SaaS      | ✅ Clear        |
| **OpenSign**  | AGPL-3.0           | Network use triggers source sharing | Requires commercial license for proprietary SaaS      | ✅ Clear        |
| **EU DSS**    | LGPL-2.1           | Link-only (weaker)                  | Can use in proprietary software if linked dynamically | ✅ Clear        |
| **LibreSign** | AGPL-3.0           | Network use triggers source sharing | Requires commercial license for proprietary SaaS      | ✅ Clear        |
| **PDFSigner** | GPLv3 + Commercial | Full copyleft                       | Commercial license needed for proprietary use         | ⚠️ Legal review |

**AGPL-3.0 Note:** If we deploy DocuSeal/OpenSign as a network service, AGPL requires us to provide source code to users (or offer source code to network users). This is satisfied if we:

1. Ship the AGPL-licensed signing service
2. Provide a way for users to get the source (e.g., a link to our GitHub repo)

**Recommended:** Use DocuSeal or OpenSign with source available. If building proprietary features on top, obtain commercial license or use EU DSS (LGPL, weaker copyleft).

---

## Data Model Additions

```sql
-- Tenant schema: signing requests
CREATE TABLE tenant_{tid}.signing_requests (
    id                  UUID PRIMARY KEY,
    provider_doc_id     TEXT NOT NULL,  -- DocuSeal/OpenSign ID
    title               TEXT NOT NULL,
    status              TEXT NOT NULL,   -- pending, completed, rejected, expired
    ordered             BOOLEAN NOT NULL DEFAULT false,
    expires_at          TIMESTAMPTZ,
    completed_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.signing_requests (provider_doc_id);
CREATE INDEX ON tenant_{tid}.signing_requests (status, created_at);

-- Audit log for signatures
CREATE TABLE tenant_{tid}.signature_audit (
    id                UUID PRIMARY KEY,
    signing_request_id UUID NOT NULL,
    action            TEXT NOT NULL,  -- sent, viewed, signed, rejected, completed
    actor_email       TEXT,
    actor_ip          INET,
    occurred_at       TIMESTAMPTZ NOT NULL,
    metadata          JSONB
);

CREATE INDEX ON tenant_{tid}.signature_audit (signing_request_id, occurred_at);
```

---

## Consequences

### Positive

1. **ESIGN-compliant** — legally binding signatures for US
2. **Self-hosted** — data sovereignty, no third-party risk
3. **API-driven** — integrable into platform workflows
4. **Audit trail** — full history of signing events
5. **Two options** — DocuSeal for compliance, OpenSign for API-first
6. **OpenBao integration** — keys stay in our HSM

### Negative

1. **No QES out of box** — EU DSS needed for qualified signatures
2. **PAdES LTV limited** — DocuSeal uses @libpdf (verify maturity)
3. **Dual-instance ops** — need to run/maintain signing service
4. **Webhook dependency** — must be reachable, requires HA setup

### Future Enhancements

| Feature                  | Notes                      |
| ------------------------ | -------------------------- |
| EU DSS for QES           | When EU expansion requires |
| Embedded signing widget  | Deeper UI integration      |
| Signing via OpenBao keys | HSM-backed signing keys    |
| Multi-language signing   | i18n support               |

---

## References

- [DocuSeal GitHub](https://github.com/documenso/documenso)
- [OpenSign GitHub](https://github.com/OpenSignLabs/OpenSign)
- [EU DSS](https://github.com/esig/dss)
- [ADR-001: E2EE Key Hierarchy](ADR-001-e2ee-key-hierarchy.md) — key management principles
- [ADR-012: Premium Feature Gating](ADR-012-premium-feature-gating.md) — entitlement integration

---

## Deferred

| Item                           | Owner | Blocking | Notes                                      |
| ------------------------------ | ----- | -------- | ------------------------------------------ |
| QES/eIDAS qualified signatures | G     | No       | EU expansion later; EU DSS ready           |
| Embedded signing widget        | G     | No       | DocuSeal supports; evaluate UX             |
| OpenBao PKI integration        | G     | No       | Currently using `-dev-tls`; full PKI later |
| Multi-language signing         | G     | No       | i18n for EU clients                        |
| PAdES LTV verification         | G     | No       | Verify @libpdf maturity for legal docs     |
