# CSPRNG Platform Wireframes

> Privacy-first booking marketplace wireframes for B1 (Platform), B2 (Providers), and C (Consumers)

---

## Table of Contents

1. [Login/Auth Page](#1-loginauth-page)
2. [Consumer Home / Discovery](#2-consumer-home--discovery)
3. [Provider Profile (Anonymous View)](#3-provider-profile-anonymous-view)
4. [Booking Flow](#4-booking-flow)
5. [Provider Dashboard](#5-provider-dashboard)
6. [Admin Console](#6-admin-console)

---

## 1. Login/Auth Page

### Layout Description

Minimal, privacy-preserving authentication screen. No branding distractions, no data collection beyond auth credentials. OPAQUE protocol handles password verification server-side — the server never sees the plaintext password.

### Wireframe

```
+------------------------------------------------------------------+
|                                                                  |
|                         [CSPRNG Logo]                            |
|                   Privacy-First Booking Platform                 |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|                                                                  |
|              ┌──────────────────────────────────────┐             |
|              │  ●●●●●●●●●●●●●●                      │             |
|              │  Enter your passphrase               │             |
|              │                                      │             |
|              └──────────────────────────────────────┘             |
|                         [ Show / Hide ]                           |
|                                                                  |
|                        [ Sign In ]                                |
|                                                                  |
|              ─────────────── OR ───────────────                   |
|                                                                  |
|              ┌──────────────────────────────────────┐             |
|              │     [ Passkey Icon ]                 │             |
|              │     Sign in with Passkey             │             |
|              └──────────────────────────────────────┘             |
|                                                                  |
|                                                                  |
|                  [ Forgot passphrase? ]                          |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   🔒 OPAQUE protocol protects your password                     |
|      Server never sees your credentials                          |
|                                                                  |
|   🔑 Passkeys use local device security —                      |
|      no password to steal                                        |
|                                                                  |
+------------------------------------------------------------------+
```

### Key UI Components

| Component         | Behavior                                | Privacy Note                            |
| ----------------- | --------------------------------------- | --------------------------------------- |
| Passphrase field  | Masked by default, toggle to reveal     | No autocomplete, no browser save prompt |
| Passkey button    | Triggers WebAuthn API                   | Biometric auth stays on device          |
| Forgot passphrase | Opens recovery flow, NOT password reset | Shows recovery kit options only         |

### Data Shown

| Field          | Visibility             | Masking                                                   |
| -------------- | ---------------------- | --------------------------------------------------------- |
| Email/username | NOT shown on this page | Privacy screen — no account identifier until auth success |
| Passphrase     | Hidden (dots)          | Client-side OPAQUE preparation only                       |
| Passkey        | Device-bound           | Private key never leaves device                           |

### Privacy Considerations

- **Zero-knowledge proof**: OPAQUE ensures server cannot crack passphrase even if DB is leaked
- **No account enumeration**: Login failure messages are generic ("auth failed") — no "account exists" leaks
- **Passkey metadata**: Server stores only public key credential ID, no correlation to identity until session starts

### Mobile-First Responsive

```
+---------------------------+
|      [CSPRNG Logo]        |
|  Privacy-First Booking    |
+---------------------------+
|                           |
|  ┌─────────────────────┐  |
|  │ ●●●●●●●●●●●●       │  |
|  │ Passphrase         │  |
|  └─────────────────────┘  |
|                           |
|  ┌─────────────────────┐  |
|  │  Sign In with       │  |
|  │  Passkey  [icon]    │  |
|  └─────────────────────┘  |
|                           |
|  [ Forgot passphrase? ]   |
|                           |
+---------------------------+
| 🔒 OPAQUE protection      |
+---------------------------+
```

---

## 2. Consumer Home / Discovery

### Layout Description

Search-first interface prioritizing privacy. Search queries are encrypted before leaving the browser. Results show provider cards with blind-indexed data — no PII exposed until both parties consent to a booking.

### Wireframe

```
+------------------------------------------------------------------+
| [CSPRNG]    Search...          [Date] [Location]   [🔍] [👤 Menu] |
+------------------------------------------------------------------+
|                                                                  |
|   ┌─ Privacy Notice ─────────────────────────────────────────┐  |
|   │ 🔒 Your search is encrypted using blind-index matching    │  |
|   │    Providers never see your query or filters               │  |
|   └───────────────────────────────────────────────────────────┘  |
|                                                                  |
+------------------------------------------------------------------+
| FILTERS          |  RESULTS (14 providers found)                 |
|                  |                                              |
| Skill:           |  ┌─────────────────────────────────────────┐  |
| [ ] Tutoring    |  │ Provider Card                           │  |
| [ ] Coaching    |  │                                         │  |
| [ ] Consulting  |  │  ⭐ 4.8 (127 reviews)                   │  |
| [ ] Training    |  │                                         │  |
|                  |  │  Specialization: Certified Math Tutor  │  |
| Availability:    |  │  Rate: ●●●● per hour (deposit required) │  |
| [This week]     |  │                                         │  |
| [This month]    |  │  Available Slots:                       │  |
| [Flexible]      |  │  [Mon 2pm] [Tue 10am] [Wed 3pm]         │  |
|                  |  │                                         │  |
| Price Range:     |  │  [View Profile →]  [Book Now →]         │  |
| ●────● [slider] |  │                                         │  |
| $20 - $150      |  └─────────────────────────────────────────┘  |
|                  |                                              |
| Rating:         |  ┌─────────────────────────────────────────┐  |
| ★★★★☆ [4+]     |  │ Provider Card                           │  |
|                  |  │                                         │  |
| [Apply Filters] |  │  ⭐ 4.9 (89 reviews)                   │  |
| [Clear All]     |  │                                         │  |
|                  |  │  Specialization: Career Coach           │  |
| ─────────────── |  │  Rate: ●●● per hour (deposit required)  │  |
|                  |  │                                         │  |
| Privacy Mode:   |  │  Available Slots:                       │  |
| [ON]            |  │  [Tue 11am] [Thu 2pm]                   │  |
|                  |  │                                         │  |
| Encrypt search  |  │  [View Profile →]  [Book Now →]         │  |
| results         |  └─────────────────────────────────────────┘  |
+------------------------------------------------------------------+
```

### Key UI Components

| Component      | Behavior                           | Privacy Note                                    |
| -------------- | ---------------------------------- | ----------------------------------------------- |
| Search bar     | Encrypted before submission        | Blind index prevents server-side query analysis |
| Privacy notice | Dismissible banner                 | Explains encrypted search to users              |
| Provider cards | Blind-indexed fields only          | Real name/photo hidden until booking confirmed  |
| Filter sidebar | Local filter applied before search | Server receives encrypted filter bundle         |
| Slots preview  | Public availability only           | No personal data revealed                       |

### Data Shown (Anonymized)

| Field          | Visibility | Masking                                   |
| -------------- | ---------- | ----------------------------------------- |
| Provider name  | HIDDEN     | Shown as "Certified Math Tutor" + ID hash |
| Provider photo | HIDDEN     | Generic avatar until booking              |
| Real location  | HIDDEN     | Region only ("East Coast", "Remote")      |
| Full bio       | HIDDEN     | Tags/skills only in search results        |
| Contact info   | HIDDEN     | Revealed only after mutual consent        |

### Privacy Considerations

- **Blind indexing**: Search terms are hashed before transmission — server cannot read queries
- **Filter encryption**: All filter criteria encrypted in transit
- **No profiling**: Results do not include past consumer behavior or history
- **Privacy mode toggle**: User can disable even encrypted logging

### Mobile-First Responsive

```
+---------------------------+
| [CSPRNG]  🔍 Search...    |
+---------------------------+
| ┌─ Privacy Notice ──────┐ |
| │ 🔒 Encrypted search  │ |
| └──────────────────────┘ |
+---------------------------+
| [Filters]  Sort: [Best]  |
+---------------------------+
|                           |
| ┌─────────────────────┐  |
| │ ⭐ 4.8  |  Math     │  |
| │ ●●●●/hr | [Mon 2pm] │  |
| │ [Profile] [Book]   │  |
| └─────────────────────┘  |
|                           |
| ┌─────────────────────┐  |
| │ ⭐ 4.9  |  Coach    │  |
| │ ●●●/hr  | [Tue 11am]│  |
| │ [Profile] [Book]   │  |
| └─────────────────────┘  |
|                           |
| ┌─────────────────────┐  |
| │ ⭐ 4.7  |  Consult  │  |
| │ ●●●●●/hr|[Wed 3pm] │  |
| │ [Profile] [Book]   │  |
| └─────────────────────┘  |
|                           |
| [Load More...]           |
+---------------------------+
```

---

## 3. Provider Profile (Anonymous View)

### Layout Description

Pre-consent view showing only public blind-indexed data. Consumer cannot identify provider until booking is confirmed. Profile reveals aggregate data (reviews, ratings, availability) but no PII.

### Wireframe

```
+------------------------------------------------------------------+
| [←Back]                                    [🔍Search] [👤Menu]   |
+------------------------------------------------------------------+
|                                                                  |
|   ┌─ Privacy Shield ──────────────────────────────────────────┐  |
|   │ 👁️ You're viewing an anonymous provider profile            │  |
|   │    Real identity is protected until booking confirmed      │  |
|   └───────────────────────────────────────────────────────────┘  |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|         ┌──────────────────┐                                     |
|         │                  │                                     |
|         │   [Generic       │    Provider ID: #a7x9k2             |
|         │    Avatar]       │    Member since: ████              |
|         │                  │    Response time: < 2 hours        |
|         └──────────────────┘                                     |
|                                                                  |
|   Specialization:  Career Coaching & Professional Development    |
|   Certifications:   [Badge] [Badge] [Badge]                     |
|                                                                  |
|   ─────────────────────────────────────────────────────────      |
|                                                                  |
|   About (Public Summary):                                       |
|   "I help professionals transition into tech roles with         |
|    structured coaching programs..."                              |
|                                                                  |
|   ─────────────────────────────────────────────────────────      |
|                                                                  |
|   ⭐ 4.9 (89 reviews)   |   ●●● per hour                        |
|                                                                  |
|   ─────────────────────────────────────────────────────────      |
|                                                                  |
|   Public Availability Calendar                                  |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐    |
|   │        September 2026                                   │    |
|   │  Su  Mo  Tu  We  Th  Fr  Sa                            │    |
|   │                      1   2   3                          │    |
|   │   4   5   6   7   8   9  10                            │    |
|   │  11  12  13  14  15  16  17                            │    |
|   │  18  19  20  21  22  23  24                            │    |
|   │  25  26  27  28  29  30                                │    │
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
|   Available Slots for September:                                 |
|   • Mon: 9:00 AM - 12:00 PM, 2:00 PM - 6:00 PM                 |
|   • Tue: 10:00 AM - 2:00 PM                                     |
|   • Wed: 9:00 AM - 5:00 PM (lunch break 12-1)                   |
|                                                                  |
|   ─────────────────────────────────────────────────────────      |
|                                                                  |
|   Reviews (anonymized):                                         |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐    |
|   │ ⭐⭐⭐⭐⭐  "Excellent guidance on career transition"        │    |
|   │         — Reviewer #7x2k4 (verified booking)            │    |
|   └─────────────────────────────────────────────────────────┘    |
|   ┌─────────────────────────────────────────────────────────┐    |
|   │ ⭐⭐⭐⭐⭐  "Very helpful structured approach"              │    |
|   │         — Reviewer #9m1n8 (verified booking)            │    |
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|              ┌────────────────────────────────┐                   |
|              │        [ Book Session ]        │                   |
|              │   Requires authentication       │                   |
|              └────────────────────────────────┘                   |
|                                                                  |
+------------------------------------------------------------------+
```

### Key UI Components

| Component             | Behavior                    | Privacy Note                               |
| --------------------- | --------------------------- | ------------------------------------------ |
| Privacy shield        | Persistent banner           | Reminds user identity protection is active |
| Generic avatar        | Platform-generated          | No real photo until consent                |
| Provider ID           | Anonymous hash              | Not traceable to real identity             |
| Availability calendar | Public slots only           | No personal schedule details               |
| Reviews               | All reviewer IDs anonymized | Cannot be linked to real consumers         |

### Data Shown (Pre-Consent)

| Field            | Visibility | Masking                               |
| ---------------- | ---------- | ------------------------------------- |
| Real name        | HIDDEN     | Provider ID hash shown instead        |
| Photo            | HIDDEN     | Generic avatar placeholder            |
| Contact info     | HIDDEN     | Revealed only after booking confirmed |
| Full bio         | HIDDEN     | Public summary only                   |
| Address/location | HIDDEN     | General region only                   |
| Reviews          | ANONYMIZED | Reviewer IDs are hashes               |

### Privacy Considerations

- **Consent-gated identity**: Provider's real identity revealed only after booking confirmation
- **Reversible anonymity**: Review system uses anonymous but verifiable credentials (proof of booking without identity)
- **No social graph**: Cannot infer provider's other clients or relationships

### Mobile-First Responsive

```
+---------------------------+
| [←]        [🔍] [👤]     |
+---------------------------+
| ┌─ Privacy Shield ───────┐ |
| │ 👁️ Anonymous profile  │ |
| └───────────────────────┘ |
+---------------------------+
|                           |
|    [Generic Avatar]       |
|                           |
|  Provider #a7x9k2         |
|  Career Coaching          |
|                           |
|  ⭐ 4.9 (89 reviews)      |
|  ●●● / hour               |
|                           |
+---------------------------+
| Availability:             |
| [Calendar Widget]         |
| [Sep 7] [Sep 8] [Sep 10]  |
+---------------------------+
|                           |
| Reviews:                  |
| ┌─────────────────────┐  |
| │ ⭐⭐⭐⭐⭐ "Great..." │  |
| │ — Reviewer #7x2k4   │  |
| └─────────────────────┘  |
|                           |
| [ Book Session (🔒) ]     |
|                           |
+---------------------------+
```

---

## 4. Booking Flow

### Layout Description

Multi-step booking saga with temporal state tracking. Each step shows clear status, deposit amount, and cancellation policy. State machine visible to both parties throughout the async confirmation process.

### Wireframe — Step 1: Slot Selection

```
+------------------------------------------------------------------+
| [←Back]  Book Session                    Progress: ●━━○━━○        |
+------------------------------------------------------------------+
|                                                                  |
|   Provider: Career Coaching & Professional Development           |
|   Rate: ●●● per hour  |  Deposit: ●● (20% required)            |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   SELECT AVAILABLE SLOT                                          |
|                                                                  |
|   ┌─ Today, Sep 6 ────────────────────────────────────────────┐  |
|   │  [10:00 AM]              Booked by you                    │  |
|   │  [2:00 PM ]              Available          ← SELECT THIS │  |
|   │  [4:30 PM ]              Available                         │  |
|   └───────────────────────────────────────────────────────────┘  |
|                                                                  |
|   ┌─ Tomorrow, Sep 7 ─────────────────────────────────────────┐  |
|   │  [9:00 AM ]              Available          ← SELECT THIS │  |
|   │  [11:00 AM]              Available                         │  |
|   │  [3:00 PM ]              Booked                            │  |
|   └───────────────────────────────────────────────────────────┘  |
|                                                                  |
|   ┌─ Sep 8 ───────────────────────────────────────────────────┐  |
|   │  [10:00 AM]              Available          ← SELECT THIS │  |
|   │  [2:00 PM ]              Available                         │  |
|   └───────────────────────────────────────────────────────────┘  |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   Selected: Tuesday, September 7, 9:00 AM - 10:00 AM            |
|                                                                  |
|   ┌────────────────────────────────────────────────────────┐     |
|   │ Duration: 1 hour                                       │     |
|   │ Session Rate: ●●●                                      │     |
|   │ Deposit Required (20%): ●●                             │     |
|   │                                                         │     |
|   │ Cancellation Policy: Full refund if cancelled 24h+      │     |
|   │ before session. 50% refund 12-24h. No refund <12h.     │     |
|   └────────────────────────────────────────────────────────┘     |
|                                                                  |
|              [ Continue to Payment → ]                            |
|                                                                  |
+------------------------------------------------------------------+
```

### Wireframe — Step 2: Payment & Confirmation

```
+------------------------------------------------------------------+
| [←Back]  Book Session              Progress: ●●○○○              |
+------------------------------------------------------------------+
|                                                                  |
|   BOOKING SUMMARY                                               |
|                                                                  |
|   ┌────────────────────────────────────────────────────────┐     |
|   │ Provider: Career Coaching (#a7x9k2)                    │     |
|   │ Date: Tuesday, September 7, 2026                        │     |
|   │ Time: 9:00 AM - 10:00 AM (1 hour)                     │     |
|   │                                                         │     |
|   │ ─────────────────────────────────────────────         │     |
|   │ Session Total: ●●●                                     │     |
|   │ Deposit (20%): ●●  ← YOUR PAYMENT                     │     |
|   │ Remaining (due at session): ●●                         │     |
|   └────────────────────────────────────────────────────────┘     |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   PAYMENT METHOD                                                 |
|                                                                  |
|   ┌────────────────────────────────────────────────────────┐     |
|   │ [💳] Visa ending in 4242        [Selected ▼]          │     |
|   │      Exp: 12/27                                         │     |
|   └────────────────────────────────────────────────────────┘     |
|   [+ Add new payment method]                                     |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   ⏳ By confirming, you agree to the cancellation policy         |
|                                                                  |
|              [ Confirm & Pay Deposit ●● ]                        |
|                                                                  |
+------------------------------------------------------------------+
```

### Wireframe — Step 3: Temporal Saga Status

```
+------------------------------------------------------------------+
|        Book Session                   Progress: ●●●○○            |
+------------------------------------------------------------------+
|                                                                  |
|   🔄 PROCESSING YOUR BOOKING                                    |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐     |
|   │                                                          │     |
|   │   Current State: PENDING_PROVIDER_CONFIRMATION          │     |
|   │                                                          │     |
|   │   ┌─────────────────────────────────────────────────┐   │     |
|   │   │  ● Slot Reserved         ✓ Completed            │   │     |
|   │   │  ● Payment Held         ✓ Completed            │   │     |
|   │   │  ○ Provider Confirm     ⟳ In Progress           │   │     |
|   │   │  ○ Confirmation Sent    ○ Pending               │   │     |
|   │   │  ○ Booking Confirmed    ○ Pending               │   │     |
|   │   └─────────────────────────────────────────────────┘   │     |
|   │                                                          │     |
|   │   Estimated completion: ~2 minutes                       │     |
|   │                                                          │     |
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   BOOKING DETAILS (Hidden until confirmed)                       |
|   ┌─────────────────────────────────────────────────────────┐    |
|   │ Provider: [Revealed after confirmation]                 │    |
|   │ Meeting Link: [Revealed after confirmation]             │    │
|   │ Contact: [Revealed after confirmation]                 │    |
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
+------------------------------------------------------------------+
```

### Wireframe — Step 4: Confirmed Receipt

```
+------------------------------------------------------------------+
|   ✓ BOOKING CONFIRMED                                           |
+------------------------------------------------------------------+
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐    │
|   │   🎉 Your session is booked!                            │    │
|   │                                                          │    │
|   │   Confirmation #: CSPRNG-7x2k4-9m1n8                     │    │
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐    │
|   │ BOOKING DETAILS (Now Revealed)                          │    │
|   │                                                          │    │
|   │ Provider: Sarah Chen                                    │    │
|   │ Service: Career Coaching & Professional Development     │    │
|   │                                                          │    |
|   │ Date: Tuesday, September 7, 2026                        │    │
|   │ Time: 9:00 AM - 10:00 AM (your local time)             │    │
|   │ Duration: 1 hour                                        │    │
|   │                                                          │    │
|   │ Meeting: [Secure link will be shared 24h before]       │    │
|   │ Location: Video call (E2EE) or [address if in-person]  │    │
|   │                                                          │    │
|   │ ─────────────────────────────────────────              │    |
|   │ Deposit Paid: ●●                                        │    |
|   │ Due at Session: ●●                                      │    │
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐    |
|   │ 📅 Add to Calendar  [Google] [Apple] [Outlook]          │    │
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐    |
|   │ 🔐 End-to-End Encryption                               │    │
|   │    Session communications are E2EE.                     │    │
|   │    Provider has enabled secure messaging.               │    │
|   └─────────────────────────────────────────────────────────┘    |
|                                                                  |
|              [ View Dashboard ]  [ Contact Provider ]            |
|                                                                  |
+------------------------------------------------------------------+
```

### Booking State Machine (8 States)

| State                  | Consumer View                    | Provider View                |
| ---------------------- | -------------------------------- | ---------------------------- |
| `SLOT_RESERVED`        | "Slot held for you"              | "New booking request"        |
| `PAYMENT_PENDING`      | "Complete payment"               | "Awaiting consumer payment"  |
| `PAYMENT_HELD`         | "Deposit secured"                | "Payment received, confirm?" |
| `PROVIDER_CONFIRMING`  | "Provider reviewing"             | "Accept/Decline booking"     |
| `PROVIDER_DECLINED`    | "Declined, refund processing"    | "You declined this booking"  |
| `CONFIRMATION_PENDING` | "Setting up your session"        | "Finalizing details"         |
| `CONFIRMED`            | "✓ Booking confirmed"            | "✓ Booking confirmed"        |
| `COMPLETED`            | "Session complete, leave review" | "Mark session complete"      |
| `CANCELLED`            | "Cancelled, refund status shown" | "Cancelled, payout adjusted" |

### Key UI Components

| Component           | Behavior                     | Privacy Note                        |
| ------------------- | ---------------------------- | ----------------------------------- |
| Slot selector       | Radio buttons, one selection | No double-booking possible          |
| Deposit display     | Always visible, clear amount | 20% shown separately from total     |
| Cancellation policy | Expandable, pre-booking      | Full transparency on refunds        |
| State tracker       | Real-time saga status        | Both parties see same state         |
| E2EE indicator      | Shows after confirmation     | Encryption status for session comms |

### Data Shown

| Field               | Pre-Booking | Post-Confirmation     |
| ------------------- | ----------- | --------------------- |
| Provider real name  | HIDDEN      | REVEALED              |
| Contact info        | HIDDEN      | REVEALED (24h before) |
| Meeting link        | HIDDEN      | REVEALED (24h before) |
| Payment amount      | SHOWN       | SHOWN                 |
| Cancellation policy | SHOWN       | SHOWN                 |

### Mobile-First Responsive

```
+---------------------------+
| [←] Book    [●○○○]       |
+---------------------------+
|                           |
|  SELECT TIME:             |
|  ┌─────────────────────┐  |
|  │ [Sep 7]             │  |
|  │ ○ 9:00 AM           │  |
|  │ ● 11:00 AM  ←SELECT │  |
|  │ ○ 2:00 PM           │  |
|  └─────────────────────┘  |
|                           |
|  Sep 7, 11:00 AM          |
|  1 hour                   |
|                           |
|  Deposit: ●● (20%)        |
|                           |
|  [Continue to Payment →]  |
|                           |
+---------------------------+
```

---

## 5. Provider Dashboard

### Layout Description

Provider's command center showing today's sessions, earnings (anonymized for privacy), availability editor, E2EE messages, and 8-state booking management. Mobile-first card-based layout.

### Wireframe

```
+------------------------------------------------------------------+
| [CSPRNG]     Provider Dashboard              [🔔2] [⚙️] [👤]     |
+------------------------------------------------------------------+
|                                                                  |
|   Welcome back, S. Chen 👋                                      |
|   Today: Sunday, September 6, 2026                              |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   TODAY'S SESSIONS (3)                                          |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ 🔐 E2EE   9:00 AM - 10:00 AM                            │   |
|   │          Client: Reviewer #7x2k4                         │   |
|   │          Career Coaching                                 │   |
|   │          Status: CONFIRMED                               │   |
|   │          [Start Session]  [Message]                      │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ 🔐 E2EE  11:30 AM - 12:30 PM                            │   |
|   │          Client: Reviewer #9m1n8                         │   |
|   │          Career Coaching                                 │   |
|   │          Status: CONFIRMED                               │   |
|   │          [Start Session]  [Message]                      │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ 🔐 E2EE   2:00 PM - 3:00 PM                             │   |
|   │          Client: [New Client]                           │   |
|   │          Career Coaching                                 │   |
|   │          Status: PENDING_PROVIDER_CONFIRMATION          │   |
|   │          [Accept]  [Decline]  [Message]                 │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   EARNINGS SUMMARY                                              |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   │
|   │ This Week       This Month       Pending Payout         │   |
|   │ ●●●●●           ●●●●●●           ●●                     │   |
|   │ (anonymized)    (anonymized)     (held for protection)   │   │
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   Client payment amounts are anonymized in dashboards for       |
|   privacy. Detailed statements available on payout page.       |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   AVAILABILITY EDITOR                                           |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │                                                          │   |
|   │  Weekly Template:                                       │   |
|   │                                                          │   |
|   │  Mon [ON]  9:00 AM - 12:00 PM, 2:00 PM - 6:00 PM       │   |
|   │  Tue [ON]  10:00 AM - 2:00 PM                          │   |
|   │  Wed [ON]  9:00 AM - 5:00 PM                           │   |
|   │  Thu [ON]  10:00 AM - 2:00 PM, 4:00 PM - 7:00 PM       │   |
|   │  Fri [OFF] — Personal day                              │   |
|   │  Sat [OFF] — Weekend                                   │   |
|   │  Sun [OFF] — Weekend                                   │   |
|   │                                                          │   |
|   │  [+ Add Exception]  [Edit Template]                    │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   MESSAGES (E2EE)                              [All] [Unread]   |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ 🔐 [E2EE] Client #7x2k4        2:30 PM                 │   |
|   │     "Looking forward to our session tomorrow!"          │   |
|   └─────────────────────────────────────────────────────────┘   |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ 🔐 [E2EE] Client #9m1n8        Yesterday               │   |
|   │     "Can we reschedule to 3pm?"                        │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   [View All Messages (E2EE Protected)]                          |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   BOOKING MANAGEMENT                                            |
|                                                                  |
|   State Machine Overview:                                       │
|   ┌─────────────────────────────────────────────────────────┐   │
|   │                                                          │   |
|   │   SLOT_RESERVED ──→ PAYMENT_PENDING ──→ PAYMENT_HELD   │   |
|   │         ↓                  ↓                  ↓          │   │
|   │   (timeout)          (failed)         PROVIDER_CONFIRM  │   |
|   │                                              ↓          │   │
|   │   CANCELLED ←── PROV_DECLINED ←─── CONFIRMATION_PEND   │   │
|   │                                              ↓          │   │
|   │                                        CONFIRMED        │   │
|   │                                              ↓          │   │
|   │                                        COMPLETED        │   │
|   │                                                          │   │
|   └─────────────────────────────────────────────────────────┘   │
|                                                                  |
|   Recent Bookings:                                              |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ ID        Client        Service    State        Action  │   |
|   │ ──────────────────────────────────────────────────────  │   │
|   │ #k2x9m    #7x2k4       Coaching   CONFIRMED    [View]  │   │
|   │ #m8n1p    #9m1n8       Coaching   PENDING      [Decide] │   │
|   │ #p7q3r    #4t5s6       Consulting COMPLETED   [Review] │   │
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
+------------------------------------------------------------------+
```

### Key UI Components

| Component             | Behavior                   | Privacy Note                            |
| --------------------- | -------------------------- | --------------------------------------- |
| Session cards         | Show anonymized client IDs | Real names hidden until session starts  |
| E2EE badge            | Persistent on all comms    | End-to-end encryption verified          |
| Earnings              | Anonymized by default      | Exact amounts shown only on payout page |
| Availability editor   | Week template + exceptions | No conflict with booked slots           |
| State machine diagram | Always visible             | Transparency into booking flow          |
| Booking table         | All 8 states shown         | Quick action buttons per state          |

### Data Shown

| Field                      | Visibility              | Masking                    |
| -------------------------- | ----------------------- | -------------------------- |
| Client real name           | Hidden until session    | Shown as anonymous ID      |
| Client contact             | Hidden until session    | Shown as anonymous ID      |
| Earnings amount            | Anonymized on dashboard | Exact shown on payout page |
| Client payment to provider | Anonymized              | Hidden from provider view  |

### Privacy Considerations

- **Client anonymity**: Provider sees only anonymous IDs until 24h before session
- **Earnings privacy**: Dashboard shows anonymized figures; exact amounts on secure payout page
- **Message E2EE**: All messages are end-to-end encrypted; platform cannot read content
- **Audit trail**: Provider actions are logged without exposing client PII to admin

### Mobile-First Responsive

```
+---------------------------+
| [CSPRNG]  Provider [🔔][⚙]|
+---------------------------+
|                           |
|  Welcome, S. Chen 👋      |
|  Sun, Sep 6               |
|                           |
+---------------------------+
| TODAY'S SESSIONS          |
|                           |
| ┌─────────────────────┐  |
| │ 🔐 9:00 AM          │  |
| │ Client #7x2k4       │  |
| │ [Start] [Msg]       │  |
| └─────────────────────┘  |
|                           |
| ┌─────────────────────┐  |
| │ 🔐 11:30 AM         │  |
| │ Client #9m1n8       │  |
| │ [Start] [Msg]       │  |
| └─────────────────────┘  |
|                           |
| ┌─────────────────────┐  |
| │ ⏳ 2:00 PM          │  |
| │ PENDING             │  |
| │ [Accept] [Decline]  │  |
| └─────────────────────┘  |
|                           |
+---------------------------+
| EARNINGS                  |
| │ ●●●● │ ●●●●● │ ●● │    |
| This   This    Payout     |
| Week   Month               |
+---------------------------+
| [Messages 🔐]             |
+---------------------------+
```

---

## 6. Admin Console

### Layout Description

Platform operator view for B1 (tenant management, key management via OpenBao, audit logs, system health). Strict RBAC with RLS — admin cannot access tenant PII without proper authorization.

### Wireframe

```
+------------------------------------------------------------------+
| [CSPRNG Admin]  Tenants  |  Keys  |  Audit  |  Health  | [👤]   |
+------------------------------------------------------------------+
|                                                                  |
|   SYSTEM OVERVIEW                                               |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   TENANT MANAGEMENT                                              |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │  [Search tenants...]  [Filter: Active|Suspended|All]     │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │ Tenant          Type       Status    Users   Keys   Act  │   |
|   │ ───────────────────────────────────────────────────────  │   │
|   │ acme-corp        Enterprise  Active    247    [👁️][⚙️]   │   │
|   │ bright-tutors    Standard    Active     89    [👁️][⚙️]   │   │
|   │ coach-network    Standard    Active    156    [👁️][⚙️]   │   │
|   │ skillshare-pro   Trial       Active     12    [👁️][⚙️]   │   │
|   │ legacy-coaching  Suspended    23    [👁️][⚙️]             │   │
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   [Onboard New Tenant]                                          |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   KEY MANAGEMENT (OpenBao Integration)                          |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │                                                          │   |
|   │   OpenBao Status: ● CONNECTED                           │   │
|   │   Vault Namespace: production/csprng                    │   │
|   │                                                          │   |
|   │   Key Policies:                                         │   │
|   │   ├── tenant-keys (per-tenant encryption)              │   │
|   │   ├── e2ee-keys (session encryption)                   │   │
|   │   └── audit-keys (signing keys)                        │   │
|   │                                                          │   |
|   │   ┌─────────────────────────────────────────────────┐   │   │
|   │   │ Recent Key Operations:                           │   │   |
|   │   │ 14:32 UTC  Key created: tenant/acme-corp/session │   │   |
|   │   │ 14:28 UTC  Key rotated: e2ee/master              │   │   |
|   │   │ 14:15 UTC  Key accessed: tenant/bright-tutors     │   │   |
|   │   └─────────────────────────────────────────────────┘   │   |
|   │                                                          │   │
|   │   [View All Keys]  [Key Audit Log]  [Rotate Key]        │   │
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   AUDIT LOG VIEWER                                               |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │  [Filter: All ▼] [Tenant: All ▼] [Time: Last 24h ▼]     │   |
|   │                                                          │   │
|   │  Timestamp        Actor      Action      Resource   RLS │   │
|   │  ──────────────────────────────────────────────────────  │   │
|   │  14:35:02 UTC   admin-01   LOGIN      auth/session  ✓  │   │
|   │  14:34:18 UTC   api-svc    TENANT_CRE tenant/acme    ✓  │   │
|   │  14:32:45 UTC   api-svc    KEY_CREATE vault/keys     ✓  │   │
|   │  14:30:01 UTC   sys        PAYOUT_RUN payout/run     ✓  │   │
|   │  14:28:33 UTC   api-svc    KEY_ROTATE vault/e2ee    ✓  │   |
|   │  14:25:00 UTC   provider-2 BOOKING_CXL booking/k2x   ✓  │   │
|   │  14:22:11 UTC   consumer-5 SEARCH_REQ  search/blind  ✓  │   │
|   │                                                          │   │
|   │  ✓ = Passed RLS check   ✗ = Denied by RLS              │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
|   [Export Logs]  [Set Alert Rules]                              |
|                                                                  |
+------------------------------------------------------------------+
|                                                                  |
|   SYSTEM HEALTH                                                  |
|                                                                  |
|   ┌─────────────────────────────────────────────────────────┐   |
|   │                                                          │   |
|   │   Services:                                              │   |
|   │   ├── API Gateway      ● Healthy    (99.99% uptime)    │   │
|   │   ├── Auth Service     ● Healthy    (OPAQUE ops OK)    │   │
|   │   ├── Booking Engine   ● Healthy    (saga states OK)   │   │
|   │   ├── Payment Service  ● Healthy    (stripe connected) │   │
|   │   ├── OpenBao          ● Healthy    (vault reachable)  │   │
|   │   ├── Temporal         ● Healthy    (workflows running) │   │
|   │   └── Database         ● Healthy    (replica lag: 12ms)│   │
|   │                                                          │   |
|   │   ┌─────────────────────────────────────────────────┐   │   │
|   │   │ Active Bookings: 1,247    Sessions Today: 342   │   │   │
|   │   │ Pending Payouts: $48,231  Revenue (24h): $12.4k │   │   │
|   │   └─────────────────────────────────────────────────┘   │   │
|   │                                                          │   │
|   │   Recent Incidents: None                                 │   │
|   │                                                          │   |
|   └─────────────────────────────────────────────────────────┘   |
|                                                                  |
+------------------------------------------------------------------+
```

### Key UI Components

| Component      | Behavior                            | Privacy Note                           |
| -------------- | ----------------------------------- | -------------------------------------- |
| Tenant table   | Read-only list, no PII exposed      | Tenant names only, user counts         |
| Key management | OpenBao integration, read-only view | Cannot extract key material            |
| Audit log      | RBAC-filtered, RLS-enforced         | Every access logged with authorization |
| System health  | Read-only status dashboard          | No tenant data accessed                |
| RLS indicator  | Shows row-level security passed     | Audit trail for data access            |

### Data Shown

| Field               | Visibility         | Masking                               |
| ------------------- | ------------------ | ------------------------------------- |
| Tenant user PII     | Hidden             | Name/email not shown in admin console |
| Tenant payment data | Hidden             | Not accessible via admin              |
| Encryption keys     | View metadata only | Actual key material never shown       |
| Consumer data       | Completely hidden  | RLS prevents access                   |

### Privacy Considerations

- **RBAC + RLS**: Admin actions are row-level security filtered — cannot access tenant data
- **OpenBao isolation**: Key management is delegated to OpenBao; admin can audit but not extract keys
- **Audit completeness**: Every admin action is logged with authorization context
- **Zero tenant PII exposure**: Admin console intentionally hides tenant user data

### Mobile-First Responsive

```
+---------------------------+
| [CSPRNG Admin]     [👤]   |
+---------------------------+
| [Tenants][Keys][Audit]   |
+---------------------------+
|                           |
| TENANTS                   |
| ┌─────────────────────┐  |
| │ [Search...]         │  |
| └─────────────────────┘  |
|                           |
| ┌─────────────────────┐  |
| │ acme-corp    [👁️][⚙️]│  |
| │ bright-tutors [👁️][⚙️]│  |
| │ coach-network [👁️][⚙️]│  |
| │ skillshare-pro [👁️][⚙️]│  |
| └─────────────────────┘  |
|                           |
| [Onboard Tenant]         |
|                           |
+---------------------------+
| HEALTH: ● All Systems OK  |
+---------------------------+
```

---

## Appendix: Privacy Design Patterns

### 1. Blind Indexing Pattern

```
Consumer searches "Math Tutor"
         ↓
Browser creates blind index: SHA256("math tutor" + salt)
         ↓
Server receives only: HASH_VALUE
         ↓
Server queries: WHERE blind_index = HASH_VALUE
         ↓
Results returned without knowing search terms
```

### 2. Consent-Gated Identity

```
Pre-Booking:  Consumer sees Provider #a7x9k2
Post-Booking: Consumer sees Provider "Sarah Chen"
               (consent granted by booking confirmation)
```

### 3. E2EE Key Exchange

```
Provider enables E2EE
         ↓
Platform generates session key (never sees content)
         ↓
Key encrypted to provider's public key
         ↓
Messages decrypted only by provider's device
         ↓
Platform stores only ciphertext
```

### 4. Anonymized Reviews

```
Consumer completes booking #k2x9m
         ↓
Reviewer ID: SHA256(consumer_id + booking_id + salt)
         ↓
Review stored with: rating, text, reviewer_hash
         ↓
No link to actual consumer identity
         ↓
Verification: "verified booking" = proof without identity
```

---

## Revision History

| Version | Date       | Author         | Changes            |
| ------- | ---------- | -------------- | ------------------ |
| 1.0     | 2026-09-06 | UI/UX Designer | Initial wireframes |

---

_All wireframes are ASCII/text representations for early design validation. Final designs will be implemented in Figma/Sketch with full visual specifications._
