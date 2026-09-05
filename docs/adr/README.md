# ADR index

Tracking for `docs/adr/`. Filename format: `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential). ADRs require review and acceptance before the relevant tickets may start; each ticket must link its ADR and record the acceptance.

Status lifecycle: `draft` (being written) → `pending` (submitted, awaiting reviewers) → `in-review` (under review) → `accepted` (approved; implementation tickets may start) or `closed` (rejected, or accepted-but-never-implemented/superseded — closing always records the reasoning).

Tags use the shared area vocabulary (`backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`; max 3 per ADR, most-specific first) in a `- **Tags:**` header line; the index table mirrors them in a Tags column once ADRs exist.

| ADR        | Title | Tags | Status |
| ---------- | ----- | ---- | ------ |
| _none yet_ | —     | —    | —      |

Upcoming: `ADR-001-e2ee-key-hierarchy.md` (E2EE scope, key hierarchy/lifecycle, blind indexes, opt-in storage) — planned once TKT-004 closes.
