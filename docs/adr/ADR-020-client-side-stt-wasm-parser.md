# ADR-020 — Client-Side STT as WASM Parser Input

- **Status:** reviewed
- **Created:** 2026-09-18
- **Date:** 2026-09-18
- **Tags:** architecture, frontend, security
- **Linked ticket:** none at cut — design-first; implementation tickets cut after user acceptance (precedent: `docs/adr/ADR-036-tenant-directory.md:8`)
- **Author:** architect · **Reviewers:** architect, security, frontend-lead
- **References:** `docs/adr/ADR-035-query-embedding-server-side-envelope.md` (reviewed; envelope-only wire — `:5`, `:60`, `:66`), `docs/adr/ADR-018-discovery-search-pipeline.md` (D2 supersession pointer `:105`), `docs/adr/ADR-019-server-semantic-retrieval.md` (wire pointer `:76`), `docs/architecture/search-pipeline.md` (Rule 2 `:57`; voice plug-in `:269`), `docs/architecture/consumer-discovery.md` (Rule 3 `:56`; filtered-text note `:134`; plug-in shape `:281`), `docs/tickets/TKT-011-consumer-discovery-pipeline.md` (`:22`, `:71`), `docs/tickets/TKT-106a-client-pipeline.md` (`:21`, `:31`, `:124`), `docs/tickets/TKT-106b-server-semantic-retrieval.md` (`:5`)
- **Replaces deferred:** TKT-011 voice/STT deferred construction (`docs/tickets/TKT-011-consumer-discovery-pipeline.md:71`); `docs/architecture/search-pipeline.md:269` deferred item #8

## Purpose

On-device speech-to-text (STT) is the one input surface the discovery pipeline left unplanned (`docs/tickets/TKT-011-consumer-discovery-pipeline.md:71`, `docs/architecture/search-pipeline.md:269`). This ADR settles the shape that surface would have **if and when it is enabled**: an STT stage that transcribes audio locally and hands text to on-device PII/safety and envelope composition, with the wire contract bounded by the reviewed ADR-035 envelope rule (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:5`, `:60`). It is decided now because the candidate space exposes two wire-shape errors and a voice-PII failure mode that would otherwise be found in a browser harness rather than in review: the pre-fold draft let PII-filtered text and a client-computed int8 vector reach the edge, and it treated voice PII as covered by the four regex families at `apps/parser/src/parser.rs:926-931`.

## Audience

- **architect:** owns the pipeline invariant, the narrow supersession, and the fail-closed boundary
- **security:** owns the voice-text normalization + PII gate carrier and the model-URL integrity ruling; reviews the exposure half
- **frontend-lead:** owns the STT worker, distribution and browser harness; reviews the buildability half
- **research-lead:** owns STT model selection and license review (`docs/architecture/license-policy.md:21`)
- **backend-lead:** owns server-side contract impact — none: the ADR-035 envelope-only wire is unchanged (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:66`)

## Context

- The shipped discovery wire is envelope-only: the device sends `{structured_envelope, model_version}`; no free-form text — raw, PII-filtered or masked — and no client-computed vector cross the edge (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:5`, `:60`, `:66`). ADR-035 is `reviewed` at `:5`.
- ADR-018 D2's wire contract and ADR-019's client wire shape are superseded **by reference only** at `docs/adr/ADR-018-discovery-search-pipeline.md:105` and `docs/adr/ADR-019-server-semantic-retrieval.md:76`; their bodies are not edited here.
- The literal-and-client-local rule forbids raw or masked text on the wire (`docs/architecture/consumer-discovery.md:56`, `docs/architecture/search-pipeline.md:57`) and is carried into the ticket (`docs/tickets/TKT-011-consumer-discovery-pipeline.md:22`). The older note that the server receives PII-filtered text and its vector (`docs/architecture/consumer-discovery.md:134`) is stale as to the client wire after `docs/adr/ADR-035-query-embedding-server-side-envelope.md:66` and is not revived.
- Voice/STT was deferred as a future plug-in with its own PII-accretion design pass (`docs/tickets/TKT-011-consumer-discovery-pipeline.md:71`). Voice PII lives there — **not** at "consumer-discovery.md §1". The plug-in shape (on-device STT distribution, STT-to-tokenizer hand-off, safety-filter applicability, transparent feedback surface) is open at `docs/architecture/consumer-discovery.md:281` and `docs/architecture/search-pipeline.md:269`.
- TKT-106b is `done` (`docs/tickets/TKT-106b-server-semantic-retrieval.md:5`). TKT-106a explicitly places "Voice/STT input surface" out of scope (`docs/tickets/TKT-106a-client-pipeline.md:31`), and its typed path carries richer heuristics — multilingual common-first-names plus capitalization/co-occurrence — than the Rust regex filter (`docs/tickets/TKT-106a-client-pipeline.md:21`). Its shipped-payload line still names the old four-field shape (`docs/tickets/TKT-106a-client-pipeline.md:124`), superseded at the wire by `docs/adr/ADR-035-query-embedding-server-side-envelope.md:66`.
- The parser's PII filter is exactly four ordered regex families — URLs, emails, card-like digit runs, then phones (`apps/parser/src/parser.rs:926-931`). It performs no spoken-digit-word normalization.
- `validate_model_urls` checks only that the tokenizer and GGUF URLs are non-empty (`apps/parser/src/parser.rs:606-613`); it verifies no digest, SRI hash or origin pin.
- The tree pins `candle-wasm-chat-template` at git version `0.1.0` (`apps/parser/Cargo.toml:114`); no `0.11.0` pin of that crate is present.
- License policy: MIT is GREEN — "cleared: use freely, keep attributions" (`docs/architecture/license-policy.md:21`). No upstream permission is needed to distribute an MIT-licensed model or binary.

## Decision

### D1 — Independent candidate axes, and the engine ruling

Engine, placement, distribution and payload are **independent axes**; a choice on one does not decide another.

| Axis | Candidate values | Ruling at this HEAD |
| ---- | ---------------- | ------------------- |
| Engine | `whisper.cpp` / `candle-whisper` / Web Speech API / server STT | `whisper.cpp` preferred **if** a successor ticket is ruled; Web Speech API and server STT rejected |
| Placement | dedicated STT worker / parser worker / main thread / server | dedicated worker preferred; main thread, parser worker and server rejected |
| Distribution | bundled bytes vs URL-fetched + integrity | URL-fetch preferred only with a digest/SRI pin; pin deferred (D5) |
| Payload crossing edge | envelope-only vs text + vector | envelope-only — fixed by ADR-035 (D2); text + vector retired |

_Reasoning:_ the four axes were conflated in the pre-fold draft, which is why a wire-contract error and a license/toolchain error survived together. Corrections folded here: `whisper.cpp`'s browser WASM is built with **Emscripten (`emcmake`)**, not `wasm-bindgen`; `faster-whisper` is a **CTranslate2 reimplementation**, not a `whisper.cpp` fork using `ort`; `candle-wasm-chat-template` is pinned at git `0.1.0` (`apps/parser/Cargo.toml:114`), not `0.11.0`; and "integrate via candle" is a toolchain category error — candle is the crate the parser already uses (`docs/tickets/TKT-106a-client-pipeline.md:84`) and does not "integrate" a separately built emcmake artifact. All pre-fold performance figures (`~15x real-time`, `~75 MB`, `5–10s/10s`, `<5s/5s`) are **WITHDRAWN — mark `verify`**; none is in force. MIT is GREEN with attribution only (`docs/architecture/license-policy.md:21`); no upstream permission is required.

### D2 — Edge contract, re-based on ADR-035

The client ships **only** `{structuredEnvelope, modelVersion}`. No free-form PII-filtered text and no client-computed int8 vector cross the edge (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:5`, `:60`, `:66`). STT text stays on-device and feeds PII/safety and allowlisted envelope composition; the envelope crossing the edge is PII-free and contains no free-form text (`:60`).

**Narrow supersession, by reference only:** this ADR adopts ADR-035 (reviewed, `docs/adr/ADR-035-query-embedding-server-side-envelope.md:5`) in supersession of **ADR-018 D2's wire-shape provision** (ADR-018 accepted — pointer at `docs/adr/ADR-018-discovery-search-pipeline.md:105`) and **ADR-019's client wire shape** (ADR-019 accepted — pointer at `docs/adr/ADR-019-server-semantic-retrieval.md:76`), **not** those ADRs wholesale. Their non-wire reasoning survives; their bodies are untouched. Voice input is not enabled under this D2 (see D3).

### D3 — Voice PII fails closed by deferring deployment

**DEFER DEPLOYMENT.** No new PII layer is added by this ADR. Voice/STT input is **not enabled** until a voice-text normalization + PII gate exists **with a named carrier** — owner `security` + `frontend-lead`, trigger a binding successor ticket **before any browser harness**. Withdrawn: any claim that spoken digit words are filtered — the four regex families at `apps/parser/src/parser.rs:926-931` do not normalize spoken digits. Withdrawn: "typed text is treated identically" — the typed path has richer heuristics (`docs/tickets/TKT-106a-client-pipeline.md:21`). Once enabled, the only client payload remains the envelope of D2, never filtered text or a client vector (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:60`, `:66`).

### D4 — Placement and the single deferred performance target

An STT stage runs in a **dedicated Web Worker** with its own wasm instance, separate from the parser worker and the main thread; it fails closed — on worker failure no partial transcript and no envelope is produced. Distribution is URL-fetch **only** behind the integrity pin of D5. Exactly **one** measurable target is retained and it is **DEFERRED, not in force**: transcription of a fixed 5-second reference clip within a wall-clock budget, measured in a named browser harness (Chromium driven by Playwright); the budget is pinned by the successor ticket. All other figures are `verify` (D1).

### D5 — Model URL integrity and cache invalidation

`validate_model_urls` only rejects empty strings (`apps/parser/src/parser.rs:606-613`), so a caller-supplied URL is not integrity-checked. Ruling: a successor ticket must pin the model URL **plus a digest/SRI** (owner `security` + `frontend-lead`, trigger the binding ticket). A tampered or stale cached model is **never silently accepted** — digest mismatch refuses the load and STT fails closed. Model-upgrade ordering and stale-byte eviction are deferred to that ticket; no upgrade path is in force at this HEAD.

## Alternatives rejected

- **Web Speech API** — rejected: the audio leaves the device, violating literal-and-client-local (`docs/architecture/consumer-discovery.md:56`, `docs/architecture/search-pipeline.md:57`, `docs/tickets/TKT-011-consumer-discovery-pipeline.md:22`).
- **Server STT** — rejected for the same reason: audio (voice prints, background conversations) leaves the device; the client-local boundary is the whole design.
- **Main-thread STT** — rejected: blocks the UI thread.
- **Shared parser worker** — rejected: CPU contention with LLM inference; harder to isolate failures.
- **Combined STT+parse wasm module** — rejected: couples two independent lifecycles and model-upgrade paths.
- **`candle-whisper` via "integrate via candle"** — rejected as framed: toolchain category error; the tree pins `candle-wasm-chat-template` at git `0.1.0` (`apps/parser/Cargo.toml:114`), not `0.11.0`. Revisit only with a measured quality gap.
- **`whisper-small`** — rejected: no measured need for the larger download; revisit on benchmark evidence.
- **`faster-whisper`** — rejected: a CTranslate2 reimplementation, native-only, no browser wasm. The reason is compatibility, **not** license — MIT is GREEN with attribution only (`docs/architecture/license-policy.md:21`).
- **Bundled model bytes** — rejected: bundle size; revisit only if integrity-pinned URL fetch is unavailable.
- **Text + vector payload** — rejected: retired by ADR-035 (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:60`, `:66`).
- **A new PII layer now** — rejected: deploy deferral (D3) is chosen; no carrier exists to reach a rule.
- **WebGPU STT** — rejected: no browser requirement at this HEAD; revisit with the successor ticket.

## Consequences

**Whole-decision exposure:** if voice STT is ever enabled, microphone audio (voice prints, background conversation) is captured **on-device only**; no audio, no filtered text and no client vector crosses the edge — only `{structuredEnvelope, modelVersion}` (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:60`, `:66`). Residual exposure is the microphone capture itself and the local model bytes; because D3 defers deployment, **no browser STT surface exists at this HEAD**.

**Fail-closed failure modes:**

- model fetch/load failure → refuse STT; no partial transcript; typed input unaffected
- worker failure → refuse STT; no envelope emitted from the failed worker
- microphone permission denial → refuse STT; no fallback capture path
- stale cached model eviction / digest mismatch → refuse model load; never use tampered bytes (D5)
- spoken PII gate absent → voice input not enabled at all (D3)

No browser harness may run before the successor ticket binds the voice-PII gate, the STT worker and the model-URL integrity pin. This ADR is design-first with no linked ticket (`docs/adr/ADR-036-tenant-directory.md:8`); **no enforcement bar or carrier is claimed in force** — every obligation is carried only by the Deferred rows below. License cost is attribution only (`docs/architecture/license-policy.md:21`); the performance target is deferred, not met.

## Deferred

| item | owner | what it blocks | trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| Voice-text normalization + PII gate with a named carrier | security + frontend-lead | any browser STT landing or browser harness | binding user-ruled successor ticket, before any browser harness |
| STT worker (dedicated worker, wasm instance, placement) | frontend-lead | any browser STT landing | user-ruled successor ticket |
| Model URL + digest/SRI pin — `validate_model_urls` checks only non-empty (`apps/parser/src/parser.rs:606-613`) | security + frontend-lead | model fetch in the browser; any browser STT landing | binding successor ticket; never silently accept a tampered model |
| One measurable performance target + named browser harness (Chromium/Playwright) | frontend-lead | any performance claim in force | successor ticket |
| Transparent feedback surface (`docs/architecture/search-pipeline.md:269`, `docs/architecture/consumer-discovery.md:281`) | frontend-lead | voice input UX feedback | user-ruled successor ticket |
| Multilingual STT | research-lead + frontend-lead | multilingual search launch | multilingual search ticket |
| Streaming STT (partial transcripts) | frontend-lead | real-time partial transcripts | v2 ticket |
| Speaker diarization | research-lead | multi-speaker queries | scoped ticket |
| Voice print / biometric retention policy | security | any storage of raw audio | dedicated design ticket |
| Domain fine-tuning | research-lead | domain-specific terminology | v2 ticket |

## References

- [ADR-035 — query embedding over the structured envelope](ADR-035-query-embedding-server-side-envelope.md) — reviewed; the envelope-only wire that bounds this ADR (`:5`, `:60`, `:66`)
- [ADR-018 — discovery search pipeline](ADR-018-discovery-search-pipeline.md) — accepted; D2 supersession pointer (`:105`)
- [ADR-019 — server semantic retrieval](ADR-019-server-semantic-retrieval.md) — accepted; wire pointer (`:76`)
- [ADR-036 — tenant directory](ADR-036-tenant-directory.md) — design-first, no-linked-ticket precedent (`:8`)
- [search-pipeline.md](../architecture/search-pipeline.md) — Rule 2 literal-and-client-local (`:57`); voice plug-in and transparent feedback surface (`:269`)
- [consumer-discovery.md](../architecture/consumer-discovery.md) — Rule 3 (`:56`); stale filtered-text note (`:134`); plug-in shape (`:281`)
- [TKT-011 — consumer discovery pipeline](../tickets/TKT-011-consumer-discovery-pipeline.md) — literal-and-client-local (`:22`); voice PII (`:71`)
- [TKT-106a — client pipeline](../tickets/TKT-106a-client-pipeline.md) — typed-path heuristics (`:21`); voice out of scope (`:31`); shipped payload (`:124`)
- [TKT-106b — server semantic retrieval](../tickets/TKT-106b-server-semantic-retrieval.md) — `done` (`:5`)
- [parser.rs](../../apps/parser/src/parser.rs) — four PII regex families (`:926-931`); `validate_model_urls` non-empty only (`:606-613`)
- [Cargo.toml](../../apps/parser/Cargo.toml) — `candle-wasm-chat-template` git `0.1.0` (`:114`)
- [license-policy.md](../architecture/license-policy.md) — MIT GREEN, attribution only (`:21`)

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades six criteria on the house scale with `B−` as the floor. Round 1 was measured at grade **C** overall — below the floor — on all three halves; all blockers were folded, and round 2 re-read the folded ADR unprimed at that HEAD.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | **A** (backend-lead) · **A−** (security) · **A−** (frontend-lead) | Round 2: every tree-state reason is cited from the record at the folded HEAD; the ADR-035 envelope-only wire (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:60`) is now cited and the pre-fold text+vector contradiction is withdrawn. Zero blocking findings in all three halves. |
| **B — Goal** | **A** (backend-lead) · **A−** (security) · **A−** (frontend-lead) | Round 2: D3 states the fail-closed boundary explicitly — defer deployment, voice input not enabled until a named carrier exists — so an implementer knows when it is done. Zero blocking findings in all three halves. |
| **C — Substance** | **A** (backend-lead) · **A−** (security) · **A−** (frontend-lead) | Round 2: the voice-PII gate (D3), STT worker (D4) and model-URL digest/SRI (D5) are each carried to a named successor ticket; `validate_model_urls` (`apps/parser/src/parser.rs:606-613`) is no longer read as an integrity check. Zero blocking findings in all three halves. |
| **D — Alternatives** | **A** (backend-lead) · **A−** (security) · **A−** (frontend-lead) | Round 2: Web Speech API and server STT are argued against literal-and-client-local (`docs/architecture/consumer-discovery.md:56`); engine facts and the MIT-GREEN license claim are corrected (D1). Zero blocking findings in all three halves. |
| **E — Deferred** | **A** (backend-lead) · **A−** (security) · **A−** (frontend-lead) | Round 2: every Deferred row carries an owner, what it blocks and a trigger to revisit, and `Linked ticket: none at cut — design-first` is declared. Zero blocking findings in all three halves. |
| **F — Exposure** | **A** (backend-lead) · **A−** (security) · **A−** (frontend-lead) | Round 2: whole-decision exposure is stated and five fail-closed modes enumerated; a caller-supplied model URL can no longer be silently accepted (D5). Zero blocking findings in all three halves. |

**Halves and the overall grade:** backend-lead — buildability half — A; security — security half — A−; frontend-lead — frontend half — A−. **Overall: A−** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-23 | `architect` | REQUEST-CHANGES — architecture half, grade C (house floor B−) | DESIGN ×3, MECHANIC ×2 — wire contract re-based on ADR-035 with narrow supersession (D2); template shape restored; candidate grid + factual corrections (D1). All folded by addition below. |
| 2026-11-23 | `security` | REQUEST-CHANGES — security half, grade C (house floor B−) | DESIGN ×2, STALE ×2 — voice PII now fails closed by deferred deployment with a named carrier (D3); model-URL digest/SRI pinned to a successor ticket (D5); filtered-text and "typed identically" claims withdrawn; fail-closed modes enumerated. |
| 2026-11-23 | `frontend-lead` | REQUEST-CHANGES — frontend half, grade C (house floor B−) | EXPRESS ×2, REACH ×1, STALE ×1 — dedicated-worker placement retained; unsourced perf numbers withdrawn with one deferred harness target (D4); transparent feedback surface and STT worker deferred with owner/trigger; license claim corrected to MIT GREEN. |
| 2026-11-23 | `architect` | FOLD — round-1 blockers, by addition; status stays draft | NONE — all classed findings folded; no half re-verdict recorded; no ACCEPT row and no promotion. |
| 2026-11-23 | `backend-lead` | ACCEPT — buildability half, grade A (house floor B−) | NONE — zero blocking findings at the folded HEAD; no non-blocking notes outstanding. |
| 2026-11-23 | `security` | ACCEPT — security half, grade A− (house floor B−) | NONE — zero blocking findings at the folded HEAD; no non-blocking notes outstanding. |
| 2026-11-23 | `frontend-lead` | ACCEPT — frontend half, grade A− (house floor B−) | NONE — zero blocking findings at the folded HEAD; no non-blocking notes outstanding. |
| 2026-11-23 | `architect` | PROMOTE — draft → reviewed on three round-2 ACCEPT verdicts; index row mirrored | NONE — backend-lead A / security A− / frontend-lead A−; overall A− clears the B− floor. `accepted` not set: user-only, remains owed. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-23 | Re-base the edge contract on ADR-035: client ships only `{structuredEnvelope, modelVersion}`; narrow supersession of ADR-018 D2 / ADR-019 wire shape by reference | The reviewed ADR-035 wire rule (`docs/adr/ADR-035-query-embedding-server-side-envelope.md:5`, `:60`, `:66`) forbids free-form text and client vectors; the pre-fold sentence sending `{PII-filtered_text, structured_envelope, int8_vector, model_version}` was self-contradictory and is withdrawn. Pointers at `docs/adr/ADR-018-discovery-search-pipeline.md:105` and `docs/adr/ADR-019-server-semantic-retrieval.md:76` already record the supersession; only the wire provisions are retired, bodies untouched | Keep text + vector on the wire — rejected: violates Rule 3 (`docs/architecture/consumer-discovery.md:56`) and is recoverable; supersede ADR-018/019 wholesale — rejected: their non-wire reasoning survives |
| 2026-11-23 | Restore `TEMPLATE.md` shape in order; `- **Status:** draft` plain; add Review rubric / Review record / Decision log | The gate's status regex did not see the old `**\`draft\`** (...)` form, and the rubric/record/log slots were absent, so no review grade could be recorded | Keep "Decisions (with reasoning)" ordering — rejected: not the template spine; leave status decorated — rejected: invisible to the gate |
| 2026-11-23 | Voice PII fails closed by DEFER DEPLOYMENT, not a new PII layer now; voice input not enabled until a named carrier exists | The four regex families (`apps/parser/src/parser.rs:926-931`) do not normalize spoken digits, and TKT-106a's typed path has richer heuristics (`docs/tickets/TKT-106a-client-pipeline.md:21`); no carrier exists for a new layer, so deferral is the only fail-closed option | Add a PII layer now — rejected: no carrier, rule unreachable; claim spoken digits filtered — rejected: false; claim typed text identical — rejected: false per `docs/tickets/TKT-106a-client-pipeline.md:21` |
| 2026-11-23 | Candidate space expressed as four independent axes; Web Speech API and server STT rejected | Both send audio off-device, violating literal-and-client-local (`docs/architecture/consumer-discovery.md:56`, `docs/architecture/search-pipeline.md:57`, `docs/tickets/TKT-011-consumer-discovery-pipeline.md:22`) | Web Speech API / server STT — rejected as above; bundling engine and placement into one choice — rejected: hid the wire-contract error |
| 2026-11-23 | Correct engine facts and withdraw unsourced numbers | `whisper.cpp` browser WASM uses Emscripten (`emcmake`), not `wasm-bindgen`; `faster-whisper` is CTranslate2, not a `whisper.cpp` `ort` fork; pin is git `0.1.0` (`apps/parser/Cargo.toml:114`), not `0.11.0`; "integrate via candle" is a toolchain category error. The `~15x`, `~75 MB`, `5–10s/10s`, `<5s/5s` figures have no tree carrier | Keep the numbers — rejected: unverifiable; keep old engine claims — rejected: factually wrong |
| 2026-11-23 | One measurable performance target, deferred to a successor ticket with a named Chromium/Playwright harness | A target without a carrier is unreachable; a number without a harness is unverifiable. Both are deferred rather than asserted | Keep four unsourced figures — rejected: no harness; assert a number now — rejected: no carrier |
| 2026-11-23 | Declare `Linked ticket: none at cut — design-first` and add owner/what-it-blocks/trigger rows for voice-PII gate, STT worker, model-URL integrity and transparent feedback surface | ADR-036 precedent (`docs/adr/ADR-036-tenant-directory.md:8`); TKT-106b is `done` (`docs/tickets/TKT-106b-server-semantic-retrieval.md:5`) and TKT-106a puts voice out of scope (`docs/tickets/TKT-106a-client-pipeline.md:31`). The dropped sub-construction is at `docs/architecture/search-pipeline.md:269` / `docs/architecture/consumer-discovery.md:281` | Invent a carrier ticket — rejected: no user ruling; claim TKT-106a covers voice — rejected: `:31` excludes it |
| 2026-11-23 | State whole-decision exposure and five fail-closed failure modes; pin model URL + digest/SRI in the successor ticket | `validate_model_urls` only checks non-empty (`apps/parser/src/parser.rs:606-613`); a tampered or stale cached model must be refused, never silently used | Silent cache reuse — rejected: fails open; "integrity already checked" — rejected: false at `:606-613` |
| 2026-11-23 | License claim corrected to MIT GREEN, attribution only — no upstream permission needed | `docs/architecture/license-policy.md:21` clears MIT for use with attribution; the pre-fold claim that upstream permission was required is false | Consult upstream for permission — rejected: contradicts the policy row |
| 2026-11-23 | Fix citations: voice PII at `docs/tickets/TKT-011-consumer-discovery-pipeline.md:71`; plug-in shape at `docs/architecture/consumer-discovery.md:281` / `docs/architecture/search-pipeline.md:269`; add ADR-035 to References | The old `:6` line cited "consumer-discovery.md §1" for voice PII and omitted ADR-035; every claim now resolves to a verified `file:line` at HEAD | Keep section-level citation — rejected: not a resolvable anchor; omit ADR-035 — rejected: it is the binding wire authority |
| 2026-11-23 | Promote ADR-020 `draft` → `reviewed` and file the three round-2 ACCEPT verdicts | Three summoned halves re-read the folded ADR unprimed at one HEAD and returned independent ACCEPTs — backend-lead (buildability) A, security (security) A−, frontend-lead (frontend) A−; the overall grade is the lowest half, A−, which clears the `B−` floor (`docs/adr/README.md:23`). All round-1 blockers were folded at the prior HEAD, and the promotion form is literal: six grade-leading rubric cells, an `**Overall: A−**` line, and dated Review-record rows. Per `docs/adr/README.md:12` the loop stops on ACCEPT and the ADR is promoted; the index row mirrors the new status in the same commit. Per `docs/adr/README.md:13`, `accepted` is the user's decision alone and remains owed — this change sets only `reviewed`; the Supervisor will prompt the user. | Another review round — rejected: all three halves already ACCEPT at one HEAD and the cap/reach discipline does not spend a round on settled findings; setting `accepted` — rejected: it is the user's act alone (`docs/adr/README.md:13`), not an agent's. |
