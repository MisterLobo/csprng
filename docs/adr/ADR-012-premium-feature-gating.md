# ADR-012: Premium Feature Gating (Paywall)

- **Status:** proposed
- **Tags:** backend, frontend, payment, access-control
- **Date:** 2026-09-07

## Context

The platform needs to gate certain features (e.g., session recording playback, analytics, AI insights) behind a paywall. Free users can use basic features; paid subscribers unlock premium capabilities.

### Example Feature Tiers

| Feature                    | Free | Basic | Premium |
| -------------------------- | ---- | ----- | ------- |
| Join live sessions         | ✅   | ✅    | ✅      |
| Session recording playback | ❌   | ❌    | ✅      |
| AI-generated transcripts   | ❌   | ✅    | ✅      |
| Analytics dashboard        | ❌   | ❌    | ✅      |
| Priority support           | ❌   | ❌    | ✅      |
| Custom branding            | ❌   | ✅    | ✅      |
| Team management            | ❌   | ❌    | ✅      |

### Questions to Answer

1. **What is the pricing model?** Per-seat, per-org, usage-based, or feature-tier flat rate?
2. **How is entitlement checked?** At request time, cached, middleware-gated?
3. **How is access enforced?** Feature flags, role checks, middleware?
4. **How is the paywall presented?** Inline upgrade prompts, redirect to checkout?
5. **How are recordings protected?** Signed URLs, DRM, token-gated playback?

This ADR designs the feature gating system.

---

## Decision

### 1. Pricing Model: Per-Org Tiered Subscription

**Chosen model: Per-organization tiered subscription (Kill Bill)**

```
Plans:
├── Free       ($0/org/month)
│   ├── Up to 3 providers
│   └── Basic features only
├── Pro        ($49/org/month)
│   ├── Up to 15 providers
│   └── Premium features
└── Enterprise (custom)
    └── Unlimited + SLA + SSO
```

**Why per-org (not per-seat):**

- B2B2C model: orgs (clinics, tutoring centers) subscribe, not individual providers
- Simpler billing, predictable MRR
- Org admin assigns licenses to providers within org

**Why tiered flat-rate (not usage-based):**

- Predictable costs for orgs
- Easier to implement with Kill Bill
- Industry standard for B2B SaaS (Calendly, Zoom, etc.)

---

### 2. Feature Flag System

#### 2.1 Flag Definition

```go
type FeatureFlag string

const (
    FlagLiveSessions      FeatureFlag = "live_sessions"        // All tiers
    FlagRecordings        FeatureFlag = "recordings"          // Premium only
    FlagTranscripts       FeatureFlag = "transcripts"         // Basic+ (verify)
    FlagAnalytics         FeatureFlag = "analytics"           // Premium only
    FlagPrioritySupport   FeatureFlag = "priority_support"    // Premium only
    FlagCustomBranding    FeatureFlag = "custom_branding"     // Pro only
    FlagTeamManagement    FeatureFlag = "team_management"    // Premium only
    FlagApiAccess         FeatureFlag = "api_access"         // Enterprise only
)
```

#### 2.2 Plan Capability Matrix

```go
type PlanCapabilities struct {
    LiveSessions      bool
    Recordings        bool
    Transcripts       bool
    Analytics         bool
    PrioritySupport   bool
    CustomBranding    bool
    TeamManagement    bool
    ApiAccess         bool
    MaxProviders      int
    MaxStorageGB      int
}

var PlanMatrix = map[SubscriptionTier]PlanCapabilities{
    Free: {
        LiveSessions:    true,
        Recordings:       false,
        Transcripts:      false,
        Analytics:        false,
        PrioritySupport:  false,
        CustomBranding:   false,
        TeamManagement:   false,
        ApiAccess:        false,
        MaxProviders:     3,
        MaxStorageGB:     5,
    },
    Pro: {
        LiveSessions:     true,
        Recordings:       true,
        Transcripts:      true,
        Analytics:        true,
        PrioritySupport:  false,
        CustomBranding:   true,
        TeamManagement:   true,
        ApiAccess:        false,
        MaxProviders:     15,
        MaxStorageGB:     100,
    },
    Enterprise: {
        LiveSessions:     true,
        Recordings:       true,
        Transcripts:      true,
        Analytics:        true,
        PrioritySupport:  true,
        CustomBranding:   true,
        TeamManagement:   true,
        ApiAccess:        true,
        MaxProviders:     -1, // unlimited
        MaxStorageGB:     1000,
    },
}
```

---

### 3. Entitlement Checking

#### 3.1 Check Strategy: Middleware + Cached

**Every API request that touches a gated feature goes through entitlement middleware:**

```
Request → Middleware → Check Entitlement Cache → ✅ Allow / ❌ 402 Upgrade Required
                                      ↓ (cache miss)
                              Fetch from Kill Bill → Update Cache → Decision
```

**Cache layer:** Redis, TTL 5 minutes (balance freshness vs performance)

**Cache key:** `entitlement:{org_id}:{feature_flag}`

#### 3.2 Entitlement Service

```go
type EntitlementService interface {
    // CheckFeature checks if org has access to a specific feature
    CheckFeature(ctx context.Context, orgID string, flag FeatureFlag) (bool, error)

    // CheckAllFeatures returns all features enabled for org (for UI to show/hide)
    CheckAllFeatures(ctx context.Context, orgID string) (PlanCapabilities, error)

    // GetPlan returns current subscription plan for org
    GetPlan(ctx context.Context, orgID string) (SubscriptionTier, error)
}

type EntitlementMiddleware struct {
    entitlementService EntitlementService
    featureFlags      []FeatureFlag  // flags that require this middleware
}
```

#### 3.3 Kill Bill Integration

Kill Bill stores subscriptions with custom fields for plan metadata:

```json
// Kill Bill account custom fields
{
  "org_id": "org_abc123",
  "plan_tier": "pro",
  "max_providers": "15",
  "features": "recordings,transcripts,analytics,custom_branding,team_management"
}
```

Entitlement service reads from Kill Bill, caches result.

---

### 4. Paywall UX

#### 4.1 API Response: 402 Payment Required

When a free/basic user tries to access a premium feature:

```json
// HTTP 402 Upgrade Required
{
  "error": "premium_feature_required",
  "message": "This feature requires a Pro subscription",
  "feature": "recordings",
  "current_plan": "free",
  "upgrade_to": "pro",
  "upgrade_url": "/billing/upgrade?feature=recordings",
  "plans": [
    {"tier": "pro", "price": 49, "features": ["recordings", "transcripts", ...]},
    {"tier": "enterprise", "price": "custom", "features": [...]}
  ]
}
```

#### 4.2 Frontend Paywall Components

**Option A: Inline Upgrade Prompt (Recommended for recordings)**

```
┌─────────────────────────────────────────────┐
│ 🔒 Session Recording                         │
│                                             │
│ Upgrade to Pro to watch past sessions       │
│                                             │
│ [$49/mo] [Start Free Trial]                │
│                                             │
│ ✓ Session recordings                        │
│ ✓ AI transcripts                           │
│ ✓ Advanced analytics                        │
└─────────────────────────────────────────────┘
```

**Option B: Modal Paywall (for rich features like analytics)**

Modal appears when user clicks analytics tab:

- Shows feature preview (blurred dashboard)
- Explains value proposition
- Two CTAs: "Upgrade" or "Start Trial"

**Option C: Soft Gating (for some features)**

Show feature in UI but disabled with tooltip:

- "Available on Pro plan — $49/mo"
- Clicking opens upgrade flow

#### 4.3 Upgrade Flow

```
User clicks "Upgrade" → /billing/upgrade?feature=recordings
                        ↓
               Kill Bill checkout session
                        ↓
               Success → Webhook updates entitlement cache
                        ↓
               Redirect back with unlocked feature
```

---

### 5. Recording Playback Protection

Recordings are E2EE-protected: clients encrypt before upload, server never sees plaintext (see ADR-001). Playback requires:

1. **Entitlement check** — user must have Premium
2. **Access to encrypted blob** — signed S3 URL (same as before)
3. **Decryption key** — held by client, never sent to server

The server verifies entitlement before returning anything.

#### 5.1 Playback Flow with E2EE

```
1. User requests: GET /api/v1/recordings/{id}/playback
2. Backend checks entitlement (org has Premium)
3. If entitled:
   a. Fetch recording metadata (StorageKey, encrypted key bundle)
   b. Generate pre-signed S3 URL (expires in 1 hour)
   c. Return { signedURL, encryptedKeyBundle } to client
4. Client:
   a. Downloads encrypted blob from signed URL
   b. Decrypts using keys from key bundle (client-side)
   c. Decodes and plays video
```

**Key point:** Server never handles plaintext recording data. The `encryptedKeyBundle` contains the E2EE key material encrypted under the user's key (per ADR-001), which only the client can decrypt.

#### 5.2 API Response

```json
// GET /api/v1/recordings/{id}/playback
// 200 OK (entitled)
{
  "recording_id": "rec_abc123",
  "expires_at": "2026-09-07T15:00:00Z",
  "playback_url": "https://s3...signed...",
  "encrypted_key_bundle": "<base64-encoded key material>",
  "mime_type": "video/webm",
  "duration_seconds": 3600
}

// 402 Upgrade Required (not entitled)
{
  "error": "premium_feature_required",
  "feature": "recordings",
  "upgrade_url": "/billing/upgrade?feature=recordings"
}
```

#### 5.3 Signed URL with Expiry

**Signed URL generation:**

```go
func (s *RecordingService) GetPlaybackURL(ctx context.Context, orgID, recordingID string) (*PlaybackResponse, error) {
    // 1. Check entitlement
    entitled, err := s.entitlement.CheckFeature(ctx, orgID, FlagRecordings)
    if err != nil || !entitled {
        return nil, ErrPremiumFeatureRequired
    }

    // 2. Get recording metadata
    rec, err := s.repo.GetRecording(ctx, recordingID)
    if err != nil {
        return nil, err
    }

    // 3. Verify org owns this recording
    if rec.OrgID != orgID {
        return nil, ErrNotFound  // Don't leak existence
    }

    // 4. Generate signed URL (1 hour expiry)
    signedURL, err := s.storage.PresignGet(rec.StorageKey, 1*time.Hour)
    if err != nil {
        return nil, err
    }

    // 5. Return playback info (client decrypts key bundle)
    return &PlaybackResponse{
        RecordingID:       rec.ID,
        ExpiresAt:        time.Now().Add(1 * time.Hour),
        PlaybackURL:      signedURL,
        EncryptedKeyBundle: rec.EncryptedKeyBundle,  // E2EE key material
        MimeType:         rec.MimeType,
        DurationSeconds:   rec.DurationSeconds,
    }, nil
}
```

#### 5.4 Access Logging

All playback requests are logged for audit:

```sql
recording_access_log
├── id              UUID PK
├── recording_id    TEXT NOT NULL
├── org_id         TEXT NOT NULL
├── user_id        TEXT NOT NULL
├── accessed_at     TIMESTAMPTZ NOT NULL
└── ip_address     INET
```

#### 5.5 Security Properties

| Property            | How Enforced                                   |
| ------------------- | ---------------------------------------------- |
| **Confidentiality** | E2EE — server cannot read recording            |
| **Entitlement**     | Signed URL only issued after entitlement check |
| **Expiry**          | Signed URLs expire (1hr) to limit shared links |
| **Audit**           | All playback requests logged                   |
| **Key isolation**   | Server never sees decryption keys              |

#### 5.6 Watermarking (Future Enhancement)

For sensitive content (legal, medical), add visible watermark:

- Watermark applied **client-side** before encryption (not server-side)
- User email/ID or session ID burned into video frames
- Server never processes plaintext video

---

### 6. Data Model Additions

#### 6.1 Subscription Tables (Platform Schema)

```sql
-- Platform-level subscription record
CREATE TABLE platform.subscriptions (
    org_id              TEXT PRIMARY KEY,
    kill_bill_account   TEXT NOT NULL,
    kill_bill_subscription TEXT TEXT NOT NULL,
    tier                TEXT NOT NULL,  -- 'free' | 'pro' | 'enterprise'
    status              TEXT NOT NULL,  -- 'active' | 'cancelled' | 'past_due'
    current_period_end  TIMESTAMPTZ NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Feature usage tracking (for limits)
CREATE TABLE platform.feature_usage (
    org_id          TEXT NOT NULL,
    feature         TEXT NOT NULL,
    usage_value     BIGINT NOT NULL DEFAULT 0,
    usage_unit      TEXT NOT NULL,  -- 'providers' | 'storage_gb' | 'sessions'
    period_start    TIMESTAMPTZ NOT NULL,
    period_end      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (org_id, feature, period_start)
);

-- Entitlements cache (local cache backup, Redis primary)
CREATE TABLE platform.entitlements_cache (
    org_id      TEXT PRIMARY KEY,
    features    JSONB NOT NULL,  -- cached PlanCapabilities
    cached_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

#### 6.2 Recording Tables

```sql
-- Already exists per ADR-010 (object storage reference)
-- ADD:
ALTER TABLE tenant_{tid}.recordings
    ADD COLUMN requires_premium BOOLEAN NOT NULL DEFAULT true;
```

---

## Consequences

### Positive

1. **Clear feature tiering:** Users understand what's behind paywall
2. **Scalable entitlement checks:** Cached, middleware-enforced, no repeated DB hits
3. **Kill Bill integration:** Existing payment infra reused for subscriptions
4. **Signed URL protection:** Recordings only accessible to entitled users, expiring links
5. **Audit trail:** All playback requests logged

### Negative

1. **Cache invalidation lag:** Up to 5 minutes between plan change and feature unlock/lock
2. **Kill Bill dependency:** Entitlement relies on Kill Bill being available
3. **Signed URL is not DRM:** User can share URL before expiry; watermarking mitigates
4. **Complexity:** Feature flags + entitlement service + cache = additional system to maintain

### Future Enhancements

| Feature                 | Description                                            |
| ----------------------- | ------------------------------------------------------ |
| Usage-based billing     | Track actual usage (minutes recorded) beyond flat tier |
| Metered billing         | "Pay per recording view" model                         |
| Freemium trial          | 14-day Pro trial for new orgs                          |
| Feature-based add-ons   | Add individual features beyond base plan               |
| Group/org license tiers | Different caps per sub-org                             |

---

## References

- [ADR-001: E2EE Key Hierarchy](ADR-001-e2ee-key-hierarchy.md) — E2EE encryption of recordings, key bundle structure
- [ADR-007: Booking and Scheduling Engine](ADR-007-booking-scheduling-engine.md) — Kill Bill integration used here
- [ADR-010: Object Storage](ADR-010-object-storage.md) — Recording storage
- [ADR-004: RBAC and RLS](ADR-004-rbac-rls.md) — Org-level access control foundation
- [Kill Bill Subscription Documentation](https://docs.killbill.io/latest/subscriptions.html)

---

## Deferred

| Item                          | Owner | Blocking | Notes                                                   |
| ----------------------------- | ----- | -------- | ------------------------------------------------------- |
| Usage-based billing model     | G     | No       | Flat-rate sufficient for v1                             |
| Freemium trial implementation | G     | No       | Can add 14-day trial later                              |
| DRM for recordings            | G     | No       | Signed URLs + watermarking sufficient for v1            |
| Per-seat licensing            | G     | No       | Per-org model for B2B; per-seat for consumer tier later |
| Feature flag admin UI         | G     | No       | Can manage via config YAML initially                    |
