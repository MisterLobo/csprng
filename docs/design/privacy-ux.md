# CSPRNG Platform Privacy UX Decisions

> Design rationale for privacy-preserving UX patterns in the CSPRNG booking marketplace

---

## Table of Contents

1. [Guiding Principles](#1-guiding-principles)
2. [Identity Revelation Strategy](#2-identity-revelation-strategy)
3. [OPAQUE Authentication UX](#3-opaque-authentication-ux)
4. [Blind Indexing for Search](#4-blind-indexing-for-search)
5. [End-to-End Encryption UX](#5-end-to-end-encryption-ux)
6. [Anonymized Review System](#6-anonymized-review-system)
7. [Temporal Saga Privacy](#7-temporal-saga-privacy)
8. [Admin Console Privacy](#8-admin-console-privacy)
9. [Error & Edge States](#9-error--edge-states)
10. [Accessibility Considerations](#10-accessibility-considerations)

---

## 1. Guiding Principles

### Privacy-First Design Philosophy

The CSPRNG platform applies privacy-by-design principles inspired by:

1. **Data minimization**: Collect only what is necessary for each transaction
2. **Consent-gated revelation**: Identity is revealed progressively based on relationship stage
3. **Zero-knowledge proofs**: Server operations that cannot decrypt user data
4. **Fail-safe defaults**: Privacy protections are on by default, not opt-in

### The Privacy-Trust Connection

```
┌─────────────────────────────────────────────────────────────────┐
│  PRIVACY VISIBILITY → USER TRUST → PLATFORM ADOPTION            │
│                                                                  │
│  When users see:               They feel:                       │
│  • "Search encrypted"          • Safe to search                 │
│  • "Identity protected"        • Safe to book                   │
│  • "E2EE messages"            • Safe to communicate            │
│  • "Admin cannot see data"     • Safe to share PII              │
└─────────────────────────────────────────────────────────────────┘
```

### Decision Framework

For every UI element, we ask:

| Question                  | Rationale                                   |
| ------------------------- | ------------------------------------------- |
| Does this expose PII?     | Minimize identity exposure                  |
| Is consent required?      | Progressive revelation principle            |
| Can this be done locally? | Keep data on device when possible           |
| What's the failure mode?  | Privacy protection must fail safely         |
| Can we anonymize?         | Aggregate or hash when full data not needed |

---

## 2. Identity Revelation Strategy

### Progressive Identity Disclosure

The core privacy pattern is **consent-gated identity revelation**:

```
DISCOVERY
    │
    │  Provider shown as: "Certified Math Tutor #a7x9k2"
    │  No name, photo, or contact
    │
    ▼
BOOKING CONFIRMED
    │
    │  Provider shown as: "Sarah Chen"
    │  Photo: revealed
    │  Contact: partially revealed
    │
    ▼
24 HOURS BEFORE SESSION
    │
    │  Full contact details revealed
    │  Meeting link shared
    │
    ▼
SESSION COMPLETED
    │
    │  Review system activated
    │  Anonymized feedback
    │
    ▼
RELATIONSHIP ESTABLISHED
    │
    │  Future bookings show identity by default
    │  (unless user opts for anonymous mode)
```

### Rationale for Each Stage

| Stage      | Data Revealed                  | Rationale                          |
| ---------- | ------------------------------ | ---------------------------------- |
| Discovery  | Blind ID, specialization, rate | Sufficient for comparison shopping |
| Booking    | Real name, photo               | Required for session preparation   |
| 24h before | Contact, meeting link          | Required for logistics             |
| Completed  | Review system                  | Consent for feedback               |
| Ongoing    | Default identity               | Relationship established           |

### Privacy Indicators in UI

Every page shows a **privacy context banner** when identity is protected:

```
┌─ Privacy Shield ─────────────────────────────────────────────┐
│ 👁️ You're viewing an anonymous profile                        │
│    Real identity protected until booking confirmed             │
└───────────────────────────────────────────────────────────────┘
```

### Reversibility

Users can **opt for enhanced privacy** even after relationship established:

- Toggle: "Show anonymous identity to clients"
- Applies to all future bookings
- Does not affect past bookings (immutable)

---

## 3. OPAQUE Authentication UX

### The Privacy Problem with Passwords

Traditional password auth has a fundamental privacy flaw:

```
Traditional (BROKEN):
  User types password → Server receives password → Server verifies → Session created
                         ↑
                    Server knows your password!

OPAQUE (CORRECT):
  User types password → Client computes proof → Server verifies proof → Session created
                        ↑
                    Server receives ONLY proof, not password!
```

### UX Flow for OPAQUE

```
┌──────────────────────────────────────────────────────────────┐
│                                                              │
│  1. User enters passphrase                                   │
│     ┌────────────────────────────────────────────┐          │
│     │ ●●●●●●●●●●●●●●                              │          │
│     │ Passphrase                                 │          │
│     └────────────────────────────────────────────┘          │
│                                                              │
│  2. Client-side: "Preparing secure login..."                 │
│     • Salt fetched from server (public)                      │
│     • OPAQUE credential computed locally                    │
│     • Server NEVER sees plaintext passphrase                │
│                                                              │
│  3. Proof sent to server                                    │
│     • Server verifies without knowing password              │
│     • If valid: session token issued                         │
│     • If invalid: generic "Authentication failed"          │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### UX Design Decisions

| Decision                           | Rationale                                  |
| ---------------------------------- | ------------------------------------------ |
| Show "Preparing secure login..."   | Explains the extra time (OPAQUE is slower) |
| Generic error messages             | Prevents account enumeration attacks       |
| No "email sent" on forgot password | Would reveal if account exists             |
| Passkey as primary option          | No password to manage, more private        |

### Passkey UX

Passkeys provide **maximum privacy with maximum usability**:

```
┌──────────────────────────────────────────────────────────────┐
│                                                              │
│  Sign in with Passkey                                        │
│  ┌────────────────────────────────────────────┐             │
│  │  [ Passkey Icon ]                          │             │
│  │  Use your device's security key            │             │
│  └────────────────────────────────────────────┘             │
│                                                              │
│  ✓ Never sends password to server                           │
│  ✓ No password to forget                                    │
│  ✓ Protected by device biometrics                           │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### Recovery Flow

Password recovery in OPAQUE is **different from traditional**:

```
Traditional Recovery: "Reset your password"
  → Email link → New password → Old data accessible

OPAQUE Recovery: "Restore your identity"
  → Recovery Kit required → Re-enroll credentials
  → Old data: DECRYPTED with new key (if E2EE keys involved)
  → User choice: which data to re-link
```

The "Forgot passphrase?" link leads to recovery kit restoration, NOT password reset. This is intentional — it prevents account takeover via email.

---

## 4. Blind Indexing for Search

### The Search Privacy Problem

```
Traditional Search (LEAKY):
  User searches "Math tutor near downtown"
  → Server sees query
  → Server learns: user needs math tutoring, location
  → Server can track/search history

Blind Index Search (PRIVATE):
  User searches "Math tutor near downtown"
  → Browser hashes query with salt: HASH(query + salt)
  → Server sees: HASH_VALUE
  → Server cannot determine what was searched
```

### How Blind Indexing Works

```
┌──────────────────────────────────────────────────────────────┐
│ INDEX CREATION (offline, by data owner)                      │
│                                                              │
│  "Math Tutor" + salt → SHA256 → index_a1b2c3d                │
│  "Spanish Lessons" + salt → SHA256 → index_e5f6g7h           │
│  "Career Coach" + salt → SHA256 → index_i9j0k1l              │
│                                                              │
│  These indexes are stored in the searchable database          │
└──────────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────────┐
│ SEARCH EXECUTION                                              │
│                                                              │
│  Consumer types: "Math Tutor"                                │
│  Browser hashes: HASH("Math Tutor" + salt) = index_a1b2c3d  │
│  Server query: WHERE index = 'a1b2c3d'                       │
│  Server sees: index_a1b2c3d                                  │
│  Server doesn't know: what was searched                     │
└──────────────────────────────────────────────────────────────┘
```

### UX for Blind Index Search

The search experience must **communicate privacy** without explaining crypto:

```
┌─ Privacy Notice ─────────────────────────────────────────────┐
│ 🔒 Your search is encrypted                                   │
│    Providers cannot see what you're looking for              │
└──────────────────────────────────────────────────────────────┘
```

### Filter Privacy

Filters are bundled with search and encrypted together:

```
Search: "career coach"
  + Filters: {price: "$50-100", rating: "4+", availability: "this week"}
  → All encrypted as single bundle
  → Server cannot see which filters were applied
```

### Mobile UX Considerations

On mobile, privacy notices are **condensed but present**:

```
+---------------------------+
| 🔒 Encrypted search       |
+---------------------------+
| [🔍 Search services...]   |
+---------------------------+
```

---

## 5. End-to-End Encryption UX

### E2EE in Booking Context

E2EE protects **message content** between provider and consumer:

```
┌──────────────────────────────────────────────────────────────┐
│ WITHOUT E2EE (Platform can read):                            │
│                                                              │
│  Consumer → [PLAINTEXT] → Platform → [PLAINTEXT] → Provider  │
│                         ↑                                   │
│                    Platform sees everything                │
└──────────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────────┐
│ WITH E2EE (Platform cannot read):                            │
│                                                              │
│  Consumer → [CIPHERTEXT] → Platform → [CIPHERTEXT] → Provider│
│                         ↓                                   │
│                    Platform stores ciphertext only          │
│                    Cannot decrypt without session key        │
└──────────────────────────────────────────────────────────────┘
```

### E2EE Status Indicators

Every E2EE-protected element shows a **lock badge**:

| Badge | Meaning              | User Action                          |
| ----- | -------------------- | ------------------------------------ |
| 🔐    | End-to-end encrypted | Content visible only to participants |
| 🔒    | At-rest encrypted    | Platform can decrypt if needed       |
| ✓     | Verified             | Identity confirmed via passkey/cert  |

### UX for E2EE Messaging

```
┌──────────────────────────────────────────────────────────────┐
│ MESSAGES (E2EE)                          [All] [Unread]     │
│                                                              │
│  ┌────────────────────────────────────────────────────────┐  │
│  │ 🔐 Client #7x2k4              2:30 PM                 │  │
│  │     "Looking forward to our session tomorrow!"         │  │
│  └────────────────────────────────────────────────────────┘  │
│                                                              │
│  ┌────────────────────────────────────────────────────────┐  │
│  │ 🔐 Client #9m1n8              Yesterday               │  │
│  │     "Can we reschedule to 3pm?"                       │  │
│  └────────────────────────────────────────────────────────┘  │
│                                                              │
│  [View All Messages (E2EE Protected)]                       │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### E2EE Key Management

Users never see key material — it just **works**:

```
┌──────────────────────────────────────────────────────────────┐
│                                                              │
│  First E2EE session:                                         │
│                                                              │
│  "Setting up secure messaging..."                            │
│  • Generating encryption keys (happens automatically)        │
│  • Your messages are protected end-to-end                   │
│  • Platform cannot read your conversations                  │
│                                                              │
│  [Continue to Messages]                                      │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### Failure Modes

If E2EE cannot be established:

| Scenario                    | UX Message                       | User Choice                          |
| --------------------------- | -------------------------------- | ------------------------------------ |
| New device, no key transfer | "Secure setup required"          | Set up E2EE or use platform messages |
| Key mismatch                | "Security verification needed"   | Re-verify device                     |
| Offline key storage         | "Messages will sync when online" | Wait or use fallback                 |

---

## 6. Anonymized Review System

### The Review Privacy Problem

Traditional reviews expose identity:

```
Traditional Review:
  "Sarah Chen provided excellent career coaching..."
  → Real name visible
  → Can be traced to social media
  → Consumer reluctant to give honest negative feedback

Anonymized Review:
  "Reviewer #7x2k4 provided excellent career coaching..."
  → Anonymous but verifiable
  → Consumer can be honest
  → No social graph inference
```

### How Anonymized Reviews Work

```
┌──────────────────────────────────────────────────────────────┐
│ REVIEW CREATION                                               │
│                                                              │
│  Consumer #42 completes Booking #k2x9m                       │
│                                                              │
│  Reviewer ID = HMAC(consumer_id + booking_id, salt)         │
│              = #7x2k4                                        │
│                                                              │
│  Stored: {reviewer_id: #7x2k4, rating: 5, text: "..."}     │
│  NOT stored: consumer real name, email, or contact          │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### Verification Without Identity

```
┌──────────────────────────────────────────────────────────────┐
│ "Verified Booking" Badge                                     │
│                                                              │
│  What it proves:                                             │
│  • This reviewer actually completed a session                │
│  • The review is authentic                                    │
│                                                              │
│  What it doesn't reveal:                                     │
│  • Who the reviewer is                                       │
│  • When they booked (exact date)                             │
│  • What they paid                                            │
│                                                              │
│  Verification method:                                        │
│  • Platform signs reviewer_id with private key               │
│  • Anyone can verify signature, not identity                │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### Displaying Anonymized Reviews

```
Reviews (anonymized):

┌─────────────────────────────────────────────────────────────┐
│ ⭐⭐⭐⭐⭐  "Excellent guidance on career transition"           │
│          — Reviewer #7x2k4 (verified booking)               │
└─────────────────────────────────────────────────────────────┘
┌─────────────────────────────────────────────────────────────┐
│ ⭐⭐⭐⭐⭐  "Very helpful structured approach"                 │
│          — Reviewer #9m1n8 (verified booking)               │
└─────────────────────────────────────────────────────────────┘
```

### Anti-Gaming Measures

| Measure                   | How It Works                      | UX Impact                     |
| ------------------------- | --------------------------------- | ----------------------------- |
| One review per booking    | Booking ID is part of HMAC input  | Can't create multiple reviews |
| Verified booking required | Platform signature on reviewer ID | No fake reviews               |
| No editing after posting  | Reviews are immutable             | Must confirm before submit    |
| Cross-reference detection | Patterns in HMAC inputs           | Fake review rings detected    |

---

## 7. Temporal Saga Privacy

### Booking State Machine Visibility

Both parties see the **same state machine** — this is intentional for transparency:

```
Current State: PENDING_PROVIDER_CONFIRMATION

┌─────────────────────────────────────────────────────────┐
│  ● Slot Reserved         ✓ Completed                    │
│  ● Payment Held         ✓ Completed                    │
│  ○ Provider Confirm     ⟳ In Progress                  │
│  ○ Confirmation Sent    ○ Pending                       │
│  ○ Booking Confirmed    ○ Pending                       │
└─────────────────────────────────────────────────────────┘
```

### Why Show State Machine?

| Reason         | Explanation                                |
| -------------- | ------------------------------------------ |
| Transparency   | Both parties know exactly where booking is |
| Trust          | No "black box" confusion about status      |
| Accountability | Each step has responsible party            |
| Recovery       | If stuck, clear where the problem is       |

### Privacy in Each State

| State               | Data Visible           | Data Hidden              |
| ------------------- | ---------------------- | ------------------------ |
| SLOT_RESERVED       | Slot time, provider ID | Consumer identity        |
| PAYMENT_PENDING     | Deposit amount         | Consumer payment details |
| PAYMENT_HELD        | Deposit confirmed      | Exact payment method     |
| PROVIDER_CONFIRMING | Booking details        | Consumer full identity   |
| CONFIRMED           | All details revealed   | —                        |
| COMPLETED           | Session occurred       | —                        |
| CANCELLED           | Cancellation reason    | Detailed PII             |

### Asynchronous Confirmation UX

When booking requires async confirmation (provider not immediately available):

```
┌──────────────────────────────────────────────────────────────┐
│                                                              │
│  🔄 PROCESSING YOUR BOOKING                                  │
│                                                              │
│  "Sarah usually responds within 2 hours"                     │
│                                                              │
│  You can:                                                    │
│  • Wait here (page auto-refreshes)                          │
│  • Leave and we'll notify you                                │
│  • Cancel while pending (full refund)                        │
│                                                              │
│  [Cancel Booking]                                            │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

---

## 8. Admin Console Privacy

### The Admin Privacy Problem

Platform admins need to **manage** the system without accessing **tenant data**:

```
Traditional Admin (PROBLEMATIC):
  Admin can see: All tenant data, all user info, all messages
  Risk: Internal abuse, data breach liability

CSPRNG Admin (PRIVATE):
  Admin can see: System metrics, tenant names, audit logs
  Admin cannot see: User PII, message content, payment details
```

### RBAC + RLS Enforcement

```
┌──────────────────────────────────────────────────────────────┐
│ ADMIN ACTION: View tenant "acme-corp"                         │
│                                                              │
│  1. Admin clicks "View" on tenant                           │
│                                                              │
│  2. RBAC check: Does admin have "tenant:read" role?          │
│     → Yes: Proceed                                           │
│                                                              │
│  3. RLS check: Is admin in tenant's admin list?              │
│     → No: Access DENIED (cannot see cross-tenant data)       │
│                                                              │
│  4. Data access: Only tenant metadata, not user data          │
│                                                              │
│  Audit log: ADMIN_TENANT_VIEW | DENIED | admin-01 | acme     │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

### What Admins CAN See

| Data          | Why                 | How           |
| ------------- | ------------------- | ------------- |
| Tenant names  | Management required | Direct read   |
| User counts   | Aggregate metrics   | COUNT(\*)     |
| System health | Operations required | Direct read   |
| Audit logs    | Compliance required | Direct read   |
| Key metadata  | OpenBao integration | Metadata only |

### What Admins CANNOT See

| Data            | Reason  | Enforcement    |
| --------------- | ------- | -------------- |
| User real names | Privacy | RLS            |
| User emails     | Privacy | RLS            |
| Message content | E2EE    | Cannot decrypt |
| Payment amounts | Privacy | RLS            |
| Booking details | Privacy | RLS            |

### OpenBao Key Management

```
┌──────────────────────────────────────────────────────────────┐
│ KEY MANAGEMENT (OpenBao)                                     │
│                                                              │
│  Admin sees:                                                 │
│  • Key metadata (creation date, rotation schedule)          │
│  • Key audit log (who accessed which key)                   │
│  • Key status (active, rotated, expired)                    │
│                                                              │
│  Admin cannot:                                               │
│  • Extract key material                                      │
│  • Decrypt data                                              │
│  • Create keys without authorization                        │
│                                                              │
│  OpenBao handles:                                            │
│  • Key generation (HSM-backed)                              │
│  • Key storage (encrypted at rest)                          │
│  • Key rotation (automated)                                 │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

---

## 9. Error & Edge States

### Auth Error States

| Error               | Message                                       | Privacy Note             |
| ------------------- | --------------------------------------------- | ------------------------ |
| Wrong passphrase    | "Authentication failed. Please try again."    | No "account exists" hint |
| Account locked      | "Too many attempts. Try again in 15 minutes." | Generic lockout message  |
| Passkey unavailable | "Passkey not found on this device."           | No account enumeration   |

### Booking Error States

| Error             | Message                                                                 | Privacy Note             |
| ----------------- | ----------------------------------------------------------------------- | ------------------------ |
| Slot taken        | "This slot was just booked. Please select another."                     | No "who took it" info    |
| Payment failed    | "Payment could not be processed. Please try another method."            | No payment detail leaks  |
| Provider declined | "Provider cannot accommodate this time. Your deposit will be refunded." | No provider reason shown |

### System Error States

| Error               | Message                                                    | Privacy Note              |
| ------------------- | ---------------------------------------------------------- | ------------------------- |
| Service unavailable | "We're experiencing issues. Your data is safe."            | Never expose stack traces |
| Encryption failure  | "Secure connection interrupted. Please refresh."           | No crypto detail leaks    |
| Session expired     | "Your session expired for security. Please sign in again." | Generic, no data hint     |

### Empty States

| State             | UX Design                                                       | Privacy Note              |
| ----------------- | --------------------------------------------------------------- | ------------------------- |
| No search results | "No providers match your search. Try broader filters."          | No data about other users |
| No bookings       | "No sessions yet. Find a provider to get started."              | No system info leak       |
| No messages       | "Your messages are end-to-end encrypted. Start a conversation." | Privacy reminder          |

### Loading States

```
┌──────────────────────────────────────────────────────────────┐
│                                                              │
│  🔒 Encrypting your search...                               │
│                                                              │
│  [████████░░░░░░░░░] 40%                                    │
│                                                              │
└──────────────────────────────────────────────────────────────┘
```

Loading states **always include privacy context** to normalize the extra time required for encryption operations.

---

## 10. Accessibility Considerations

### Privacy + Accessibility Balance

Privacy features must not create **accessibility barriers**:

| Privacy Feature      | Accessibility Challenge               | Solution                                 |
| -------------------- | ------------------------------------- | ---------------------------------------- |
| E2EE messages        | Screen readers can't read ciphertext  | Announce "encrypted message" not content |
| Anonymized reviews   | Reviewer IDs confusing                | Add "verified booking" badge for context |
| Progressive identity | Complexity for cognitive disabilities | Simple icons (👁️, 🔐) with tooltips      |
| OPAQUE auth          | Extra step confusing                  | Explain once, then auto-remember         |

### Screen Reader Announcements

| Element       | Standard Announcement   | Privacy-Enhanced Announcement                                                  |
| ------------- | ----------------------- | ------------------------------------------------------------------------------ |
| Provider card | "Sarah Chen, 4.9 stars" | "Anonymous provider #a7x9k2, 4.9 stars, verified booking required to see name" |
| Message       | "You have 2 messages"   | "You have 2 encrypted messages"                                                |
| Booking state | "Booking confirmed"     | "Booking confirmed. Provider details now visible."                             |

### Keyboard Navigation

| Feature         | Keyboard Support                 | Exception                         |
| --------------- | -------------------------------- | --------------------------------- |
| Passkey login   | Tab to button, Enter to activate | Requires browser WebAuthn support |
| Slot selection  | Arrow keys, Enter to select      | Standard radio button behavior    |
| Privacy notices | Tab to dismiss, Escape to close  | Cannot be focus-trapped           |

### Color-Blind Friendly

E2EE indicators use **icons + text**, not just color:

```
✅ Green checkmark + "Encrypted" text
❌ Red X + "Not encrypted" text
⚠️ Yellow warning + "Partial encryption" text
```

---

## Summary: Privacy UX Checklist

### Every Screen Must Have

- [ ] **Privacy context banner** when PII is protected
- [ ] **E2EE indicator** when messages are encrypted
- [ ] **Anonymous IDs** when real identities are hidden
- [ ] **Consent gate** before revealing personal data
- [ ] **Generic error messages** that don't leak information

### Every Feature Must

- [ ] **Fail safely** — privacy protections are on by default
- [ ] **Explain simply** — crypto is invisible, UX explains value
- [ ] **Allow opt-out** — users can choose less privacy if they want
- [ ] **Audit everything** — privacy decisions are logged

### Every Admin Action Must

- [ ] **Pass RBAC** — proper role required
- [ ] **Pass RLS** — tenant isolation enforced
- [ ] **Be logged** — audit trail complete
- [ ] **Be necessary** — minimum data access principle

---

## Revision History

| Version | Date       | Author         | Changes                          |
| ------- | ---------- | -------------- | -------------------------------- |
| 1.0     | 2026-09-06 | UI/UX Designer | Initial privacy UX documentation |

---

_This document explains the design rationale for privacy decisions. Implementation must follow these principles while maintaining usability._
