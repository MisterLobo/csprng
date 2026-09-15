# Product glossary — jargon → canonical term

> Standing reference for all user-visible copy work (`apps/web` build,
> onboarding/auth recurrences, future mockups). Seeded from the TKT-097
> front-door term map; audience vocabulary from the architecture docs.
> Owner: ui-ux-design. Status: living reference — update via ticket with
> reasoning per entry.

## Authority and conflict-deference rule

1. **TKT-046 CTA labels win on conflict.** The reviewed CTA vocabulary
   ("Start Free Trial" / "Book a Demo" / "Become a Partner" / "Sign Up")
   is a contract — this glossary never overrides it.
2. **Architecture docs win on precision conflicts.** Where user-friendly
   wording and arch precision disagree (tenancy keys, role scopes, key
   paths, pricing rules), the arch doc is the source of truth and this
   glossary is display guidance only.
3. **Code and identifiers are out of scope.** Role codes (`org_admin`,
   `b2.org_admin`, `c.provider`), `data-*` attributes, CSS classes, route
   and file names stay jargony internally; only rendered prose changes.

Sources cited per entry as `file:line` or `TKT-NNN` so any entry can be
traced back without guessing.

## Scope

- In scope: rendered user-visible strings — headings, body copy, buttons,
  helper text, `aria-label`s, browser-tab `<title>`s.
- Out of scope (TKT-097 exemptions, carried over): code comments,
  `data-*`/`id`/`class` internals, `href` targets, literal filename
  displays in reviewer cross-reference cells, reviewer-only preview chrome
  that names a file rather than describing a concept.
- Provenance: the 14-row TKT-097 term map lives in
  `docs/tickets/TKT-097-front-door-plain-language.md` (Decision log);
  this file promotes it to a standing reference. Front-door sweep itself
  was front-door-only by supervisor scoping — onboarding/auth recurrences
  are follow-up-patch material, not covered here.

## Jargon → canonical map (from TKT-097)

| Jargon term                              | Canonical replacement                                 | Usage note — use it like this                                                                                               | Source                                                                                   |
| ---------------------------------------- | ----------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `console`                                | `workspace` (org-admin surfaces); `account` (generic) | "Open workspace" for signed-in org destinations; "go straight to your account" when one line covers all three audiences     | TKT-097 Decision log 2026-09-15 (`console` row)                                          |
| `tenant*`                                | `organization*`                                       | `tenant-admin` → "organization admin"; `tenant settings` → "organization settings"; never expose the partition key in prose | TKT-097 Decision log 2026-09-15 (`tenant*` row); TKT-049 conventions                     |
| `tenant scope`                           | `organization`                                        | "Same user, different organization access" — scope is a mechanism word                                                      | TKT-097 Decision log 2026-09-15 (`tenant*` row)                                          |
| `per-tenant audit`                       | `audit log`                                           | Drop the scoping prefix in UI; scoping lives in arch docs, not headings                                                     | TKT-097 Decision log 2026-09-15 (`tenant*` row)                                          |
| `tenant isolation`                       | "each organization's data stays separate"             | Keep the plain-language _reason_ where it justifies a restriction (e.g. invite-only signup)                                 | TKT-097 Decision log 2026-09-15 (`tenant*` + ADR-011 rows)                               |
| `org_admin`, `b2.org_admin`              | `Organization admin`                                  | Role codes are backend identifiers (JWT claims); display label loses zero information                                       | TKT-097 Decision log 2026-09-15 (`org_admin` row); `docs/architecture/overview.md:14-22` |
| `c.provider`                             | `Provider`                                            | Drop the code, keep the adjacent plain label                                                                                | TKT-097 Decision log 2026-09-15 (`org_admin` row)                                        |
| `provision*` / `provisioning`            | `set up` / "prepare your space behind the scenes"     | Always keep both phases explicit: automatic invisible prep first, then the guided 4-step wizard                             | TKT-097 Decision log 2026-09-15 (`provision*` row); TKT-046 two-phase model              |
| `OAuth`                                  | Dropped — "Sign up with Google or email"              | Users act on brand + action ("Continue with Google"), never on protocol names                                               | TKT-097 Decision log 2026-09-15 (`OAuth` row); TKT-045 login/register copy               |
| `org` (standalone)                       | `organization`                                        | Spell it out; matches the reviewed "Configure Your Organization" header                                                     | TKT-097 Decision log 2026-09-15 (`org` row); TKT-046 acceptance copy                     |
| `async`, `invisible` (mechanism adverbs) | `automatic`, `behind the scenes`                      | Promise what the user feels ("you don't have to do anything"), not the mechanism                                            | TKT-097 Decision log 2026-09-15 (`async` row); TKT-046 phase-1 expectation               |
| `ADR-011` (bare citation in UI)          | Plain paraphrase or dropped                           | Users cannot resolve ADR codes; keep the _why_ in plain words where it justifies a restriction                              | TKT-097 Decision log 2026-09-15 (ADR-011 row)                                            |

## Deliberate KEEPs (jargon-looking terms we keep, with reasoning)

| Term kept                                               | Why it stays                                                                                                                                       | Source                                                                                    |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `dashboard` ("Provider Dashboard", "Go to Dashboard")   | Widely understood consumer language with canonical precedent as a provider-facing feature name; replacing it buys churn with no comprehension gain | TKT-097 Decision log 2026-09-15 (`dashboard` row); `docs/architecture/monetization.md:84` |
| `SMB` ("SMB / Self-Service")                            | The business buyers' own vocabulary (Jacob's law — use their term); spelling it out adds clunk on cards contrasting with "Enterprise"              | TKT-097 Decision log 2026-09-15 (`SMB` row)                                               |
| Journey step codes (`T1`, `P0`, `P1`, `C1–C3`, `T1–T4`) | They cross-link reviewed journeys (TKT-044 steps); stripping them breaks reviewer traceability — plain-ify the words _around_ them instead         | TKT-097 Decision log 2026-09-15 (journey-codes row)                                       |
| `SSO` / `SAML` / `OIDC` on the enterprise SSO page      | Enterprise buyers know SSO; flagged triage-only in TKT-097, not a blanket replacement — do not apply the `OAuth` drop rule here                    | TKT-097 recurrence report (`sso-login.html:222`)                                          |

Plain-words-around-codes pattern (apply everywhere codes are kept):
`T1 (sales-provisioned)` → "T1 (set up by sales)";
"same T1–T4 wizard" → "same 4-step wizard"; "target T1" → "step 1 of setup".

## Audience vocabulary (canonical actors and labels)

| Canonical term           | Meaning / when to use                                                                                                                                               | Source                                                     |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| `B1` — Platform operator | The platform owner/vendor; operates the white-labeled platform. Never shown to end users as "B1" — use "platform team" in prose                                     | `docs/architecture/overview.md:22`                         |
| `B2` — Service provider  | Tutors, recruiters, professional coaches, regulated counsellors offering services. Display as "Provider"                                                            | `docs/architecture/overview.md:22`                         |
| `C` — Consumer / Client  | Learners, contractors, clients booking sessions. Display as "Client" in provider-facing UI, "you" or "client" in consumer UI                                        | `docs/architecture/overview.md:22`                         |
| `Organization`           | A B2 tenant presented as a customer-facing entity. The audience word for the tenancy partition — never "tenant" in prose                                            | TKT-049 conventions; TKT-097 `tenant*` row                 |
| `Organization admin`     | The org's administrator role (code `org_admin` / `b2.org_admin` stays internal). Ambiguity guard: never shorten to "Admin" — collides with the B1 platform operator | TKT-049/050 conventions; TKT-097 `org_admin` row           |
| `Provider`               | A B2 service provider, org-employed or independent (code `c.provider` stays internal)                                                                               | TKT-049/050 conventions; TKT-097 `org_admin` row           |
| `Client`                 | A C consumer from the provider/org point of view                                                                                                                    | TKT-049/050 conventions                                    |
| `Org-employed provider`  | Provider whose session rate is set by the organization; org pays the platform (org-tier subscription)                                                               | `docs/architecture/monetization.md:105-110`                |
| `Independent provider`   | Org-less provider setting their own rate; 0% platform fee; individual subscription                                                                                  | `docs/architecture/monetization.md:105-110`; TKT-098 Doc A |
| `Workspace`              | The signed-in org-admin destination ("Open workspace")                                                                                                              | TKT-097 `console` row                                      |
| `Account`                | The generic signed-in destination when one line covers all audiences                                                                                                | TKT-097 `console` row                                      |
| `Enterprise`             | Contrast term to `SMB` on buyer-facing cards                                                                                                                        | TKT-097 `SMB` row                                          |

## Copy tone

Plain product language per `read.txt` privacy principles: short sentences,
no mechanism words, every restriction carries its plain-language why.
When in doubt, the friendlier term wins — and the call gets recorded here
with reasoning.

## Open questions

- Enterprise SSO vocabulary (`SSO`/`SAML`/`OIDC`) triage is still pending
  (follow-up patch on `docs/design/auth/sso-login.html`) — this glossary
  records the keep-pending-triage, not the final call.
- Onboarding/auth recurrence sweep (TKT-097 recurrence report) may add
  entries; append with source + reasoning, never silently.
