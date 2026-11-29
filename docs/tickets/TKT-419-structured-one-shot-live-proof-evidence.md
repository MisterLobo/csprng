<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Structured one-shot live proof with committed screenshot/JSON evidence

- **Type:** feature
- **Priority:** P1
- **Tags:** dx, frontend, backend
- **Status:** draft
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter, run conductor); (implementer pending); (testing pending); (QA pending); (closer pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

The next live proof run executes all stages once, in order, with no mid-run corrections, and every stage leaves committed visual and textual evidence under `screenshots/evidence/<ticket-ID>/` that any other agent can load and analyze without repeating the run. Each relevant ticket carries an evidence index pointing to those artifacts.

## Requirements

- **R1 — Standard paths only.** Every stage begins by navigating through the app's nav menu or the address bar. No direct room URL, stub endpoint, DB write, service start, or API call substitutes for a UI step (`/conference` is excluded by the 2026-11-29 ruling in `TKT-418`). Supersedes: none.
- **R2 — Screenshot and DOM snapshot per stage.** Each stage captures a `before.png` and an `after.png` with the DevTools screenshot tool, PLUS `before.snapshot.txt` and `after.snapshot.txt` from the DevTools a11y/DOM snapshot tool, saved under `screenshots/evidence/<ticket-ID>/<stage>/`. The PNGs are loaded into context for inspection; the text snapshots are searchable persistent evidence of the DOM state at each boundary. Supersedes: none.
- **R2a — Raw DOM on demand.** Where a bar depends on literal markup (e.g. `role="img"`, `aria-pressed`, `srcObject` attach), an `evaluate_script` return of the relevant `outerHTML` is persisted as `dom.html` in the same stage directory. Supersedes: none.
- **R2b — Screen recording per stage.** Each stage is recorded with the DevTools MCP screencast tool to `recording.mp4` in the stage directory: `screencast_start({ pageId, filePath })`, perform the stage actions, `screencast_stop({ pageId })`. The MP4 is committed with the other artifacts and hashed in the manifest. Supersedes: none.
- **R3 — Multi-protocol transcript.** `network.json` is a protocol-tagged transcript of EVERY decision-bearing exchange, not only HTTP: (a) HTTP request/response bodies with method, URL, status and timing; (b) Socket.IO frames — emitted event name, payload, ack and received `room:*`/`peer:*` events with timestamps; (c) gRPC/RPC calls — method, request, response/status and latency as observed in client or gateway logs; (d) referenced server-log lines from Signal/Core/Gateway with file, line numbers and exact text. Each entry carries `{protocol, direction, timestamp, endpoint_or_event, payload_or_excerpt, source}`. The raw HTTP body files remain alongside it. Supersedes: none.
- **R4 — Verbatim messages.** Every error or success message observed in the UI or console is written byte-for-byte into `messages.txt` or `console.json` in the same stage directory; paraphrases are not evidence. Supersedes: none.
- **R5 — Ticket evidence index.** Each ticket whose ACs rely on the run carries an `## Evidence index` table mapping stage → artifact paths, so a reviewer can find the proof directly. Supersedes: none.
- **R6 — One-shot discipline.** Provider identity, wide availability blocks, consumer accounts and the booking path are prepared and verified before stage execution begins; the run then proceeds S1→S4 without mid-run provisioning corrections. A blocked stage is recorded with its artifacts and the run advances only where a prior ruling allows (Stripe S3a record-and-proceed). Supersedes: none.
- **R7 — Committed binary + text evidence.** PNGs and JSON files are committed under `screenshots/evidence/<ticket-ID>/` in the same logical change as the stage evidence index. The user ruled on 2026-11-29 that no live secrets are exposed in these captures — any credentials present are test/dev or rotated afterward — so no redaction is required. This is a NARROW supersession of the corpus rule "never commit binary artifacts", limited to this path and this evidence purpose; it ends when the user rules otherwise or an evidence-retention policy replaces it. Supersedes: `docs/house-rules.md` "Never commit binary artifacts", via user ruling 2026-11-29.
- **R7a — LFS-backed binaries.** Future PNG and MP4 evidence under `screenshots/evidence/` is stored through git-lfs pointer files via repo-root `.gitattributes` rules (`filter=lfs diff=lfs merge=lfs -text` for `**/*.png` and `**/*.mp4`). JSON/text artifacts stay ordinary tracked files, and no history migration is performed: existing `316q` PNGs remain ordinary committed blobs. Supersedes: none.
- **R2c — Media permission minimization.** Any stage that does not need camera or mic MUST run in a browser launched WITHOUT `--use-fake-device-for-media-stream`, `--use-fake-ui-for-media-stream` or `--autoplay-policy=no-user-gesture-required`, with camera/mic permission requests auto-denied. Media grants are stage-scoped, never global to the run: only `s4-join-leave-rejoin` needs media (the two-peer real-feed proof in the `TKT-418` stage protocol), and it alone uses the existing fake-media `chrome-devtools` entry. No permission state was observed while filing this requirement (house rule 5 forbids launching a browser here); each non-media stage's `notes.md` must record the literal `navigator.permissions.query` result and the negative `getUserMedia` probe result at run time, by the mechanism in Implementation details. Supersedes: none.

## Background / context

The 2026-11-29 re-proof succeeded behaviorally, but its a11y snapshots, network bodies and DOM probes lived only in tool responses; the ticket recorded prose, not artifacts. The user then ruled that the next run must be one-shot and structured: navigate via nav/address bar, screenshot and load the image, save evidence, advance; every stage gets a screenshot; every error/success message is persisted; network request/response go to JSON; artifacts are referenced from the relevant tickets. The user further ruled that binary PNGs **and** text artifacts are committed under `screenshots/evidence/<ticket-ID>/` so other agents can load prior proofs, and that no live secrets are exposed. Related: `TKT-418` (findings and re-proof protocol), `TKT-207an`, `TKT-207ap`, `TKT-416c`, `TKT-331i`.

## Scope

- In scope:
  - The evidence directory convention and per-stage artifact format.
  - The one-shot run discipline and the stage-by-stage capture procedure.
  - Evidence-index sections in the tickets whose ACs rely on the run.
  - Committing PNG + JSON artifacts under the named path.
- Out of scope / non-goals:
  - Product source code, schema, migrations, ADRs, or service configuration changes.
  - Starting or stopping services; DB writes; modifying venue state.
  - Redacting test/dev credentials in captures (user ruling).
  - Re-running the 2026-11-29 proof; this ticket governs the NEXT run.

Interface boundaries: the run consumes the web UI and the DevTools MCP (`take_screenshot`, `get_network_request`, `list_console_messages`); this ticket owns the capture format and commit path. The owning call tickets (`TKT-207an`, `TKT-207ap`, `TKT-416c`, `TKT-331i`) own their ACs — this ticket supplies evidence to them, never rewrites their bars. `TKT-418` owns the stage protocol; this ticket adds the artifact layer.

## Implementation details

- Directory: `screenshots/evidence/<ticket-ID>/<stage>/` where stage is `s1-consumer-signup`, `s1-provider-self-join`, `s2-discovery-booking`, `s3a-stripe`, `s3b-simulate-payment`, `s4-join-leave-rejoin`.
- Files per stage: `before.png`, `after.png`, `before.snapshot.txt`, `after.snapshot.txt`, optional `dom.html`, `recording.mp4`, `network.json`, `console.json`, `messages.txt`, `notes.md`.
- Recording tool calls: `screencast_start({ pageId, filePath: "screenshots/evidence/<ticket-ID>/<stage>/recording.mp4" })` at stage start, `screencast_stop({ pageId })` at stage end. One file per stage; keep recordings short (decision-bearing actions only).
- Recording constraints (R2b): `screencast_start` captures video only — there is no audio track — so stage recordings are silent; do not expect or add an audio stream. Per the user ruling 2026-11-29 each recording is capped at **10 seconds**: start `screencast_start` immediately before the decisive action and call `screencast_stop` immediately after, capturing only the grant/decision moment. Small MP4s stay analyzable and keep the LFS-backed repo from bloating.
- Resolution: `screencast_start` has NO resolution parameter — it records the current page viewport. Set it explicitly before recording with `resize_page({ pageId, width: 854, height: 480 })` (or `emulate({ viewport: "854x480x1" })` for DPR 1), then verify with `evaluate_script` returning `innerWidth`, `innerHeight`, `devicePixelRatio`. Record those three numbers in `notes.md`. No fixed preset list exists; any viewport the browser accepts is available, and **854×480 @ DPR 1 (480p, 16:9)** is the protocol default: the user ruled to use the minimum practical resolution to keep MP4 artifacts small while still legible.
- Evidence root also carries `manifest.json`: one committed file listing every artifact's relative path, SHA-256 hash and byte size. It is generated from the actual bytes after capture (never hand-written) and committed with the artifacts; each ticket's evidence index references it.
- Screenshot tool call: `take_screenshot({ pageId, filePath, format: "png" })`; to load the image into context, read the saved file back with the `read` tool (the tool attaches OR saves in one call, not both).
- DOM snapshot tool call: `take_snapshot({ pageId, filePath })` writes the a11y-tree text directly to disk (it attaches OR saves, not both); read it back with `read` when inspecting. This is the persistent DOM-derived evidence — compact, greppable, diffable. Raw markup, when a bar needs it, comes from `evaluate_script` returning `document.documentElement.outerHTML` or a scoped element's `outerHTML`, persisted as `dom.html`.
- Network tool call: `get_network_request({ pageId, reqid, requestFilePath, responseFilePath })` writes HTTP bodies verbatim. Socket.IO frames come from page-side instrumentation of the client socket (`emit` and `on` payloads captured in `window.__evidenceFrames` and serialized at stage end) plus the DevTools socket polling requests if visible; gRPC/RPC entries come from Core/Signal/Gateway debug logs or gateway client traces; server-log excerpts are copied with file path, line numbers and exact timestamps into the same JSON. `network.json` is an array of `{protocol, direction, timestamp, endpoint_or_event, payload_or_excerpt, source}`; HTTP bodies are referenced by `requestFile`/`responseFile`, other protocols inline their payload or excerpt. No protocol is dropped because it is "not HTTP".
- Console: `list_console_messages({ pageId })` output saved verbatim to `console.json`; UI banners copied byte-for-byte to `messages.txt`.
- `notes.md` records expected vs actual, tenant/provider/booking IDs, AC references, and the exact command or probe used.
- Ticket evidence index rows: `| Stage | Artifacts | ACs supported |`, with relative paths from repo root.
- One-shot preflight: create accounts and provider with wide blocks, verify provider IDs in DB via explicit-column reads, and confirm the bookable slot BEFORE the first screenshot. No provisioning after stage S1 begins.
- No-media browser context (R2c): add a second named MCP server entry `chrome-devtools-nomedia` in `opencode.json` (implementation lane's change, NOT part of this amendment), using the same `chrome-devtools-mcp@1.14.0` binary, `--executablePath=/usr/bin/chromium`, `--no-usage-statistics` and `--no-performance-crux`, WITHOUT the three fake-media flags, and WITH `--chrome-arg=--deny-permission-prompts`. Run `s1-consumer-signup`, `s1-provider-self-join`, `s2-discovery-booking`, `s3a-stripe` and `s3b-simulate-payment` through `chrome-devtools-nomedia`; switch to the existing fake-media `chrome-devtools` entry only for `s4-join-leave-rejoin`. Upstream docs state `--chromeArg` "Only applies when Chrome is launched by chrome-devtools-mcp", so each named entry launches its own browser with its own flags. `new_page({ isolatedContext })` is NOT a substitute: it isolates cookies/storage, not process-level Chrome launch flags. `--deny-permission-prompts` denies ALL permission requests in that browser, so any non-media stage that later needs another permission is BLOCKED, not silently re-granted.
- Permission probe and recording (R2c): at the start of every non-media stage call `evaluate_script({ pageId, function: "async () => { const c = await navigator.permissions.query({name:'camera'}); const m = await navigator.permissions.query({name:'microphone'}); return {camera:c.state, microphone:m.state}; }", waitForStableDom: false })` and write the returned JSON verbatim into that stage's `notes.md` as `Media permission state: {"camera":"<state>","microphone":"<state>"}`. Then call `evaluate_script({ pageId, function: "async () => { try { await navigator.mediaDevices.getUserMedia({audio:true,video:true}); return 'GRANTED-UNEXPECTED'; } catch (e) { return e.name; } }", waitForStableDom: false })` and write `getUserMedia probe: <returned value>` in the same note. A `GRANTED-UNEXPECTED` result BLOCKS the stage. Because Chromium denies at request time (`components/permissions/permission_request_manager.cc:228-231` calls `request->PermissionDenied()`), `query` may still report `prompt`; record that literal value together with the `NotAllowedError` rejection — never infer or write `denied` unless it was the literal returned state. Also record the MCP entry name and the stage that needed media (`s4-join-leave-rejoin`) in `notes.md`.
- R2c source evidence (read-only, 2026-11-29): Chromium `components/permissions/README.md` "Automatic actions" (`https://chromium.googlesource.com/chromium/src/+/HEAD/components/permissions/README.md`) states `--deny-permission-prompts` auto-denies all permissions; `permission_request_manager.cc:228-231` shows the request-time denial; chrome-devtools-mcp configuration docs (`https://raw.githubusercontent.com/ChromeDevTools/chrome-devtools-mcp/main/docs/configuration.md`) document `--chromeArg`; its tool reference (`https://raw.githubusercontent.com/ChromeDevTools/chrome-devtools-mcp/main/docs/tool-reference.md`) lists no permission grant/revoke or browser-domain tool; MDN `Permissions.query` (`https://developer.mozilla.org/en-US/docs/Web/API/Permissions/query`) documents `camera`/`microphone` states; MDN `Permissions.revoke` (`https://developer.mozilla.org/en-US/docs/Web/API/Permissions/revoke`) marks it deprecated and removed from the main spec.

## Prerequisites

- Live venue already running: web `:3000`, gateway `:3001`, core gRPC `:50051`, NATS `:4222`, Postgres `:5432`. STOP LINE: if a port is closed, record the exact missing endpoint and stop; never start a service or retarget the scratch venue.
- DevTools MCP with Chromium fake-media flags already committed in `opencode.json`.
- User ruling on committed binary evidence (recorded in R7 and the Decision log).

## Plan

1. Cut this ticket with the protocol, index row and user rulings recorded by addition.
2. Preflight the venue, accounts, provider ID and wide availability blocks before the first stage.
3. Execute S1–S4 once, capturing PNG + JSON + message artifacts at each stage and loading images into context.
4. Update the relevant tickets' `## Evidence index` tables and commit artifacts + indexes by explicit pathspec.
5. QA gate (owner: testing + QA agents + team lead): verify artifact presence, JSON parseability, PNG readability, ticket index references, and doc integrity; file the grade in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed with `Refs: TKT-419`, QA green cited from `## Audit`; record close verdict + SHAs and flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut a dedicated protocol ticket instead of folding the evidence rules into TKT-418 | TKT-418 is a report-only findings ticket; the new run procedure is a separate process change with its own ACs and close bar | Amending TKT-418 — rejected, it would mix a report with an executable protocol and blur ownership; no ticket — rejected, ticket-first |
| 2026-11-29 | Commit PNGs and JSON under `screenshots/evidence/<ticket-ID>/` | The user explicitly ruled binary+text artifacts must be committed so other agents can load prior proofs; no live secrets are exposed because credentials are test/dev or rotated | Gitignored local evidence — rejected by the user's ruling; redacting captures — rejected, the user ruled there are no live secrets to protect; committing raw production credentials — still forbidden and out of scope |
| 2026-11-29 | Narrowly supersede "never commit binary artifacts" for this path only | A general house rule cannot be silently ignored; naming the exception, its scope and its removal trigger keeps the corpus rule intact elsewhere | Broad waiver — rejected, it would weaken the rule corpus-wide; silent exception — rejected, unreviewable |
| 2026-11-29 | One-shot run with preflight verification | The previous run needed a second provider after a 2-hour block and a non-matching discovery ID; preflight eliminates that class of correction | Incremental run — rejected by explicit user ruling; skipping venue proof — rejected, verdicts must come from executed runs |
| 2026-11-29 | Persist DOM snapshots, not just PNGs | The user asked whether the DOM snapshot can be persistent evidence; `take_snapshot({ pageId, filePath })` writes the a11y-tree text directly to disk, giving a greppable, diffable DOM-derived artifact alongside each image, with `outerHTML` persisted on demand for markup-specific bars. This makes tool-transient evidence durable for other agents. | Images alone — rejected, they cannot be grepped for exact text; raw HTML for every stage — rejected, too large and noisy; re-running the venue to re-derive state — rejected, defeats the one-shot ruling. |
| 2026-11-29 | Make `network.json` a multi-protocol transcript | The user ruled that text evidence must include request/response for all relevant protocols — HTTP, Socket.IO frames, gRPC/RPC calls and server-log lines — not HTTP alone. The previous run's decisive evidence was largely socket events and Core workflow logs, so an HTTP-only bundle would omit the cause path. AC3 now requires every entry to carry protocol, direction, timestamp and endpoint/event. | HTTP-only capture — rejected, it would miss the live failure mechanism; unstructured log dumps — rejected, they are not greppable per exchange; dropping RPC/server logs because they are not browser-visible — rejected, they are recoverable from logs and are part of the proof. |
| 2026-11-29 | Track every artifact by SHA-256 in a separate committed manifest | The user ruled that evidence will be tracked with hashes in another file containing the file SHAs. A manifest generated from actual bytes lets a later agent verify that loaded PNGs/JSON/text are exactly the captured ones and detect drift, without re-running the venue. AC10 re-hashes every listed artifact. | Per-file hash in each ticket's prose — rejected, it is scattered and unverifiable; no hashes — rejected, artifacts can silently change; hand-written manifest — rejected, it must be generated from bytes at capture. |
| 2026-11-29 | Add screencast MP4 per stage with an explicit viewport default | The user asked whether screen recording is supported and to add it to the evidence collection. `screencast_start({pageId,filePath})` / `screencast_stop({pageId})` are supported; there is no resolution flag, so the protocol sets 1280×720 @ DPR 1 via `resize_page`/`emulate` and records the actual numbers in `notes.md`. Video adds motion context that before/after PNGs and DOM text cannot show. | Before/after PNGs only — rejected, they miss the transition; arbitrary viewport sizes — rejected, recordings would not be comparable; assuming a fixed resolution flag exists — rejected, the tool schema has none. |
| 2026-11-29 | Default recording viewport to minimum practical 480p | The user ruled the resolution should be "just enough for agents to analyze without growing in file size." 854×480 @ DPR 1 (16:9, 480p) keeps tiles, buttons and error text legible to an inspecting agent while minimizing MP4 bytes; higher resolutions bloat the committed evidence repo without adding decision-relevant detail. | 1280×720 — rejected as larger than needed for analysis and heavier in git; sub-480p — rejected, tiles and text become unanalyzable; variable per stage — rejected, recordings would not be comparable. |
| 2026-11-29 | Track future evidence binaries with git-lfs via repo-root `.gitattributes` | GitHub LFS is not automatic: it needs a repo-root `.gitattributes` assigning the `lfs` filter plus a git-lfs client on each machine. The local client already has endpoint `https://github.com/MisterLobo/csprng.git/info/lfs` with `basic,xet` transfers configured, so only the attribute rules were missing; PNG/MP4 under `screenshots/evidence/` now become pointer files while JSON/text stay ordinary tracked files. No retroactive migration: `git lfs migrate import` rewrites history (forbidden), and the existing `316q` PNGs remain ordinary committed blobs. | Enabling LFS without `.gitattributes` — rejected, no path is filtered so files stay ordinary blobs; retroactive `git lfs migrate import` — rejected, it rewrites committed history; putting JSON/text under LFS — rejected, text must stay diffable and greppable; per-directory attributes — rejected, repo-root rules cover all future evidence uniformly. |
| 2026-11-29 | Cap screencasts at 10 seconds and record video-only | The user ruled recordings must be short — maximum 10 seconds per stage — and that screencasts have no audio. Small MP4s stay analyzable by agents and keep the LFS-backed repo from bloating; start just before the decisive action and stop immediately after to capture only the grant/decision moment. | Full-call recordings — rejected as unnecessary and heavy (bloat the LFS store and slow analysis); audio capture — rejected as non-evidence for visual UI proofs (and unsupported by `screencast_start`); uncapped length — rejected because file size grows without adding decision-relevant detail. |
| 2026-11-29 | Scope media grants to S4 with a second no-media MCP entry using Chrome auto-deny | The user ruled that a run or stage not needing camera or mic must disable or revoke those permissions; grants must be stage-scoped, not global. Least privilege: a non-media proof must not be able to show a false camera signal, so the five non-media stages use a `chrome-devtools-nomedia` entry without fake-device/fake-UI flags and with `--deny-permission-prompts`; the existing fake-media entry is retained only for `s4-join-leave-rejoin`, which needs the two-peer feed. The MCP catalog exposes no permission tool, so launch-time configuration is the only available stage-scoped mechanism. | `navigator.permissions.revoke()` — rejected, deprecated and removed from the main Permissions spec (MDN); raw CDP permission calls — rejected, no browser-domain tool in the exposed MCP catalog; an isolated `new_page` context — rejected, it isolates cookies/storage but not process-level launch flags; removing the global fake-media flags — rejected, S4 needs them; one browser for all stages — rejected, it would keep fake camera grants global. |

## Acceptance criteria

- [ ] **AC1 — Evidence directory exists (R2, R7).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do test -d "screenshots/evidence/TKT-419/$s" || exit 1; done && echo OK` → exit 0, `OK`.
- [ ] **AC2 — Every stage has before/after PNG (R2).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do for f in before.png after.png; do test -f "screenshots/evidence/TKT-419/$s/$f" || exit 1; file "screenshots/evidence/TKT-419/$s/$f" | grep -q 'PNG image data' || exit 1; done; done && echo OK` → exit 0, `OK`.
- [ ] **AC3 — Multi-protocol transcript parses and is tagged (R3).** Pass bar: `for f in screenshots/evidence/TKT-419/*/network.json; do test -f "$f" || exit 1; bun -e 'const a=JSON.parse(await Bun.file(process.argv[1]).text()); if(!Array.isArray(a)||a.length===0) process.exit(1); for(const e of a){ if(!e.protocol||!e.direction||!e.timestamp||!e.endpoint_or_event) process.exit(1); }' "$f" || exit 1; done && echo OK` → exit 0, `OK`; each entry is protocol-tagged.
- [ ] **AC4 — Messages captured verbatim (R4).** Pass bar: `test -f screenshots/evidence/TKT-419/s1-provider-self-join/messages.txt && grep -Fq 'POST /api/auth/session' screenshots/evidence/TKT-419/s1-provider-self-join/network.json && echo OK` → exit 0, `OK`; the session POST artifact exists and is referenced.
- [ ] **AC5 — Ticket evidence index resolves (R5).** Pass bar: `grep -Fq '## Evidence index' docs/tickets/TKT-418-live-proof-run-findings.md && for f in screenshots/evidence/TKT-419/*/notes.md; do grep -Fq "$(basename "$(dirname "$f")")" docs/tickets/TKT-418-live-proof-run-findings.md || exit 1; done && echo OK` → exit 0, `OK`.
- [ ] **AC6 — Artifacts committed under the named path (R7).** Pass bar: `git ls-files 'screenshots/evidence/TKT-419/*' | wc -l | grep -Eq '^[1-9][0-9]*$' && echo OK` → exit 0, `OK`; at least one PNG/JSON pair is tracked.
- [ ] **AC7 — One-shot session record (R6).** Pass bar: `grep -Fq 'one-shot' docs/sessions/2026-11-29.md && test "$(grep -cF 'mid-run correction' docs/sessions/2026-11-29.md)" -eq 0 && echo OK` → exit 0, `OK`; the run record contains no mid-run correction entry.
- [ ] **AC8 — Doc integrity clean (R1–R7, R2a).** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0`.
- [ ] **AC9 — DOM snapshots persisted (R2, R2a).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do for f in before.snapshot.txt after.snapshot.txt; do test -s "screenshots/evidence/TKT-419/$s/$f" || exit 1; done; done && echo OK` → exit 0, `OK`; each snapshot is non-empty text that a later agent can grep.
- [ ] **AC10 — Evidence hashes tracked (R7).** Pass bar: `test -f screenshots/evidence/TKT-419/manifest.json && bun -e 'const m=JSON.parse(await Bun.file("screenshots/evidence/TKT-419/manifest.json").text()); if(!Array.isArray(m)||m.length===0) process.exit(1); for(const e of m){ if(!e.path||!/^[0-9a-f]{64}$/.test(e.sha256)) process.exit(1); const h=await Bun.file("screenshots/evidence/TKT-419/"+e.path).text(); const s=require("node:crypto").createHash("sha256").update(h).digest("hex"); if(s!==e.sha256) process.exit(1); } console.log("OK")'` → exit 0, `OK`; every listed artifact's stored SHA-256 matches its bytes.
- [ ] **AC11 — Media permissions minimized outside S4 (R2c).** Pass bar: `bun -e 'const s=JSON.parse(await Bun.file("opencode.json").text()).mcp.servers; const m=s["chrome-devtools"]?.command, n=s["chrome-devtools-nomedia"]?.command; const has=(a,f)=>a.some(x=>x.includes(f)); if(!m||!n||!has(m,"use-fake-device-for-media-stream")||!has(m,"use-fake-ui-for-media-stream")||has(n,"use-fake-device-for-media-stream")||has(n,"use-fake-ui-for-media-stream")||has(n,"autoplay-policy")||!has(n,"deny-permission-prompts"))process.exit(1); console.log("OK")' && for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment; do f="screenshots/evidence/TKT-419/$s/notes.md"; test -f "$f" || exit 1; grep -Fq 'chrome-devtools-nomedia' "$f" || exit 1; grep -Eq 'Media permission state: \{"camera":"(denied|prompt)","microphone":"(denied|prompt)"\}' "$f" || exit 1; grep -Fq 'getUserMedia probe: NotAllowedError' "$f" || exit 1; done && grep -Fq 's4-join-leave-rejoin' screenshots/evidence/TKT-419/s4-join-leave-rejoin/notes.md && echo OK` → exit 0, `OK`; the fake-media flags survive only on `chrome-devtools`, the no-media entry carries the auto-deny switch, all five non-media stages record a non-granted query state plus a denied `getUserMedia` probe, and S4 records the media stage.

## Verification

Commands run while filing this protocol (read-only):

```
node scripts/gate-ticket-required-sections.mjs → PASS (REGRESSION=0)
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0
```

The AC probes above are future run bars, not claimed passes at cut time.

### LFS verification

Commands run after adding repo-root `.gitattributes` (read-only, no history migration):

```
git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/before.png
screenshots/evidence/TKT-419/s1-consumer-signup/before.png: filter: lfs
git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/recording.mp4
screenshots/evidence/TKT-419/s1-consumer-signup/recording.mp4: filter: lfs
git lfs ls-files
(empty — no pointer files; existing 316q PNG blobs were NOT migrated)
```

`git lfs env` already reports endpoint `https://github.com/MisterLobo/csprng.git/info/lfs` with `basic,xet` transfers; only the attribute rules were missing.

### Media-permission mechanism research (R2c)

Commands/probes run while filing R2c (read-only; no browser or service was started, so no live `PermissionStatus` is claimed here):

```
search({namespace:"chrome-devtools"}) -> 33 tools; no permission grant/revoke tool,
no CDP/browser-domain tool; `emulate` has no permission field; `new_page` exposes
only `isolatedContext` (cookies/storage isolation, not launch flags).
grep -n -A2 -B2 deny-permission-prompts <(base64 -d perm-readme.b64)
  -> line 151: "The `--deny-permission-prompts` command line switch will cause all
     permissions to be automatically denied."
sed -n '228,236p' permission_request_manager.cc
  -> HasSwitch(kDenyPermissionPrompts) => request->PermissionDenied(); headless
     also denies at request time.
node scripts/gate-ticket-required-sections.mjs -> REGRESSION=0, VERDICT: PASS
node scripts/gate-doc-integrity.mjs --quiet -> REGRESSION=0, VERDICT: PASS
```

Sources: `https://chromium.googlesource.com/chromium/src/+/HEAD/components/permissions/README.md`, `https://chromium.googlesource.com/chromium/src/+/HEAD/components/permissions/permission_request_manager.cc`, `https://raw.githubusercontent.com/ChromeDevTools/chrome-devtools-mcp/main/docs/configuration.md`, `https://raw.githubusercontent.com/ChromeDevTools/chrome-devtools-mcp/main/docs/tool-reference.md`, `https://developer.mozilla.org/en-US/docs/Web/API/Permissions/query`, `https://developer.mozilla.org/en-US/docs/Web/API/Permissions/revoke`. The observed permission state is the literal value each stage's `notes.md` records during the future run; AC11 is unticked until then.

## Audit

Protocol ticket at `draft`; no code review or close verdict filed yet. The owner lane will file an `## Audit` row with the QA-stage grade and SHAs at close.

## Risks / follow-ups

- The binary-evidence exception is narrow; any other use of `screenshots/evidence/` for non-proof binaries needs a new ruling.
- Large PNGs increase repo size; stage bundles should stay limited to decision-bearing frames (before/after per stage, not video dumps).
- Nx/test gates do not validate image content; AC2 checks PNG format only, and human/agent inspection of loaded images is recorded in `notes.md`.
