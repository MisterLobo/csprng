# Ticket: Noop email sender (console print) behind a real interface

- **Type:** feature
- **Tags:** backend
- **Status:** done (gates green 2026-09-15; see Verification)
- **Responsible agent:** backend-dev
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-049 (tenant journey — invite issuance), TKT-050 (provider invite accept), TKT-070 (assumes T2 email delivery)

## Goal

Invite (and future notification) delivery goes through a real `EmailSender` interface whose default implementation is a noop that prints the email to the console/log — so delivery is wired, observable in dev, and swappable for SMTP/SES later without touching call sites.

## Background / context

User-directed 2026-09-15 after the B1-wizard email audit (verdict: nothing sends email anywhere): add a noop sender that prints to console. Known facts from the audit:

- `apps/core/internal/journey/service.go:651-696` `CreateInvitation` mints + inserts the token and returns a token-free view; comments claim "delivery via email/SMS link only" with no send call. The web T2 page promises "They will receive an email/SMS link" on a row-only write (false promise until delivery exists).
- `admin_email` (T1) is validated then dropped (`service.go:326-347`, `model.go:18-32`) — out of scope here; T4 notice stays a follow-up.
- `b1 grant` CLI stdout relay stays as-is (out of scope).

## Scope

- In scope:
  - `EmailSender` interface in `apps/core` (journey or notify-adjacent package, owner's recorded placement): `Send(ctx, to, subject, body[, inviteURL])`-shaped method — owner fixes the exact shape with reasoning (keep minimal: to/subject/body, plain text).
  - Console/noop implementation (structured log print: to, subject, accept URL with token) wired as the default behind config (env-gated or default-on in dev — owner's recorded choice; must never print tokens at `info` in a prod profile — document the level/redaction rule).
  - Wire exactly one call site: post-`Invitations.Insert` in `CreateInvitation` (invite delivery with accept URL built from the existing `PROVIDER_INVITE_ACCEPT_PATH` convention / ticket-known landing route).
  - Replay/idempotency: the existing no-resend-on-replay path (`service.go:669-675` rationale) must NOT re-send — record the rule + test.
  - Unit tests: interface fake asserting send-called once on create, send-skipped on replay; noop impl test asserting output contains to/subject/URL (log capture or buffer injection — owner's choice).
- Out of scope / non-goals:
  - Real SMTP/SES/vendor sending (follow-up; the interface is the seam).
  - T4 completion notice (needs `admin_email` persistence first — separate ticket).
  - B1 grant notice, SMS channel, templates/HTML, retry/bounce (documented as follow-ups).
  - Changing the token-never-in-response contract (noop prints server-side only; token still never leaves toward a response).

## Plan

1. backend-dev: implement + test per scope (work under this ticket, append decisions with reasoning to Decision log).
2. backend-testing: `go test` on touched packages + coverage note; backend-qa: `go vet` on touched packages.
3. Supervisor: verify gates, owner commit, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                               | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                               | Alternatives rejected (and why)                                                                                                                                                                                                              |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) Interface + noop-console now, single call site (invite insert)                                                                                                            | User explicitly scoped to a noop that prints; the interface (not the transport) is the durable value — future SMTP/SES swaps without call-site churn. One call site keeps the change reviewable; T4/B1/SMS stay follow-ups with their own prerequisites (admin_email persistence, etc.).                                                                                                                                                | Real vendor send now (rejected: needs credentials, license review, retry design — overshoots the instruction) / wiring T4 too (rejected: admin_email is dropped pre-DB; no address to send to)                                               |
| 2026-09-15 | (backend-dev) Placement: seam lives in `internal/journey/email.go`, same package as its only call site                                                                                 | A new `notify` package for one call site is ceremony with no second consumer yet; co-location keeps the seam, its redaction rule, and the call site reviewable in one diff. If T4/B1/SMS follow-ups add more senders, extracting a package then is cheap.                                                                                                                                                                               | New `internal/notify` package now (rejected: premature abstraction — one interface, one impl, one caller)                                                                                                                                    |
| 2026-09-15 | (backend-dev) Method shape: `Send(ctx, to, subject, body string) error` — no `inviteURL` param                                                                                         | Keeps the interface channel-generic so T4/B1 follow-ups reuse it unchanged; the caller embeds the accept URL in the plain-text body. An invite-specific param would special-case the seam to its first caller.                                                                                                                                                                                                                          | `Send(ctx, to, subject, body, inviteURL)` (rejected: bakes invite semantics into a generic seam; URL-in-body covers it with zero extra surface)                                                                                              |
| 2026-09-15 | (backend-dev) Env gate: default-on in dev via `NewNoopEmailSenderFromEnv()`; silent in prod unless forced                                                                              | Dev-ergonomics (visible delivery) is the point of the ticket, so opt-out (`CSPRNG_EMAIL_NOOP=0/false/off/no`) beats opt-in; but invite tokens are bearer credentials, so a prod profile (`CSPRNG_ENV`/`APP_ENV=production`) must never print them — silence is the fail-closed default there, re-enableable only via explicit `CSPRNG_EMAIL_NOOP_FORCE=1`. Documented in `email.go` header per TKT-070 credential-adjacency discipline. | Opt-in everywhere (rejected: invites would silently not-deliver in dev, re-creating the "false promise" audit finding) / log-level-only gating (rejected: levels get reconfigured; an explicit silent type is harder to accidentally enable) |
| 2026-09-15 | (backend-dev) Accept URL: Go `DefaultInviteAcceptPath` mirroring web `PROVIDER_INVITE_ACCEPT_PATH`; base = `Config.InviteAppBaseURL` → `CSPRNG_APP_BASE_URL` → `http://localhost:3000` | Core cannot import the TS constant, so a Go mirror with a pointer comment is the cheapest contract pin (both change together, recorded in both tickets). Config-first keeps the domain pure/deterministic for tests; env covers deploy without code change; localhost fallback keeps dev working with zero config. Token travels as `?token=` per the TKT-050 sketch.                                                                   | Importing the path from gateway at runtime (rejected: cross-runtime coupling for a constant) / hardcoding full URL (rejected: breaks across envs)                                                                                            |
| 2026-09-15 | (backend-dev) Replay never re-sends; send failure keeps the 201                                                                                                                        | The send sits after `Invitations.Insert`, past the idempotency replay early-return — so a replayed key structurally cannot re-send (a second email would deliver a superseded link). On sender error the invite row is the source of truth: failing the request would push client retry into a duplicate row (no idempotency outcome stored yet), so delivery is best-effort with a stderr warning. Both rules are unit-tested.         | 5xx on send failure (rejected: retry → duplicate invite rows, worse than a missed console print for a dev-only sender)                                                                                                                       |
| 2026-09-15 | (backend-dev) Nil-safe `Service.Mail` + explicit server wiring; shared test fixture silenced                                                                                           | `mailer()` defaults to the env-gated noop (same nil-safe idiom as `provisioner()`), so existing constructors/tests compile unchanged; `newJourneyService` wires `NewNoopEmailSenderFromEnv()` explicitly in both branches so the default is visible, not accidental. The shared journey fixture uses `SilentEmailSender` for suite-output hygiene; delivery paths are covered by dedicated fake/noop tests.                             | Panic-on-nil Mail (rejected: breaks every existing constructor) / leaving fixture on noop default (rejected: sprays fake tokens across all existing test output)                                                                             |

## Acceptance criteria

- [x] `EmailSender` interface exists with a console-print noop default; construction/wiring documented (env gate + log-level/redaction rule). (`email.go`: `Send(ctx,to,subject,body)`, `NoopEmailSender`→`Out`, `NewNoopEmailSenderFromEnv`; prod silent unless `CSPRNG_EMAIL_NOOP_FORCE=1`; both `newJourneyService` branches wired.)
- [x] `CreateInvitation` sends exactly once per new invitation (accept URL with token in the printed body); replay path sends nothing. (`TestCreateInvitationSendsOnce`, `TestCreateInvitationReplaySkipsSend`, send-failure-keeps-201.)
- [x] Token still never appears in any API response (existing contract holds; server-side print only). (Existing token-never-in-response tests pass; response stays token-free view.)
- [x] Unit tests green for touched packages; `go vet` clean on touched packages. (Journey scoped run 79.2% coverage, new fns 80–100%; `go vet` both packages clean; full-package `TestBunAdapterIntegration` panic proven pre-existing/other-slice.)
- [x] No SMTP/vendor deps added to `go.mod`. (Grep-clean; stdlib imports only.)

## Verification

Supervisor-verified 2026-09-15 via subagent gates (backend-dev implement, backend-testing tests+coverage, backend-qa vet — reports in ticket context):

- Tests: 6/6 new email tests pass; journey package 79.2% statements with integration panic skipped (pre-existing uuid panic, other slice, needs live Postgres).
- Vet: `go vet ./internal/journey/ ./internal/server/` exit 0, zero diagnostics.
- Deps: no SMTP/vendor additions.
- Commits (owner): `61b7186` (`feat(core): noop console email sender for invites`, `Refs: TKT-099`) — 5 files, 362 insertions, foreign-hunk check clean (other slices' files left unstaged). No push.

## Risks / open questions

- Console token printing vs log-hygiene rules (TKT-070 credential-adjacency discipline): console-print of invite tokens is dev-ergonomics by explicit user request, but the level/redaction rule must be written down so a prod profile never info-logs tokens.
- The T2 "Invite sent" UI copy becomes _less_ false (delivery attempted + console-observable) but real inbox delivery is still unwired — track the vendor follow-up, don't claim otherwise.
- Workspace is dirty with other slices' work; stage only owned files.
