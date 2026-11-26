<!-- Frozen design contract: docs/tickets/TKT-404b-passkey-uiux-design-mockups.md — TKT-404e/404f implement this artifact verbatim -->

# Passkey authentication — frozen mockups (TKT-404b)

This artifact freezes the wireframes-in-words and interaction specification for passkey
enrollment and login. It is the contract consumed by TKT-404e (WebAuthn enrollment probe)
and TKT-404f (WebAuthn login unlock branch); any divergence needs a dated decision row in
TKT-404b and its parent TKT-404 before it lands.

Lineage: [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md)
is **accepted** (2026-11-23) and its D1–D3 are rendered here, not re-decided. Parent
[TKT-404-adr017a-passkey-prf-salt-family.md](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md)
is `open`. The non-binding spec
[passkey-passwordless-auth.md](../architecture/passkey-passwordless-auth.md) is cited for
flow shape only (`§36-41`, `§81-87`, `§96-100`, `§114-131`); it binds nothing. This artifact
decides **no** ADR-017 §6 OPEN value.

House style: US English in all copy ("behavior", "catalog", "organization"). Copy is short,
literal and factor-neutral; no marketing language, no account-tier language, no emoji.

---

## 1. Contract summary (frozen)

1. The **PRF-salt probe** is a **non-blocking** side investigation during enrollment: the
   passkey ceremony is the primary path and the probe never gates submission.
2. Salt-capable and `non-PRF-salt` passkeys **render identically** — same screens, same
   copy, same controls, same states. There is **no rejection, no demotion, no lesser-account state** for either outcome.
3. **probe failure surfaces only the generic error** — the same view as any other
   enrollment failure. There is no retry-only-for-capability path.
4. Login is **passkey-first**. For a `non-PRF-salt` passkey the explicit **OPAQUE unlock**
   route runs after the WebAuthn assertion. There is **no visible standing change** for
   either probe outcome.
5. **No TOTP, no email OTP, no SMS, no push approval** affordance appears anywhere in
   either flow, in any state.
6. The **no-capability-signal invariant** (Section 5) governs copy, controls, timing cues
   and state badges in both flows.

---

## 2. Enrollment — wireframe-in-words

### 2.1 Layout and information hierarchy

Single centered column, one primary action, one supporting status line. The probe is a
side investigation, shown **beside** the passkey ceremony as a same-sized, quiet status
strip; it is not a step, a gate, a modal, or a second primary action.

```
+--------------------------------------------------------------+
|  ENROLL PASSKEY                                              |   <- page heading (h1)
|  Add a passkey to this account.                              |   <- neutral helper copy
+--------------------------------------------------------------+
|                                                              |
|  +--------------------------------------------------------+  |
|  |  Passkey ceremony                                      |  |   <- named ceremony area
|  |  [ Register passkey ]                                  |  |   <- primary control
|  |  Follow your device prompt to finish registration.     |  |   <- neutral instruction
|  +--------------------------------------------------------+  |
|                                                              |
|  +--------------------------------------------------------+  |
|  |  Device readiness                                      |  |   <- quiet side strip
|  |  [ status line — same styling as the ceremony strip ]  |  |   <- probe lives here
|  +--------------------------------------------------------+  |
|                                                              |
|  [ Save passkey ]                                            |   <- one submit control
+--------------------------------------------------------------+
```

- **Frozen placement:** the `PRF-salt probe` sits beside the passkey ceremony in the
  "Device readiness" strip. It never replaces, blocks, or becomes the ceremony. It does
  not gate submission: the submit control is enabled on the same conditions whether the
  probe is still running, succeeded, or failed.
- **Frozen outcome rendering:** salt-capable and `non-PRF-salt` outcomes **render
  identically** — the same enrollment form, the same button label, the same success view
  and the same status-strip styling. The probe result is metadata, not a visible
  standing property of the credential or account.
- **Frozen join:** both probe outcomes continue to the **same success view** ("Passkey
  added. You can use it to sign in.") with identical copy, layout and timing. There is
  **no rejection, no demotion, no lesser-account state** for a `non-PRF-salt` result.
- **Frozen failure:** a failed probe goes to the **same `generic error` view** as any
  other enrollment failure ("Something went wrong. Try again."). There is no
  retry-only-for-capability path, no "try a different device" capability hint, and no
  distinct error for the probe branch. **probe failure surfaces only the generic error**.
- **Responsive:** at narrow widths the side strip stacks beneath the ceremony area at the
  same visual weight; it never becomes a blocking interstitial or a step in a sequence.
- **Motion:** respect `prefers-reduced-motion`; no progress bar or animation is dedicated
  to the probe.

### 2.2 Enrollment states (exactly three)

The flow has exactly three named states: `loading`, `generic error`, `success`. Static
entry content is not a fourth state; it is the same frame for every outcome.

| State           | Screen behavior                                                                                                                                       | Probe treatment                                                                                                                                                                   |
| --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `loading`       | Ceremony and submit control show the ordinary busy affordance; helper copy stays neutral.                                                             | Side strip shows a generic busy line; it never says what is being probed and never blocks the ceremony or submit control.                                                         |
| `generic error` | Single generic error view replaces the form content ("Something went wrong. Try again."), with one retry control that restarts enrollment as a whole. | A failed probe lands here on the same terms as any other enrollment failure; error copy, controls and timing are identical for all failures. No capability-specific retry exists. |
| `success`       | Same success view for both outcomes: "Passkey added. You can use it to sign in."                                                                      | No mention of the probe result, no next-step suggestion keyed to capability, no different badge or standing label.                                                                |

---

## 3. Login — wireframe-in-words

### 3.1 Layout and information hierarchy

Login is **passkey-first**: the passkey control is the first and primary affordance at
the top of the authentication area. Nothing outranks it and nothing shares its visual
weight.

```
+--------------------------------------------------------------+
|  SIGN IN                                                     |   <- page heading (h1)
+--------------------------------------------------------------+
|                                                              |
|  +--------------------------------------------------------+  |
|  |  [ Sign in with passkey ]                              |  |   <- first / primary control
|  +--------------------------------------------------------+  |
|                                                              |
|  +--------------------------------------------------------+  |
|  |  [ Use your passphrase ]                               |  |   <- secondary route;
|  |     (OPAQUE proof, invoked only when the explicit       |  |      never offered as an
|  |      unlock route is required)                          |  |      equal first choice)
|  +--------------------------------------------------------+  |
|                                                              |
|  [ status line — one line, generic for all outcomes ]        |
+--------------------------------------------------------------+
```

- **Frozen sequence:** the passkey entry is presented first. The WebAuthn assertion runs
  and authenticates the user as a phishing-resistant first factor in both cases.
- **Frozen branch:** for a `non-PRF-salt` passkey the key-unlock path is the explicit
  **OPAQUE unlock** route **after the WebAuthn assertion** — under the same tenant-scoped
  `sub`, with no re-enrollment, no `sub` fork and no re-encryption. The passkey is never
  discarded and the account is never treated as lesser. The PRF-salt-capable case unlocks
  directly from the assertion's salt path. Both end at the same post-login view.
- **Frozen standing:** there is **no visible standing change** between the two outcomes —
  no different badge, no standing label, no account-tier copy, no per-capability help
  text, and no indication of which unlock route ran. The post-login view is identical.
- **Frozen factor class:** **No TOTP, no email OTP, no SMS, no push approval** entry field,
  link, button, help text or hidden affordance exists anywhere in the login flow. The
  secondary passphrase route is the OPAQUE proof only; it is never presented as an
  excluded factor and never appears as a capability-dependent promotion.
- **Responsive:** on narrow widths the passkey control remains first in DOM and focus
  order; the secondary route stays below it, never above or beside it at equal weight.

### 3.2 Login states (exactly three)

The flow has exactly three named states: `loading`, `generic error`, `success`. Static
entry content is not a fourth state; it is the same frame for every outcome.

| State           | Screen behavior                                                                                                                      | Branch treatment                                                                                                                            |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `loading`       | One generic busy affordance on the active control; a single neutral status line. No progress breakdown between assertion and unlock. | Whether the assertion is followed by the PRF path or `OPAQUE unlock` is not visible, named, timed differently, or badged.                   |
| `generic error` | Single generic error view ("Something went wrong. Try again.") with one retry control that restarts login as a whole.                | Authentication and unlock failures share the same copy, controls and timing. No capability hint, no factor hint, no account-existence hint. |
| `success`       | Same post-login view in both cases: "Signed in."                                                                                     | No badge, label or tier copy records which unlock route ran; `OPAQUE unlock` leaves no visible standing trace.                              |

---

## 4. Interaction rules (both flows)

1. **One primary action per screen.** No control exists solely to reveal, retry or
   re-probe capability.
2. **A failure is a flow-level failure.** Every failure — ceremony, probe, assertion,
   unlock — resolves to the same `generic error` view with the same whole-flow retry.
3. **No capability-correlated feedback.** The side strip in enrollment and the status
   line in login carry the same vocabulary and visual weight for both outcomes; a
   result never changes copy, control order, or control labels.
4. **Timing is not a signal.** No capability-specific delay, spinner duration, animation,
   staged reveal, or early/late completion cue is permitted; the busy affordance is
   driven by the flow, not by the probe result. `prefers-reduced-motion` is honored.
5. **Focus and keyboard path.** Heading (`h1`) first, then the primary control, then the
   status text, then the secondary control. The probe strip is not tabbable and has no
   interactive role; focus order is identical for both outcomes.
6. **Accessibility.** Status lines are `aria-live="polite"` with the same neutral text
   for both outcomes; error views announce via the same generic message; labels are
   explicit, contrast meets WCAG 2.2 AA, and no meaning is carried by color alone.

---

## 5. The no-capability-signal invariant

The **no-capability-signal invariant** binds both flows: no observable surface may
reveal, imply, or let a user infer a PRF-salt capability result. In words:

- **Copy:** every line of helper text, status text, error text and success text is the
  same for salt-capable and `non-PRF-salt` outcomes. No wording mentions salt, PRF,
  device capability, unlock route, credential standing, or account tier. A failed probe
  uses only the generic error copy.
- **Controls:** the set, order, labels, enabled/disabled conditions and visual weight of
  controls are identical for both outcomes. There is no capability badge, no capability
  retry, no "choose another device" control, and no control that appears only for one
  result.
- **Timing cues:** busy indicators, dwell time, animation, staged reveals and completion
  order are driven by the flow and never by the probe result. A user must not be able to
  tell from how quickly a screen settles, whether a spinner appears, or which step
  completes first, which capability outcome occurred.
- **State badges:** `loading`, `generic error` and `success` render with the same badges,
  colors, icons and placement for both outcomes. No badge, chip, icon or persistent
  marker records a capability result after enrollment or after login.

This invariant is a security review bar: `security` reviews it for no-enumeration, and
`frontend-lead` accepts the frozen interaction shape. It applies to the mockups as
specified here and to their implementation in TKT-404e/404f.

---

## 6. Out of scope — named, not decided

The following are ADR-017 §6 OPEN values, **TKT-242-gated**, and are named here only to
keep them out of this artifact. This artifact **decides or narrows none of them**; no
value, preference, ordering or default is implied by any wireframe above.

- **attestation expectations** — TKT-242-gated (DRI `frontend-lead`, acceptor `security`).
- **UV posture values** — TKT-242-gated (DRI `frontend-lead`, acceptor `security`).
- **fallback and linking** — TKT-242-gated (DRI `frontend-lead`, acceptor `security`).

**step-up UX** is excluded: no elevation or step-up screen is specified here.

No ADR-017 §6 OPEN value is decided by this artifact, and accepted ADR-017a's D1–D3 are
rendered without amendment. TKT-242's device-matrix report and recovery-kit flow review
remain the evidence that gates the three named values.

---

## 7. Implementation handoff

TKT-404e and TKT-404f implement this artifact verbatim: the same enrollment join, the
same three-state contract per flow, the same generic error, and the same invariant. Where
the frozen memory of a probe result is needed to select the login path, it stays in
non-blocking metadata and never becomes visible copy, a control, a timing cue or a
badge. Any divergence requires a dated decision row in TKT-404b and the parent TKT-404
before it lands.
