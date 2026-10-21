<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-290c — Web: the provider card renders the bookable availability

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** author/cutter supervisor; implementer(s) (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Parent:** [TKT-290](TKT-290-discovery-refresh-safe-search-availability.md)
- **Depends:** [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) (the card component extraction this slice edits), [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) (the card contract this slice renders)

## Goal

When this ticket is done, a provider card on the search results shows the provider's **bookable availability**: the next bookable slot as an absolute date-time when there is one, `No open slots in the search window` when availability was read and nothing is free, and `Availability unknown` only when availability genuinely could not be read — instead of showing `Availability unknown` for every provider.

## Background / context

Child of [TKT-290](TKT-290-discovery-refresh-safe-search-availability.md). This slice owns the parent's **web card render** lane (Plan step 3). The parent's `## Implementation details` section holds the **card contract** — the JSON the browser receives and the pinned copy for each of the three states. This ticket inherits that contract verbatim and does not restate it.

The defect, verified in the tree: the card's parser reads `entry.availability` and falls back to the literal `'Availability unknown'` when the field is absent ([`apps/web/src/app/page-pipeline-demo.tsx:104-120`](../../apps/web/src/app/page-pipeline-demo.tsx#L104)), and the gateway's card never carried that field at all — so every card rendered the fallback. [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) closes the gap on the wire; this slice closes it in the rendering.

**Why this slice never touches `page-pipeline-demo.tsx`.** [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) extracts the card into `apps/web/src/app/discovery/components/provider-card.tsx` (behavior-preserving) so that this slice and that one never edit the same lines of `page-pipeline-demo.tsx` in the shared tree. This slice edits **three** files: the extracted component, the component's spec, and the **page spec's card fixtures** (`apps/web/src/app/page-pipeline-demo.spec.tsx`) — never `page-pipeline-demo.tsx` itself.

## Scope

### In scope

- The card's **parser**: read the `availability` object from the gateway's card — `{state, slot_count, slots[]}` — and keep every well-formed card, including one whose `availability` is missing or malformed.
- The card's **state mapping**: `available` / `unavailable` / `unknown` → the three pinned lines.
- The card's **render**: the next bookable slot's absolute date-time, rendered in the browser's locale and timezone.
- The card's **spec**: one case per state, plus the malformed-availability case **and the contradictory-state case** (a `state` of `'available'` with no slots in the list renders `unknown`, not a next-slot line with nothing behind it).
- **`apps/web/src/app/page-pipeline-demo.spec.tsx`'s CARD FIXTURES** — this slice's own change to that file. The page spec's card fixtures carry `availability` as a **string** (`page-pipeline-demo.spec.tsx:86,87,91,92`) and lines 214, 215 and 237 assert those strings render; under this slice's fail-safe parse a string `availability` is malformed, so the card would render `Availability unknown` and those assertions would fail. The fixtures must change **shape** — to the object the gateway now sends — and that is this slice's edit. [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) owns the same file's **transport** cases (f) and (g) and lands **before** this slice, so the two edits are sequential and not a concurrent interleave.

### Out of scope / non-goals

- **The transport.** The page's fetch targets and the server-side proxy are [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md)'s slice. This slice does not touch `page-pipeline-demo.tsx`.
- **The wire contract.** The proto, the core join, and the gateway DTO are [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md)'s slice.
- **The relative "Next available: Today" label.** Out of scope by the parent's Decision log — "Today" must be computed against the **server-composed** window start (`[today 00:00:00Z, +7d)`, [`apps/gateway/src/discovery/dto.ts:229-234`](../../apps/gateway/src/discovery/dto.ts#L229)), not the browser clock, and the window is not on the wire. This slice renders an **absolute** instant.
- **The slot list itself.** The card renders the **next** slot's date-time; it does not render a slot picker, a calendar, or a booking control.
- **Any change to the card's existing DOM contract.** The `provider-card`, `provider-name` and `provider-availability` test ids and the `aria-label` stay as they are.

## Implementation details

The **contract** — the JSON the browser receives and the pinned copy for each of the three states — is specified in the parent ticket's `## Implementation details` section, and this ticket **inherits it verbatim**. What follows is what belongs to this slice alone.

### The boundary

| Consumes | Boundary |
| --- | --- |
| The gateway's card JSON (`{name, provider_id, score, availability}`) | **Consumed, not owned.** [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) owns the wire shape; this slice owns the parser that reads it. |
| `apps/web/src/app/discovery/components/provider-card.tsx` | **This slice owns** the file's contents after 290a's extraction. 290a owns the extraction; after that, only this slice edits it. |
| `apps/web/src/app/page-pipeline-demo.tsx` | **Not this slice.** 290a owns it. This slice reads the component it renders. |
| The `Intl.DateTimeFormat` browser API | **Consumed.** No date library is added — the workspace ships none, and `Intl` is the platform. |

### The card's parsed shape

The card's own parsed type gains the availability object:

- `state` — one of `'available' | 'unavailable' | 'unknown'`.
- `slot_count` — the total bookable slots in the window, before the wire cap. The card does **not** render it; it is carried for the future slot picker and for the tests.
- `slots` — the bookable slots, earliest first, each `{start_utc, end_utc}`.

**The parse is fail-safe in one direction only.** A **malformed or missing** `availability` object parses as `state: 'unknown'` — it is an absence of evidence. It must **never** drop the card: a card with a good name and a broken availability object is still a card, and the user must see it. The existing **name** guard (a card with an empty or non-string name is dropped) is **kept exactly as it is** — it is the guard that a name is required.

**A `state` value outside the three known ones** parses as `'unknown'`. A `state` of `'available'` with **no** slots in the list is a contradiction; it renders as `unknown`, not as a next-slot line with nothing behind it.

### The pinned copy

| state | rendered line |
| --- | --- |
| `available` | `Next available: ` + the **absolute** date-time of `slots[0].start_utc` |
| `unavailable` | `No open slots in the search window` |
| `unknown` | `Availability unknown` — the existing string, unchanged ([`page-pipeline-demo.tsx:116`](../../apps/web/src/app/page-pipeline-demo.tsx#L116)), now used **only** for the genuinely-unknown case |

The absolute date-time is rendered with `Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })` — the browser's locale and timezone. The `undefined` locale is deliberate: the user's own locale, not a fixed one.

**The rendering must not crash on a malformed instant.** `slots[0].start_utc` that does not parse as a date renders as `unknown`, not as `Invalid Date`.

### The page spec's availability assertions — the required form

The page spec's three render assertions (today at `apps/web/src/app/page-pipeline-demo.spec.tsx:214,215,237`) must assert the availability line **by the `provider-availability` test id**, and must assert the **pinned copy** as well as the id. The required shape, because `getByTestId` throws when two cards render:

```ts
expect(
  screen.getAllByTestId('provider-availability').map((e) => e.textContent),
).toContain('No open slots in the search window');
```

`getAllByTestId`, never `getByTestId`. The assertions must cover the **`unavailable`** state's pinned copy specifically — it is the one line that proves the card renders the **state** rather than a constant — and the `available` state's `Next available: ` prefix.

### The contradictory-state case — its title is fixed

The card's spec carries a case for the contradictory state — a `state` of `'available'` with **no** slots in the list, which must render `unknown` — and the case's **title contains the word `contradictory`**, so AC5 can anchor on it:

```ts
it('contradictory state: available with no slots renders unknown', () => { … });
```

The title is fixed in the contract because AC5 anchors on it: without a name the rule is a stated sentence with no enforcement point, and an implementation that dropped the branch (and its case) would turn every other bar green.

### The card's DOM contract

The card keeps its existing markup and test ids: the `provider-card` list item, the `provider-name` div, the `provider-availability` div, and the `aria-label` on the list. **Only the text inside `provider-availability` changes.** The slot list itself is not rendered.

## Prerequisites

None. No database, no cluster, no running service, no port-forward. The card's spec is a unit test.

## Plan

1. Extend the card component's parsed type and parser with the `availability` object, fail-safe as specified.
2. Implement the state-to-line mapping and the absolute date-time rendering.
3. Extend the card's spec: one case per state, plus the malformed-availability case and the contradictory-state case.
4. Gates: the card's scoped suite plus the page spec's suite, `tsc`, and `eslint` scoped to `src` from `apps/web`.
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and the static analysis; grade the ticket's implementation-detail quality on the A+ to F scale (B- floor); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **The three states render three different lines; `unknown` keeps the existing string.** | `unavailable` is a **verified negative** (availability was read and nothing is free) and `unknown` is an **absence of evidence** (it could not be read). Rendering both as one line would tell a consumer that a provider has nothing free when the truth is that nobody checked — a false negative presented as a fact. The parent's Decision log records the same reasoning on the wire side; the two must agree, or the card would re-conflate what the state enum was built to separate. The `unknown` string is the one already shipped ([`page-pipeline-demo.tsx:116`](../../apps/web/src/app/page-pipeline-demo.tsx#L116)), so the genuinely-unknown case does not change what a user sees today. | **One line for both `unavailable` and `unknown`** (rejected: it re-conflates the two facts the `AvailabilityState` enum exists to keep apart); **hiding the availability line entirely when it is unknown** (rejected: a blank line reads as a rendering bug, and the current behaviour is an explicit string). |
| 2026-10-21 | **The card renders the next slot's ABSOLUTE date-time, not the mockup's relative "Today".** | "Today" must be computed against the **server-composed** window start (`[today 00:00:00Z, +7d)`, [`dto.ts:229-234`](../../apps/gateway/src/discovery/dto.ts#L229)), not the browser's clock: a browser in UTC+8 at 08:00 local is on the previous UTC day and would render the wrong "Today". The window is not on the wire, so the relative label cannot be rendered correctly without a separate wire change. An absolute instant needs no window and has no clock-skew bug. The parent's Decision log records the same ruling. | **Relative labels now** (rejected: wrong against the server's day boundary, as above); **echo the window on the response and compute against it** (rejected as out of scope — it needs a proto change to `SearchResponse`, the orchestrator's window plumbed onto `pipeline.Result`, and a new export of the module-private `composeTimeWindow`; named as a follow-up in the parent's Risks). |
| 2026-10-21 | **A malformed or missing `availability` object renders `unknown` and never drops the card.** | The card is identified by its **name**; the availability is an attribute of it. Dropping a card because one attribute is malformed would hide a provider the user could have booked — the opposite of the intent. The name guard (an empty or non-string name drops the card) stays exactly as it is, because it is the guard that a name is required. | **Dropping a card whose `availability` is malformed** (rejected: it hides a provider over a cosmetic defect); **treating a malformed availability as `available`** (rejected: it would assert a booking opportunity that was never verified); **defaulting a malformed availability to `unavailable`** (rejected: same failure as the first, with a different wording). |
| 2026-10-21 | **The date-time is rendered with `Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeStyle: 'short'})`, with no date library added.** | The workspace ships no date library, and `Intl` is the platform: it honours the user's locale and timezone for free, which is exactly what an absolute instant needs. `dateStyle`/`timeStyle` give a readable medium-precision rendering without a hand-rolled format string. | **A date library (dayjs, date-fns, luxon)** (rejected: a new dependency for a rendering the platform already does, and the repo's license-first rule makes every new tool a cost); **a hand-rolled `toLocaleString` format string** (rejected: it fixes a format the platform localises better, and it is the kind of detail that drifts from the AC); **rendering the raw RFC 3339 string** (rejected: it is machine-readable, not human-readable, and it would show UTC to a user in another zone). |
| 2026-10-21 | **This slice owns the page spec's CARD FIXTURES — `apps/web/src/app/page-pipeline-demo.spec.tsx` is in this slice's scope, not only in 290a's.** | The promotion review's technical lane proved the gap with the file's own bytes: the page spec's card fixtures carry `availability` as a **string** (`page-pipeline-demo.spec.tsx:86,87,91,92`) and lines 214, 215 and 237 assert those strings render. Under this slice's fail-safe parse a string `availability` is malformed, so the card renders `Availability unknown` and those three assertions fail — with the file owned by neither child, which would make this slice's own close bar unmeetable inside its scope. The fixtures must change **shape**, not merely content: the relative "Today"/"Tomorrow" strings the mockup uses are also the labels the parent's Decision log rejects in favour of absolute instants. [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) owns the same file's **transport** cases (f) and (g) and lands **before** this slice, so the two edits are sequential, not a concurrent interleave. | **Leaving the page spec to 290a** (rejected: 290a's extraction is behavior-preserving by contract and lands before the new card contract exists, so it cannot convert the fixtures to a shape that is not yet on the wire); **teaching the parser to accept a string `availability`** (rejected: it would preserve a shape the wire no longer produces, and a pre-rendered label is exactly the presentation concern this slice owns); **dropping the page spec's three assertions** (rejected: they are the page-level regression guard for the card contract). |
| 2026-10-21 | **AC8's lint clause carries its OWN working directory, AC7 carries the page-spec shape anchor, and the Background's "exactly one file" sentence is corrected — superseding the earlier Background wording without rewriting it.** | The promotion review's pass-3 technical lane measured `npx eslint src` **from the repo root** as exit 2 with "No files matching the pattern" — `src` does not exist at the root — and measured `npx eslint apps/web/src` from the root as **not equivalent**, because the root `eslint.config.mjs` does not carry the web project's plugin set (29 warnings against the web form's 26). A bar an agent runs from the root would have produced a false red on a correct implementation, and the lane noted that the session log's own "from the repo root" phrasing was falsified by that measurement. The clause now names its working directory explicitly, and the sibling 290a's identical clause was corrected the same way. Separately, the lane proved that this slice's page-spec fixture change had **no mechanical bar**: an implementer who left the fixtures as strings and weakened or deleted the three assertions at `page-pipeline-demo.spec.tsx:214,215,237` would still turn every other bar green — a stated rule with no enforcement point. AC7 now carries three greps that measure **0** today, and deliberately does **not** anchor on `Next available` (already 7 occurrences, non-discriminating). The Background's "touches exactly one file" sentence is superseded here rather than rewritten: the slice edits three files, and never `page-pipeline-demo.tsx`. | **Running the lint from the repo root** (rejected: `src` does not exist there — a false red on a correct implementation); **`npx eslint apps/web/src` from the root** (rejected: the wrong plugin set, so the result is not the web project's lint); **editing `apps/web/jest.config.cts` or the root eslint config** (rejected: shared configuration, and the bar needs a working directory, not a config change); **anchoring on `Next available`** (rejected: 7 occurrences today, so it discriminates nothing). |
| 2026-10-21 | **The `## Audit` testing row is SCOPED to this slice's own suites, and AC7 now carries a SECOND, independent anchor for the page-level availability ASSERTION — not only for the fixture shape.** | The promotion review's pass-4 technical lane measured `npx nx run @csprng/web:test` red at HEAD on the **four** foreign suites this ticket's own AC7 names, while the ticket's Plan step 5 says "run the ticket's **scoped** suite" — so the Audit row contradicted the ticket's own plan and its own baseline ruling. The lane also built a **mutant** (in `/tmp`, the repo untouched) that converted the four string fixtures to the object shape **and deleted the three render assertions** at `page-pipeline-demo.spec.tsx:214,215,237`: all three of AC7's shape greps passed on it, and the remaining page assertions stayed green. So the shape greps catch the fixture **shape** and nothing else, and the Decision log's rejection of "dropping the page spec's three assertions" had **no enforcement point** — the promotion procedure's own droppable-rule class. AC7 now carries a `provider-availability` anchor (measured **0** today — the page spec asserts the card by `provider-card`/`provider-name` but never by the availability line) **and** a negative anchor forbidding the string form (measured **4** today), and AC7's prose now says exactly which conjunct each anchor catches. The Audit row is scoped to the slice's own suites, matching the 290b row fixed in `62c81b60`. | **Keeping the whole-project Audit run** (rejected: it is red by construction on four foreign suites, and the ticket's own AC7 says the family is not gated on suites it cannot produce); **anchoring only on the fixture shape** (rejected: the mutant proves the shape greps do not catch a deleted assertion); **anchoring on `Next available`** (rejected: 7 occurrences today, so it discriminates nothing). |
| 2026-10-21 | **AC7's page-spec assertion anchors are now an `expect(...provider-availability` grep PLUS a pinned-copy grep, and the required assertion form is stated in `## Implementation details` — superseding the bare-token anchor the pass-4 fix added, which the pass-5 lane proved both false-reds a correct implementation and fails to catch a weakened one.** | The promotion review's pass-5 technical lane built **four mutants** (in `/tmp`, the repo untouched). Mutant **B** — a complete, correct implementation: the fail-safe parse, the three-state rendering with the pinned `Intl` call, the fixtures in the gateway's object shape, and the three render assertions updated to the pinned copy exactly as `## Files touched` prescribed — was **GREEN** under jest yet **RED** under AC7, because the bare `provider-availability` token grep does not match a **text** assertion on the pinned copy. And mutant **D** — the very case AC7's prose names, the three assertions **weakened** to a count check — was **GREEN** under jest AND **GREEN** under all five greps. So the anchor the pass-4 fix added was a **token** grep where the prose claimed an **assertion** grep: it false-reds a faithful implementation and still lets the dropped assertion through, which is the promotion procedure's droppable-rule class. The bar now requires the token **inside an `expect(`** and requires the **pinned copy** to be asserted, and `## Implementation details` states the required assertion form — `getAllByTestId('provider-availability')`, never `getByTestId`, because `getByTestId` throws when two cards render — and which states' copy the assertions must cover. | **Keeping the bare-token anchor** (rejected: mutant B false-reds a correct implementation and mutant D passes — it enforces neither); **anchoring only on the pinned copy** (rejected alone: it would not require the assertion to be written against the availability line at all, so a spec asserting the copy in an unrelated place would pass); **dropping the page-spec anchors** (rejected: the Decision log's rejection of "dropping the page spec's three assertions" would again have no enforcement point). |
| 2026-10-21 | **AC7's assertion anchor is now MULTI-LINE tolerant and its copy anchor now requires the copy to be ASSERTED, and the contradictory-state case has a FIXED title with its own anchor — superseding the pass-5 anchors, which the pass-6 lane proved both false-red the ticket's own prescribed form and fail to catch a weakened assertion.** | The promotion review's pass-6 technical lane rebuilt the mutant set and found the pass-5 anchors had **relocated** the same false-red class rather than closing it. Mutant **B** — a complete, correct implementation written to the form the pass-5 fix set prescribed — was **GREEN** under jest but **RED** under AC7, because the anchor was **line-oriented** and the repository's own formatter (`printWidth` 80, and `lint-staged` runs `prettier --write` on every staged `.tsx`) rewrites the single-line form into the multi-line form the ticket prescribes. The anchor is now `grep -czoP` — NUL-separated records with PCRE semantics — so it matches across lines and does not reject the prescribed shape. Mutant **E** (the assertions **weakened** to a count check, with the copy string present only in a **comment**) was **GREEN** under both the old and the pass-5 anchors, because a plain substring grep cannot distinguish *asserted* from *mentioned*; the copy anchor is now `grep -czoP "expect\([^;]*No open slots in the search window"`, which requires the copy inside an assertion. Mutant **F2** (the contradictory-state branch and its case removed) was green under every bar — the rule the pass-5 fix added to `## Scope` had **no enforcement point** — so the case's **title is now fixed** in `## Implementation details` and AC5 anchors on the word `contradictory`. The joint discrimination was measured: B and B2 green; A, C, D, E and F2 red. | **Keeping the line-oriented anchor** (rejected: it rejects the ticket's own prescribed form, and the repo's formatter manufactures that rejection); **keeping a plain substring copy grep** (rejected: it cannot tell an assertion from a comment); **dropping the contradictory-state anchor** (rejected: the rule would again be a stated sentence with no enforcement point). |

## Acceptance criteria

- [ ] **AC1** — The card component parses the `availability` object and keeps the three states.
  - Bar: `grep -c "availability" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "'available'" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "'unavailable'" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "'unknown'" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "slot_count" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "start_utc" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1.
- [ ] **AC2** — A card with `state: 'available'` and a slot renders the absolute next-slot date-time.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → exit 0 AND `grep -c "Next available" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1 AND `grep -c "start_utc" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1.
- [ ] **AC3** — A card with `state: 'unavailable'` renders `No open slots in the search window`.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → exit 0 AND `grep -c "No open slots in the search window" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1.
- [ ] **AC4** — A card with `state: 'unknown'` renders `Availability unknown`.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → exit 0 AND `grep -c "Availability unknown" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1 AND `grep -c "'unknown'" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1.
- [ ] **AC5** — A card whose `availability` is missing, malformed, or carries an unknown `state` renders `unknown` and is **not** dropped.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → exit 0 AND `grep -c "malformed" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1 AND `grep -c "slot_count" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1 AND `grep -c "'unknown'" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1 AND `grep -c "contradictory" apps/web/src/app/discovery/components/provider-card.spec.tsx` ≥ 1.
- [ ] **AC6** — The card's existing DOM contract is unchanged.
  - Bar: `grep -c "provider-card" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "provider-name" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "provider-availability" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "aria-label" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1.
- [ ] **AC7** — This slice's own web suites are green on the committed tree.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns='provider-card|page-pipeline-demo' --silent` → exit 0 AND `grep -c "start_utc" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1 AND `grep -c "slot_count" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1 AND `grep -cE "availability:[[:space:]]*\{" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1 AND `grep -czoP "expect\(\s*screen\.getAllByTestId\('provider-availability'\)" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1 AND `grep -czoP "expect\([^;]*No open slots in the search window" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1 AND `grep -cE "availability:[[:space:]]*'" apps/web/src/app/page-pipeline-demo.spec.tsx` = 0.
  **What each anchor catches — clause by clause, because the mutants proved each one is load-bearing.** (1) The three **shape** greps (`start_utc`, `slot_count`, `availability: {`) catch the page spec's card fixtures still carrying the **string** form. (2) `grep -czoP "expect\(\s*screen\.getAllByTestId\(\'provider-availability\'\)"` — the **assertion anchor**, and it is **multi-line tolerant** (`-z` splits the input into NUL-separated records and `-P` gives it PCRE semantics), because the repository's own formatter rewrites a single-line `expect(screen.getAllByTestId('provider-availability')…)` into the multi-line form the ticket prescribes: a line-oriented grep would reject the ticket's own prescribed shape. It requires the test id inside an `expect(`, so a comment mentioning it cannot satisfy it. (3) `grep -czoP "expect\([^;]*No open slots in the search window"` — the **copy anchor**: it requires the **pinned copy to be asserted**, not merely mentioned, so a *weakened* assertion (one that checks a count) and a comment that happens to quote the copy both fail. (4) The last clause is a **negative** anchor: it forbids the string form outright. Measured today: the three shape greps are **0/0/0**, the assertion anchor is **0**, the copy anchor is **0** (all fail-closed), and the string-form count is **4** (so the negative clause is red today, as it must be). (Do **not** anchor on `Next available` — it already appears 7 times in that file and discriminates nothing.) **Known baseline, recorded so a reader can tell a regression from a foreign red:** the web project has **four** committed-tree suites red at HEAD that this slice cannot produce — `apps/web/src/app/booking/booking.spec.tsx` (3 failures, `toBeInTheDocument` with no `jest-dom` setup), `apps/web/src/lib/auth/search-pipeline/hf-intent-parser.spec.ts` (2), `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts` (1), `apps/web/src/lib/rtc/interim.spec.ts` (1). The parent's Decision log records the same baseline and the ruling that this family is not gated on suites it cannot produce.
- [ ] **AC8** — The static gate is clean for the files this slice owns.
  - Bar: `(cd apps/web && npx eslint src)` → exit 0 AND `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 **or** exit 1 with **exactly** the three `TS2339` errors in `apps/web/src/app/booking/booking.spec.tsx` and no other diagnostic. **The lint clause carries its own working directory on purpose**: `src` does not exist at the repo root, so a root-relative `npx eslint src` exits 2 with "No files matching the pattern"; and `npx eslint apps/web/src` from the root is NOT equivalent, because the root `eslint.config.mjs` does not carry the web project's plugin set (`nx.configs['flat/react-typescript']`, `@next/next`) — measured: the root form reports 29 warnings against the web form's 26. The `tsc` clause stays root-relative, as the family's other bars are. (`apps/web/tsconfig.json` excludes `src/**/*.spec.ts` but not `*.spec.tsx`, so that committed, foreign file is type-checked; the lint bar is scoped to `src` because the whole-app lint also picks up untracked `wasm-pack` output under `apps/web/public/pkg/`, which is another lane's build artifact.)
- [ ] **AC9** — This ticket's `Status` is `done`, with the commit SHA and the QA rows cited in `## Audit`.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290c-web-provider-card-availability-render.md` = 1.

## Verification

- **The defect, proved at the source.** The card's parser falls back to `'Availability unknown'` when `availability` is absent ([`page-pipeline-demo.tsx:110-117`](../../apps/web/src/app/page-pipeline-demo.tsx#L110)), and the gateway never sent the field ([`dto.ts:77-85`](../../apps/gateway/src/discovery/dto.ts#L77)). AC1's bar proves the parser now reads the object; AC2 to AC5 prove each state's rendering.
- **The fail-safe, proved.** AC5's bar is a **positive** assertion — the card is present and its line is `Availability unknown`. A suite that merely proved the *absence* of a crash would prove nothing; this one proves the card still renders.
- **The DOM contract, proved.** AC6's bar pins the four test ids and the `aria-label` that 290a's extraction preserved, and the page spec (which asserts the same ids from the page's side) stays green under AC7.
- **Positive controls.** After 290a's extraction has landed and before this slice's change, `grep -c "'unavailable'" apps/web/src/app/discovery/components/provider-card.tsx` returns **0** (the component exists but does not yet know the state); after this change it returns ≥ 1. **The file does not exist at cut time** — `grep` exits 2 with "No such file or directory" until 290a lands it — so the "before" value is stated against the state 290a leaves behind, not against the cut. Those are the bars AC1 asserts, so a green AC1 is evidence the change actually landed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | supervisor (cutter) | Cut commit: `199ef5970ab65391319d78263dd82667092d82f5` | TKT-290c cut; its index row landed in the same commit; five corpus gates green for this slice |
| (pending) | testing | QA gate: `npx nx run @csprng/web:test -- --testPathPatterns='provider-card|page-pipeline-demo' --coverage` | (pending) |
| (pending) | QA | Static gate: `(cd apps/web && npx eslint src)` + `npx tsc --noEmit -p apps/web/tsconfig.json` (exit 0, or exit 1 with exactly the three `TS2339` errors in `booking.spec.tsx`) + impl-detail grade (A+ to F, B- floor) | (pending) |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only):** `node scripts/gate-doc-integrity.mjs` | (pending) (REGRESSION-class findings from `TKT-291`'s missing index row are that lane's — `grep -c 'TKT-290' <gate output>` = 0 — and this family's close is gated on that row existing; owner: project-manager with the TKT-291 lane) |
| (pending) | team lead | Close verdict + commits | (pending — ACs x/y ticked, Status → done) |

## Risks / open questions

- **This slice cannot start before [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) has landed**, because the component it edits is created by that slice's extraction. The contract it renders comes from [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md). Both dependencies are stated in the ticket header, and the plan is sequenced accordingly.
- **`slot_count` is carried but not rendered.** It is on the wire and in the parsed type so the future slot picker does not need a second contract change, and so the tests can assert the true total against the capped list. A reviewer may ask why an unread field is parsed — the answer is in the parent's contract.
- **The date-time rendering is locale-dependent, so the spec must not assert a fixed string.** It must assert the **rendered form** of the instant, computed the same way in the test — or assert the `Next available: ` prefix and the absence of the raw RFC 3339 string. A spec that hard-codes `Oct 21, 2026, 9:00 AM` passes on one machine and fails on another; that is a flaky-bar defect, and the AC bars above are written to avoid it.
- **The relative "Today" label stays out.** It needs the search window on the wire. Named follow-up in the parent's Risks.
- **A shared tree is in use.** Other lanes have uncommitted work in this repo. Stage by explicit pathspec; no blanket add, no stash, no restore.
- **No live-venue proof.** Hard rule 5 forbids an agent from starting services without an explicit instruction, so this slice's evidence is unit-level plus the composed parent proof, not a browser walk.

## Files touched (TKT-290c)

- `apps/web/src/app/discovery/components/provider-card.tsx` — the availability parser and the three-state rendering (pending)
- `apps/web/src/app/discovery/components/provider-card.spec.tsx` — the state cases and the fail-safe cases (pending)
- `apps/web/src/app/page-pipeline-demo.spec.tsx` — the page spec's **card fixtures** change shape (string `availability` → the object the gateway now sends) and their three render assertions are updated to assert the availability line **by the `provider-availability` test id** and the **pinned copy** (see `## Implementation details` for the required shape). 290a owns this file's transport cases and lands first (pending)
- `docs/tickets/TKT-290c-web-provider-card-availability-render.md` — this ticket (`199ef597`; this edit)
- `docs/tickets/README.md` — index row (`199ef597`)
- `docs/sessions/2026-10-21.md` — the cut session section (`199ef597`)
