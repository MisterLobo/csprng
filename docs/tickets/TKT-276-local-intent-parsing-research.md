<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Research — local intent parsing for non-English + urgency (deterministic vs NER vs local LLM)

- **Type:** research
- **Priority:** P9
- **Tags:** research, frontend
- **Status:** open
- **Responsible agent:** research-analyst
- **Agents (lifecycle):** Supervisor (author/cutter); research-analyst (researcher, pending); research-qa (QA, pending); research-lead (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Related lane ticket:** [TKT-106a](TKT-106a-client-pipeline.md) (client pipeline, `in-progress`)

## Goal

Decide **which local approach** parses the client's intent — the date/time anchor and the urgency — for non-English and open-ended queries, chosen on **measured weight, latency, and accuracy** rather than a hunch, so the i18n/intent scope can be built on evidence.

## Background / context

TKT-106a ships **English-only deterministic** parsing. Two gaps are now known and concrete:

1. **Non-English extraction.** `"bukas ng alas sais ng gabi"` (Tagalog: *tomorrow at six in the evening*) is grammatically hard — `alas sais` is a compound construction (`alas` + a Spanish-derived number), not a lookup. The parser's `time` vocabulary is English-only, and `LANGUAGE_RULES` covers only `es`/`fr`.
2. **Urgency / intent.** `"looking for a Math tutor for Friday exams"` with today = Thursday 4pm means the booking must be **before** Friday — not *on* it. The parser extracts `Friday` and builds the same window either way; the relationship (`for <event>` → *before*) lives in the preposition and noun, not the date.

**The binding constraint:** [ADR-035 D1 (Option G)](../adr/ADR-035-query-embedding-server-side-envelope.md) — **no free-form text** (raw, PII-filtered, or masked) and no client-computed vector cross the edge. [ADR-018 D2](../adr/ADR-018-discovery-search-pipeline.md) is **superseded** by ADR-035 D2 and must not be cited as a zero-text constraint: it states the *opposite* (the server receives `{PII-filtered_text, int8_vector, model_version}`). A server LLM is therefore out; any LLM must be **on-device**.

**Candidate sources (license-first, per `docs/architecture/license-policy.md`):**

| Candidate | What it is | License | Source |
| --- | --- | --- | --- |
| Deterministic table | per-language regex/vocabulary tables (the shape TKT-106a already uses) | n/a (own code) | `apps/web/src/lib/auth/search-pipeline/hf-intent-parser.ts` |
| Small multilingual NER | sequence-classification model extracting date/time spans, run via `Transformers.js` | model-dependent — must be checked | `apps/web` pins `@huggingface/transformers` `=4.3.0` |
| Small local LLM | generative model in-browser via `wllama` (WASM binding for llama.cpp) | **MIT** | <https://github.com/ngxson/wllama> |

## Scope

- In scope:
  - The three candidates above, measured against one shared test set.
  - A recommendation per task (extraction vs intent/urgency), with evidence.
- Out of scope / non-goals:
  - **Production adoption.** This is a spike; adopting a candidate is a separate implementation ticket.
  - **A server LLM** — forbidden by [ADR-035 D1](../adr/ADR-035-query-embedding-server-side-envelope.md).
  - **Changes to the deterministic resolver** (`resolveTimeWindow`) — it is correct and already landed; this ticket only decides how the *anchor* is produced.
  - **Amending [ADR-035](../adr/ADR-035-query-embedding-server-side-envelope.md) / [ADR-018](../adr/ADR-018-discovery-search-pipeline.md)** — out of scope; if a candidate requires it, that is its own ticket.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `hf-intent-parser.ts` (parser) | **read-only** — used as the AC2 baseline; no edits | [TKT-106a](TKT-106a-client-pipeline.md) owns the parser |
| `@huggingface/transformers` (`=4.3.0`) | the spike harness may import the pinned version **for measurement only** | production wiring belongs to the adoption ticket |
| `wllama` | **evaluation only** — no dependency added to `apps/web` | dependency adoption + any license waiver belong to the adoption ticket |

## Implementation details

### Shared test set (the evidence base)

Every candidate is scored on the same inputs. Expected outputs are fixed in advance and **pinned to a concrete clock** so they are machine-checkable.

Injected clock for every row: `now = 2026-10-15T16:00:00+08:00` (Thursday 4pm, `Asia/Manila`).

| # | Input | Kind | Expected output |
| --- | --- | --- | --- |
| 1 | `bukas ng alas sais ng gabi` | extraction | anchor `tomorrow 18:00` |
| 2 | `Biyernes` | extraction | anchor `Friday` |
| 3 | `tutor Friday 6pm` | extraction (control) | anchor `Friday 18:00` |
| 4 | `looking for a Math tutor for Friday exams` | intent | `neededBy = 2026-10-16`; window `[2026-10-15T16:00:00+08:00, 2026-10-16T00:00:00+08:00)` |

### Output contract (how each candidate is scored)

- **Rows 1–3 (extraction)** are scored on a **normalized anchor string**. Every candidate must emit one; the normalizer is defined in the harness and maps each candidate's native output to the anchor form (`'tomorrow 18:00'`, `'Friday'`, `'Friday 18:00'`).
- **Row 4 (intent)** is scored by a **stated predicate**, not a string: the candidate's output must express a bound ending **at or before** `2026-10-16T00:00:00+08:00`, and must **not** express a session at `2026-10-16T18:00:00+08:00`.

### Decision rule (fixed in advance, so the spike cannot drift)

- **Extraction** (rows 1–3): prefer the **lightest** candidate reaching **3/3** exact-match. n=3 is a smoke test, so the bar is stated as *all three*, not a percentage.
- **Intent** (row 4): a candidate is acceptable only if it satisfies the predicate above — i.e. it can express the *relationship*, not just the date.

### Metrics (all three, per candidate)

1. **Weight** — on-disk model size; for `wllama`, whether it fits the **2 GB** ArrayBuffer limit.
2. **Cold-start latency** — time to first usable result, measured on the pinned profile below.
3. **Accuracy** — exact-match on rows 1–3, and the row-4 predicate.

### Pinned measurement profile

| Axis | Value |
| --- | --- |
| Machine | Apple M2, 8 GB RAM |
| Runtime | Node `v22.22.0` for the harness; Chrome `131` for on-device candidates |
| Network | model served from `localhost` (download excluded from latency) |
| Cache state | **cold** = model not in the HTTP cache; **warm** = cached (both reported) |
| Harness | `apps/web/scripts/intent-parsing-spike.mjs` |

## Plan

1. Build the shared test set + harness with fixed expected outputs (AC1).
2. Baseline the deterministic table (AC2).
3. Evaluate the small multilingual NER candidate (AC3).
4. Evaluate the `wllama` local-LLM candidate (AC4).
5. Compare and recommend per task, with evidence and source URLs (AC5).
6. QA gate (owner: research-qa): re-run the measurements; record in `## Audit`.
7. Lead close-out (owner: research-lead): verify ACs, record the verdict + commit SHAs, flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | **Scope the spike to extraction AND intent/urgency, with the decision rule fixed in advance.** | The two gaps have different difficulty: extraction is bounded (a vocabulary), intent/urgency is reasoning. Fixing the rule before measuring stops the spike from drifting toward whichever candidate is easiest to demo. | Measuring only extraction (rejected: it would ignore the harder, more valuable gap); measuring only the LLM (rejected: it presupposes the answer) |
| 2026-10-19 | **A server LLM is excluded by scope, not by preference.** | [ADR-035 D1](../adr/ADR-035-query-embedding-server-side-envelope.md) forbids free-form text on the wire; a server LLM needs that text. This is a boundary constraint, not a performance opinion. | Server LLM (rejected: voids the privacy boundary; would require amending ADR-035) |
| 2026-10-19 | **Priority set to P9 (was P3).** | P3 requires "other work waits" on the ticket; nothing does — the capability is deferred, adoption is a separate un-cut ticket, and TKT-106a proceeds English-only. P9 ("speculative/discovery; the output informs a later decision and no downstream ticket is blocked today") is the accurate level. Recorded as a level change per the README rule, not a silent retype. | P3 (rejected: nothing waits on this spike); P10 (rejected: it is not parked — it is active research) |
| 2026-10-19 | **[ADR-018 D2](../adr/ADR-018-discovery-search-pipeline.md) is NOT cited as a zero-text constraint; [ADR-035 D1](../adr/ADR-035-query-embedding-server-side-envelope.md) is.** | Verified against the ADRs: [ADR-018 D2](../adr/ADR-018-discovery-search-pipeline.md) states the server receives `{PII-filtered_text, int8_vector, model_version}` — the opposite of a zero-text rule — and [ADR-035 D2](../adr/ADR-035-query-embedding-server-side-envelope.md) explicitly supersedes it. Citing ADR-018 D2 would have misstated an accepted ADR and misled a researcher. | Citing ADR-018 D2 (rejected: it says the opposite; ADR-035 D2 supersedes it) |

## Acceptance criteria

- [ ] AC1 — the shared test set + harness exist at `apps/web/scripts/intent-parsing-spike.mjs` with the four inputs and their pinned expected outputs. **Pass bar:** `git ls-files -- apps/web/scripts/intent-parsing-spike.mjs` exits 0, and the file contains all four input strings.
- [ ] AC2 — the deterministic table is measured on rows 1–3 **and row 4**. **Pass bar:** `node apps/web/scripts/intent-parsing-spike.mjs --candidate deterministic` exits 0 and prints an exact-match count out of 3 **and** the row-4 predicate result.
- [ ] AC3 — the small multilingual NER candidate is measured on rows 1–3 **and row 4**. **Pass bar:** `node apps/web/scripts/intent-parsing-spike.mjs --candidate ner` exits 0 and prints model identity, weight, cold-start latency, exact-match count out of 3, **and** the row-4 predicate result.
- [ ] AC4 — the `wllama` local-LLM candidate is measured on rows 1–3 **and row 4**. **Pass bar:** `node apps/web/scripts/intent-parsing-spike.mjs --candidate wllama` exits 0 and prints model identity, weight, the 2 GB-limit check, cold-start latency, exact-match count out of 3, **and** the row-4 predicate result.
- [ ] AC5 — a written comparison recommends a candidate **per task** (extraction vs intent). **Pass bar:** `docs/research/TKT-276-intent-parsing-comparison.md` names a candidate for each of the two tasks, and `grep -c 'https://' docs/research/TKT-276-intent-parsing-comparison.md` is ≥ 3.
- [ ] AC6 — every candidate model's license is recorded. **Pass bar:** `grep -c 'License' docs/research/TKT-276-intent-parsing-comparison.md` is ≥ 3, and each is OSS-friendly or carries a recorded waiver.

## Verification

```
<command>  → <exit + summary>
```

## Files touched (TKT-276)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/web/scripts/intent-parsing-spike.mjs | spike harness + shared test set | |
| docs/research/TKT-276-intent-parsing-comparison.md | per-task recommendation with measured numbers (AC5/AC6 artifact) | |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | research-qa | QA gate: re-run measurements | |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | |
| (pending) | research-lead | Close verdict + commits | |

## Risks / open questions

- **The 2 GB limit is a hard ceiling for `wllama`.** A candidate model above it is disqualified regardless of accuracy.
- **Accuracy on four inputs is a smoke test, not a benchmark.** The spike decides *which approach to invest in*, not production readiness; a real benchmark is a follow-up.
- **Priority is P9 and assumes English-first launch.** If the Philippines is a launch market (the `PHP`/`₱` currency rule is a signal), the deterministic Tagalog table becomes required work and this spike should be re-prioritised — a level change recorded as a new dated row, never a silent retype.
