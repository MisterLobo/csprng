<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Structured one-shot live proof with committed screenshot/JSON evidence

- **Type:** feature
- **Priority:** P1
- **Tags:** dx, frontend, backend
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter, run conductor); (implementer pending); (testing pending); (QA pending); (closer pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

The next live proof run executes all stages once, in order, with no mid-run corrections, and every stage leaves committed visual and textual evidence under `screenshots/evidence/<ticket-ID>/` that any other agent can load and analyze without repeating the run. Each relevant ticket carries an evidence index pointing to those artifacts.

## Requirements

- **R1 — Standard paths only.** Every stage begins by navigating through the app's nav menu or the address bar. No direct room URL, stub endpoint, DB write, service start, or API call substitutes for a UI step (`/conference` is excluded by the 2026-11-29 ruling in `TKT-418`). Supersedes: none.
- **R2 — Screenshot and DOM snapshot per stage.** Each stage captures a `before.png` and an `after.png` with the DevTools screenshot tool, PLUS `before.snapshot.txt` and `after.snapshot.txt` from the DevTools a11y/DOM snapshot tool, saved under `screenshots/evidence/<ticket-ID>/<stage>/`. The PNGs are loaded into context for inspection; the text snapshots are searchable persistent evidence of the DOM state at each boundary. Every stage screenshot is captured full-page by default with `fullPage: true` — including `before.png` and `after.png` — and each PNG's a11y/DOM snapshot is persisted alongside it; all full-page artifacts are hashed in `manifest.json`. A viewport-only or `uid`-scoped capture is allowed ONLY when the evidence target is a dialog message or a specific focused area; it must be named explicitly (e.g. `dialog.png`, `focused.png`) with the reason recorded in that stage's `notes.md`. Supersedes: none.
- **R2a — Raw DOM on demand.** Where a bar depends on literal markup (e.g. `role="img"`, `aria-pressed`, `srcObject` attach), an `evaluate_script` return of the relevant `outerHTML` is persisted as `dom.html` in the same stage directory. Supersedes: none.
- **R2b — Screen recording per stage.** Each stage is recorded with the DevTools MCP screencast tool to `recording.mp4` in the stage directory: `screencast_start({ pageId, filePath })`, perform the stage actions, `screencast_stop({ pageId })`. The MP4 is committed with the other artifacts and hashed in the manifest. Supersedes: none.
- **R3 — Multi-protocol transcript.** `network.json` is a protocol-tagged transcript of EVERY decision-bearing exchange, not only HTTP: (a) HTTP request/response bodies with method, URL, status and timing; (b) Socket.IO frames — emitted event name, payload, ack and received `room:*`/`peer:*` events with timestamps; (c) gRPC/RPC calls — method, request, response/status and latency as observed in client or gateway logs; (d) referenced server-log lines from Signal/Core/Gateway with file, line numbers and exact text. Each entry carries `{protocol, direction, timestamp, endpoint_or_event, payload_or_excerpt, source}`. The raw HTTP body files remain alongside it. Supersedes: none.
- **R4 — Verbatim messages.** Every error or success message observed in the UI or console is written byte-for-byte into `messages.txt` or `console.json` in the same stage directory; paraphrases are not evidence. Supersedes: none.
- **R5 — Ticket evidence index.** Each ticket whose ACs rely on the run carries an `## Evidence index` table mapping stage → artifact paths, so a reviewer can find the proof directly. Supersedes: none.
- **R6 — One-shot discipline.** Provider identity, wide availability blocks, consumer accounts and the booking path are prepared and verified before stage execution begins; the run then proceeds S1→S4 without mid-run provisioning corrections. A blocked stage is recorded with its artifacts and the run advances only where a prior ruling allows (Stripe S3a record-and-proceed). Supersedes: none.
- **R7 — Committed binary + text evidence.** PNGs and JSON files are committed under `screenshots/evidence/<ticket-ID>/` in the same logical change as the stage evidence index. The user ruled on 2026-11-29 that no live secrets are exposed in these captures — any credentials present are test/dev or rotated afterward — so no redaction is required. This is a NARROW supersession of the corpus rule "never commit binary artifacts", limited to this path and this evidence purpose; it ends when the user rules otherwise or an evidence-retention policy replaces it. Supersedes: `docs/house-rules.md` "Never commit binary artifacts", via user ruling 2026-11-29.
- **R7a — LFS-backed binaries.** Future PNG and MP4 evidence under `screenshots/evidence/` is stored through git-lfs pointer files via repo-root `.gitattributes` rules (`filter=lfs diff=lfs merge=lfs -text` for `**/*.png` and `**/*.mp4`). JSON/text artifacts stay ordinary tracked files, and no history migration is performed: existing `316q` PNGs remain ordinary committed blobs. Supersedes: none.
- **R2c — Media permission minimization.** Any stage that does not need camera or mic MUST run in a browser launched WITHOUT `--use-fake-device-for-media-stream`, `--use-fake-ui-for-media-stream` or `--autoplay-policy=no-user-gesture-required`, with camera/mic permission requests auto-denied. Media grants are stage-scoped, never global to the run: only `s4-join-leave-rejoin` needs media (the two-peer real-feed proof in the `TKT-418` stage protocol), and it alone uses the existing fake-media `chrome-devtools` entry. No permission state was observed while filing this requirement (house rule 5 forbids launching a browser here); each non-media stage's `notes.md` must record the literal `navigator.permissions.query` result and the negative `getUserMedia` probe result at run time, by the mechanism in Implementation details. Supersedes: none.
- **R8 — WebM/VP9 recording artifact (supersedes R2b's format and filename pin).** Each stage's committed recording is `<stage>/recording.webm`: video-only VP9, duration <=10s, produced by recording a transient MCP MP4 at a path outside `screenshots/evidence/` and re-encoding it with `ffmpeg -i <tmp>.mp4 -c:v libvpx-vp9 -crf 36 -b:v 0 -an <stage>/recording.webm`; the transient MP4 is discarded before commit and never appears in the evidence tree. The WebM's raw-byte SHA-256 is listed in `manifest.json`. User ruling 2026-11-29, measured on the 9s 854x480 668K video-only AV1 source `screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4`: AV1 WebM `-c copy` remux 669K (no size benefit), VP9 WebM 240K (~64% smaller), H.264 MP4 122K (smallest but another lossy re-encode and less open). Repo-root `.gitattributes` gains a `screenshots/evidence/**/*.webm` LFS rule while the PNG and MP4 rules stay for legacy artifacts; no history migration. Supersedes: R2b (recording format and filename only), via user ruling 2026-11-29.

## Background / context

The 2026-11-29 re-proof succeeded behaviorally, but its a11y snapshots, network bodies and DOM probes lived only in tool responses; the ticket recorded prose, not artifacts. The user then ruled that the next run must be one-shot and structured: navigate via nav/address bar, screenshot and load the image, save evidence, advance; every stage gets a screenshot; every error/success message is persisted; network request/response go to JSON; artifacts are referenced from the relevant tickets. The user further ruled that binary PNGs **and** text artifacts are committed under `screenshots/evidence/<ticket-ID>/` so other agents can load prior proofs, and that no live secrets are exposed. Related: `TKT-418` (findings and re-proof protocol), `TKT-207an`, `TKT-207ap`, `TKT-416c`, `TKT-331i`.

## Scope

- In scope:
  - The evidence directory convention and per-stage artifact format.
  - The one-shot run discipline and the stage-by-stage capture procedure.
  - Evidence-index sections in the tickets whose ACs rely on the run.
  - Committing PNG + JSON artifacts under the named path.
  - The `chrome-devtools-nomedia` MCP entry in `opencode.json` (named deliverable of this ticket — see Implementation details).
  - The repo-root `.gitattributes` WebM LFS rule (`screenshots/evidence/**/*.webm`), keeping the existing PNG and MP4 rules for legacy TKT-207ao artifacts; no history migration.
- Out of scope / non-goals:
  - Product source code, schema, migrations, ADRs, or service configuration changes.
  - Starting or stopping services; DB writes; modifying venue state.
  - Redacting test/dev credentials in captures (user ruling).
  - Re-running the 2026-11-29 proof; this ticket governs the NEXT run.

Interface boundaries: the run consumes the web UI and the DevTools MCP (`take_screenshot`, `get_network_request`, `list_console_messages`); this ticket owns the capture format and commit path. The owning call tickets (`TKT-207an`, `TKT-207ap`, `TKT-416c`, `TKT-331i`) own their ACs — this ticket supplies evidence to them, never rewrites their bars. `TKT-418` owns the stage protocol; this ticket adds the artifact layer.

## Implementation details

- Directory: `screenshots/evidence/<ticket-ID>/<stage>/` where stage is `s1-consumer-signup`, `s1-provider-self-join`, `s2-discovery-booking`, `s3a-stripe`, `s3b-simulate-payment`, `s4-join-leave-rejoin`.
- Files per stage: `before.png`, `after.png`, `before.snapshot.txt`, `after.snapshot.txt`, optional `dom.html`, `recording.mp4`, `network.json`, `console.json`, `messages.txt`, `notes.md`.
- Recording artifact supersession (R8): `recording.webm` supersedes the earlier `recording.mp4` entry in the per-stage file list above. Under TKT-419 the committed stage recording is `recording.webm` only — no MP4 artifact is committed under this ticket (the transient MCP MP4 is written outside `screenshots/evidence/` and deleted before commit); the legacy TKT-207ao MP4 is untouched.
- Recording tool calls: `screencast_start({ pageId, filePath: "screenshots/evidence/<ticket-ID>/<stage>/recording.mp4" })` at stage start, `screencast_stop({ pageId })` at stage end. One file per stage; keep recordings short (decision-bearing actions only).
- Recording constraints (R2b): `screencast_start` captures video only — there is no audio track — so stage recordings are silent; do not expect or add an audio stream. Per the user ruling 2026-11-29 each recording is capped at **10 seconds**: start `screencast_start` immediately before the decisive action and call `screencast_stop` immediately after, capturing only the grant/decision moment. Small MP4s stay analyzable and keep the LFS-backed repo from bloating.
- Resolution: `screencast_start` has NO resolution parameter — it records the current page viewport. Set it explicitly before recording with `resize_page({ pageId, width: 854, height: 480 })` (or `emulate({ viewport: "854x480x1" })` for DPR 1), then verify with `evaluate_script` returning `innerWidth`, `innerHeight`, `devicePixelRatio`. Record those three numbers in `notes.md`. No fixed preset list exists; any viewport the browser accepts is available, and **854×480 @ DPR 1 (480p, 16:9)** is the protocol default: the user ruled to use the minimum practical resolution to keep MP4 artifacts small while still legible.
- Evidence root also carries `manifest.json`: one committed file listing every artifact's relative path, SHA-256 hash and byte size. It is generated from the actual bytes after capture (never hand-written) and committed with the artifacts; each ticket's evidence index references it.
- Screenshot tool call: `take_screenshot({ pageId, filePath, format: "png" })`; to load the image into context, read the saved file back with the `read` tool (the tool attaches OR saves in one call, not both).
- Full-page screenshot tool call (R2): every stage screenshot is captured full-page by default — `take_screenshot({ pageId, filePath, format: "png", fullPage: true })` — including `before.png` and `after.png`, with `filePath` set to `screenshots/evidence/<ticket-ID>/<stage>/<name>.png`; persist the matching a11y/DOM snapshot as `<name>.snapshot.txt` and hash every PNG/snapshot in `manifest.json`. A viewport-only or `uid`-scoped capture (`take_screenshot({ pageId, uid, filePath, format: "png" })`, omitting `fullPage`) is allowed ONLY when the evidence target is a dialog message or a specific focused area; name it explicitly (`dialog.png`, `focused.png`) and write a line `Partial capture: <name> - <reason>` in that stage's `notes.md`. `uid` is mutually exclusive with `fullPage`: pass `uid` only for focused/dialog cases, never alongside `fullPage: true`.
- DOM snapshot tool call: `take_snapshot({ pageId, filePath })` writes the a11y-tree text directly to disk (it attaches OR saves, not both); read it back with `read` when inspecting. This is the persistent DOM-derived evidence — compact, greppable, diffable. Raw markup, when a bar needs it, comes from `evaluate_script` returning `document.documentElement.outerHTML` or a scoped element's `outerHTML`, persisted as `dom.html`.
- Network tool call: `get_network_request({ pageId, reqid, requestFilePath, responseFilePath })` writes HTTP bodies verbatim. Socket.IO frames come from page-side instrumentation of the client socket (`emit` and `on` payloads captured in `window.__evidenceFrames` and serialized at stage end) plus the DevTools socket polling requests if visible; gRPC/RPC entries come from Core/Signal/Gateway debug logs or gateway client traces; server-log excerpts are copied with file path, line numbers and exact timestamps into the same JSON. `network.json` is an array of `{protocol, direction, timestamp, endpoint_or_event, payload_or_excerpt, source}`; HTTP bodies are referenced by `requestFile`/`responseFile`, other protocols inline their payload or excerpt. No protocol is dropped because it is "not HTTP".
- Console: `list_console_messages({ pageId })` output saved verbatim to `console.json`; UI banners copied byte-for-byte to `messages.txt`.
- `notes.md` records expected vs actual, tenant/provider/booking IDs, AC references, and the exact command or probe used.
- Ticket evidence index rows: `| Stage | Artifacts | ACs supported |`, with relative paths from repo root.
- One-shot preflight: create accounts and provider with wide blocks, verify provider IDs in DB via explicit-column reads, and confirm the bookable slot BEFORE the first screenshot. No provisioning after stage S1 begins.
- No-media browser context (R2c): add a second named MCP server entry `chrome-devtools-nomedia` in `opencode.json` (implementation lane's change, NOT part of this amendment), using the same `chrome-devtools-mcp@1.14.0` binary, `--executablePath=/usr/bin/chromium`, `--no-usage-statistics` and `--no-performance-crux`, WITHOUT the three fake-media flags, and WITH `--chrome-arg=--deny-permission-prompts`. Run `s1-consumer-signup`, `s1-provider-self-join`, `s2-discovery-booking`, `s3a-stripe` and `s3b-simulate-payment` through `chrome-devtools-nomedia`; switch to the existing fake-media `chrome-devtools` entry only for `s4-join-leave-rejoin`. Upstream docs state `--chromeArg` "Only applies when Chrome is launched by chrome-devtools-mcp", so each named entry launches its own browser with its own flags. `new_page({ isolatedContext })` is NOT a substitute: it isolates cookies/storage, not process-level Chrome launch flags. `--deny-permission-prompts` denies ALL permission requests in that browser, so any non-media stage that later needs another permission is BLOCKED, not silently re-granted.
- Flag-form clarification (R2c): the working `opencode.json` entry uses the CLI form `--chrome-arg=<flag>` (the committed fake-media entry already uses `--chrome-arg=--use-fake-device-for-media-stream`); the upstream configuration docs' `--chromeArg` is documentation spelling of the same switch, not a contract pin. AC11 checks the effective `deny-permission-prompts` substring, not either spelling.
- Permission probe and recording (R2c): at the start of every non-media stage call `evaluate_script({ pageId, function: "async () => { const c = await navigator.permissions.query({name:'camera'}); const m = await navigator.permissions.query({name:'microphone'}); return {camera:c.state, microphone:m.state}; }", waitForStableDom: false })` and write the returned JSON verbatim into that stage's `notes.md` as `Media permission state: {"camera":"<state>","microphone":"<state>"}`. Then call `evaluate_script({ pageId, function: "async () => { try { await navigator.mediaDevices.getUserMedia({audio:true,video:true}); return 'GRANTED-UNEXPECTED'; } catch (e) { return e.name; } }", waitForStableDom: false })` and write `getUserMedia probe: <returned value>` in the same note. A `GRANTED-UNEXPECTED` result BLOCKS the stage. Because Chromium denies at request time (`components/permissions/permission_request_manager.cc:228-231` calls `request->PermissionDenied()`), `query` may still report `prompt`; record that literal value together with the `NotAllowedError` rejection — never infer or write `denied` unless it was the literal returned state. Also record the MCP entry name and the stage that needed media (`s4-join-leave-rejoin`) in `notes.md`.
- R2c source evidence (read-only, 2026-11-29): Chromium `components/permissions/README.md` "Automatic actions" (`https://chromium.googlesource.com/chromium/src/+/HEAD/components/permissions/README.md`) states `--deny-permission-prompts` auto-denies all permissions; `permission_request_manager.cc:228-231` shows the request-time denial; chrome-devtools-mcp configuration docs (`https://raw.githubusercontent.com/ChromeDevTools/chrome-devtools-mcp/main/docs/configuration.md`) document `--chromeArg`; its tool reference (`https://raw.githubusercontent.com/ChromeDevTools/chrome-devtools-mcp/main/docs/tool-reference.md`) lists no permission grant/revoke or browser-domain tool; MDN `Permissions.query` (`https://developer.mozilla.org/en-US/docs/Web/API/Permissions/query`) documents `camera`/`microphone` states; MDN `Permissions.revoke` (`https://developer.mozilla.org/en-US/docs/Web/API/Permissions/revoke`) marks it deprecated and removed from the main spec.
- Manifest hash input (B1, R7): the manifest generator hashes RAW BYTES — `Buffer.from(await Bun.file(path).arrayBuffer())` fed to `createHash("sha256").update(...)` — never `Bun.file(path).text()`. Decoding a PNG/MP4 to text changes the bytes and can never match a byte-level SHA-256; AC10 re-hashes the same raw bytes.
- `opencode.json` (B3, R2c) is a NAMED DELIVERABLE of TKT-419, not an external change: the implementation lane adds the `chrome-devtools-nomedia` MCP entry (same `chrome-devtools-mcp@1.14.0` binary, `--executablePath=/usr/bin/chromium`, `--no-usage-statistics`, `--no-performance-crux`, no fake-media flags, `--chrome-arg=--deny-permission-prompts`) under this ticket's `Refs: TKT-419` and lists the file in `## Files touched (TKT-419)`. This supersedes the earlier parenthetical "(implementation lane's change, NOT part of this amendment)" in the no-media bullet above: that lane is this ticket's own implementation lane and the entry is in scope. It narrows the blanket "service configuration changes" out-of-scope line to exclude this one MCP-catalog edit only; all other service configuration stays out of scope.
- `notes.md` per-stage header lines (AC15, R1): record `Navigation: nav menu` or `Navigation: address bar` plus `Bypass markers: none` at the start of each stage note. Navigation through a direct room URL, stub endpoint, DB write, service start or API call substituting for a UI step makes the line false and the bar red.
- WebM/VP9 recording artifact (R8, supersedes R2b's MP4 filename): the MCP screencast still records a transient MP4, but at a path OUTSIDE `screenshots/evidence/` (use `tmp/tkt419-<stage>.mp4`, a gitignored project working path, never a system temp path). Immediately re-encode with `ffmpeg -i tmp/tkt419-<stage>.mp4 -c:v libvpx-vp9 -crf 36 -b:v 0 -an screenshots/evidence/TKT-419/<stage>/recording.webm`, then delete the transient MP4 before commit. The committed stage artifact is `recording.webm` only: video-only VP9, no audio stream, duration <=10s. Verify with `ffprobe -v error -show_entries stream=codec_name -of csv=p=0 <webm>` (`vp9`), `ffprobe -v error -show_entries stream=codec_type -of csv=p=0 <webm>` (`video`, no `audio` line) and `ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 <webm>` (0 < d <= 10). Hash the WebM's raw bytes in `manifest.json` per the manifest-hash bullet above. AC16/AC17 supersede the pass-1 AC13/AC14 MP4 bars by addition; their landed text is untouched.
- Measurement basis (user ruling 2026-11-29): ffmpeg n9.1 with libvpx-vp9 and the WebM muxer is installed. On the 9s, 854x480, 668K video-only AV1 source `screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4`, an AV1-to-WebM `-c copy` remux is 669K (no size benefit), the VP9 re-encode above is 240K (~64% smaller), and H.264 MP4 (`libx264 -crf 30 -an`) is 122K but needs another lossy re-encode and is less open. The 240K VP9 WebM was adopted; the transient MP4 is never committed and the legacy 207ao MP4 stays as-is.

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
| 2026-11-29 | Capture full-page screenshots where page content exceeds the 854×480 viewport | The user ruled that some pages are taller than the recording viewport, so viewport-only PNGs can omit decision-bearing evidence that sits off-screen; `take_screenshot` supports `fullPage: true` (incompatible with `uid`), saved as `full.png` plus `full.snapshot.txt` with both hashed in the manifest, and applied only where `notes.md` records `Content exceeds viewport: yes`. | Viewport-only always — rejected, it misses off-screen evidence on tall pages; full-page always — rejected, it bloats the LFS-backed repo for pages that fit the viewport; `uid`-scoped full-page — rejected, `fullPage` is incompatible with `uid`; ad-hoc per-stage screenshot without a manifest entry — rejected, artifacts must be hashed and greppable. |
| 2026-11-29 | Make full-page capture the default for every stage screenshot; allow partial/`uid` capture only for dialogs or focused areas | The user refined the ruling: screenshots are FULL PAGE by default, so `before.png`/`after.png` are captured with `fullPage: true` — partial/viewport captures miss off-screen decision-bearing evidence. A viewport-only or `uid`-scoped capture is permitted only when the target is a dialog message or a specific focused area (named `dialog.png`/`focused.png` with the reason in `notes.md`); `uid` is mutually exclusive with `fullPage`. This supersedes the conditional "taller-than-viewport" row immediately above. | Viewport-only by default — rejected, it drops off-screen evidence; full-page always even for dialogs/focused areas — rejected as noisy, it buries the targeted message in a large image; `uid` combined with `fullPage` — rejected, the two are mutually exclusive per the tool schema. |
| 2026-11-29 | Pre-flight fix pass 1: land blocker set B1–B4 and L1–L2 (raw-byte hashing, future-run AC7, `opencode.json` ownership, five-ticket AC5, Files touched, R2b/R7a/R1 ACs, narrowed AC8 citation) | Pass-1 technical and lifecycle reviews found bars red by construction or vacuous, not merely deliverable-absent: AC10 hashed decoded text and so could never match a byte-level SHA-256 of PNG/MP4; AC7 counted a literal in the immutable 2026-11-29 session which already contains it twice in landed sections; AC11 required a config entry the ticket disowned; AC5 scanned one ticket while R5 names five; R2b, R7a and R1 were untraced; `## Files touched (TKT-419)` was missing. Fixing the bars at draft makes the close bar executable while `Status` stays `draft` and no AC is ticked. | Leaving blockers for the implementation lane — rejected, an unexecutable bar would fail every future promotion pass; rewriting or deleting old decision or session bytes — rejected, append-only is immutable; closing the ticket as unmeetable — rejected, not reached, the defects are fixable; switching recordings to WebM — rejected, the user only asked which format is better and has not ruled to switch, so `.mp4` and its LFS pattern stay. |
| 2026-11-29 | Adopt WebM/VP9 as the committed recording format; supersede the pass-1 MP4 pins by addition | The user ruled "adopt your recomm" on 2026-11-29, superseding the earlier no-switch instruction. Measured with ffmpeg n9.1 on the 9s, 854x480, 668K video-only AV1 source `screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4`: AV1-to-WebM `-c copy` remux 669K (no size benefit); VP9 WebM (`libvpx-vp9 -crf 36 -b:v 0 -an -deadline good -cpu-used 5`) 240K, about 64% smaller; H.264 MP4 (`libx264 -crf 30 -an`) 122K. VP9 WebM wins on size while staying open and avoiding a second lossy re-encode; the MCP MP4 becomes a transient intermediate outside the evidence tree, discarded before commit. `.gitattributes` gains the `screenshots/evidence/**/*.webm` LFS rule while PNG/MP4 rules remain for legacy TKT-207ao artifacts; no history migration. R8 supersedes R2b's format/filename pin and AC16/AC17 supersede AC13/AC14; all landed bytes stay untouched. | Keeping native AV1 MP4 — rejected, the user ruled to switch; AV1 WebM `-c copy` remux — rejected, 669K is no smaller than the 668K source; H.264 MP4 — rejected, although smallest at 122K it needs another lossy re-encode and is less open; rewriting the pass-1 MP4 rows, R2b, AC13 or AC14 — rejected, landed bytes are append-only; retroactive `git lfs migrate import` — rejected, it rewrites history. |
| 2026-11-29 | Pass-2 fix B1: re-key AC7 from the generic `one-shot` literal to the future-run execution marker `TKT-419 one-shot run executed` | At HEAD `$(date +%F)` is `2026-11-29`; executing the pass-1 bar found `one-shot` 7 times and zero `mid-run correction` matches in `docs/sessions/2026-11-29.md`, so it returned exit 0 / `OK` before any run, and its prose claim ("contains the literal twice", "excluded by design") was false of the tree. The marker is absent from every session file (`grep -Frq 'TKT-419 one-shot run executed' docs/sessions/` exit 1), so the re-keyed bar exits 1 at cut time and can only go green when the run writes that marker into its own dated session file; the negative mid-run-correction probe stays scoped to that same file. | Leaving the pass-1 bar — rejected, it is vacuous-green; deleting or reordering landed decision rows — rejected, append-only; adding a parallel AC while leaving AC7 green by construction — rejected, AC7 is the R6 close bar; changing the date source — rejected, the run's own dated session file is the record the Goal names. |
| 2026-11-29 | Pass-2 fixes B2/B3: waive superseded AC13/AC14 inline and by `## AC waivers` rows; clarify WebM supersession and the `--chrome-arg=` spelling | AC13/AC14 are retained landed history superseded by AC16/AC17 under R8, but unticked boxes on a future `done` ticket trip `gate-done-ac-ticked.mjs` F1; that gate requires BOTH an inline uppercase token and a 4-column waiver row, so both halves were added without ticking either box. The per-stage file list still named `recording.mp4` and the no-media bullet cited upstream `--chromeArg`, reading as live pins after R8 and against the working `opencode.json` entry; additive notes resolve both without rewriting landed bytes. | Ticking AC13/AC14 — rejected, their MP4 bars are superseded and must not be claimed met; rewriting their lines — rejected, append-only; a waiver row without the inline token or vice versa — rejected, the gate refuses a half-waiver; rewriting the landed R2b or `--chromeArg` text — rejected, append-only. |
| 2026-11-29 | Pass-2 landing record: the fix set was swept into `debde47c3` under `Refs: TKT-420` by a concurrent lane; re-anchored here without rewriting history | The fix lane staged this file by explicit pathspec, but its own commit was aborted by a lint-staged backup failure; before a retry, a concurrent TKT-420 commit swept the staged ticket into a two-root commit (`docs/local-k8s-setup-and-deploy.md` plus this ticket). Rewriting, amending or reverting that commit is forbidden, so its landed bytes stand and this append-only row records the misattribution: the code-review footer precondition reads every file in scope as committed under this ticket's own `Refs:`. Both required gates were re-run green on the final content; `Status` stays `draft` and no AC is ticked. | Amending or resetting `debde47c3` — rejected, no history rewrite and the commit is not ours; `git revert` — rejected, it would delete the landed pass-2 fixes; leaving the sweep unrecorded — rejected, the footer is the attribution record; pushing — forbidden. |
| 2026-11-29 | Pass-3 lifecycle fix: align the `## Risks / open questions` heading with TEMPLATE.md:472 | Lifecycle pass 3 found the heading at line 285 read `## Risks / follow-ups`, diverging from the canonical `docs/tickets/TEMPLATE.md:472` heading `## Risks / open questions`; the single heading line was changed and the three bullets beneath it left byte-identical. No other heading in this ticket was renamed, and TKT-418's variant is untouched history. | Leaving the non-canonical heading — rejected, it fails the template's exact-heading requirement; renaming the bullets or any other heading — rejected, the fix is the heading line only; touching TKT-418's heading — rejected, it is another ticket's landed history; rewriting existing decision rows — rejected, append-only. |
| 2026-11-29 | Promotion pre-flight verdict: draft -> open after pass-4 dual ACCEPT | The two read-only lanes ran the full loop. Pass 1: HOLD with 4 technical blockers (AC10 decoded-text hash, AC7 vacuous literal count, AC11 disowned config entry, AC5 single-ticket scan) + 2 lifecycle blockers (missing `## Files touched (TKT-419)`, untraced R2b/R7a/R1); fixed by commits `15142385b` (pass-1 fixes B1-B4, L1-L2), `312fa9b49` (WebM/VP9 adoption), `e946a4461` (pass-2 fixes: re-key AC7, waive AC13/AC14), `8e3a61941` (pass-3 Risks heading). Pass 2: HOLD on vacuous AC7 (bare `one-shot` literal already present in the immutable dated session) and the AC13/AC14 waiver form; re-keyed AC7 to `TKT-419 one-shot run executed` and added inline WAIVED tokens plus `## AC waivers` rows. Pass 3: HOLD on the non-canonical `## Risks / follow-ups` heading vs TEMPLATE.md:472; renamed to `## Risks / open questions`. Pass 4: technical lane ACCEPT at HEAD `6dc3736ed12d16c5fe2d7a59a865687d827957e1` (implementation-detail grade A−, no blockers; only non-blocking observations: stale LFS note at :216-217, screencast path at :59, AC6 under-check); lifecycle lane ACCEPT at HEAD `3ca183f37c88b46ef3e758aad6e735be610eb5f5` (no blockers; scope-clarity's sole REGRESSION is foreign TKT-353). Byte-identical diff proof: `git diff` on `docs/tickets/TKT-419-structured-one-shot-live-proof-evidence.md`, `docs/tickets/README.md`, `.gitattributes` and `opencode.json` is EMPTY for technical-HEAD..lifecycle-HEAD, lifecycle-HEAD..current-HEAD and technical-HEAD..current-HEAD, so both ACCEPTs apply to one effective HEAD. Status flips draft -> open with the README index row mirrored in the same commit; all 17 ACs stay unticked and no implementation lane is dispatched by this commit. | Keeping draft after dual ACCEPT — rejected, house rules require both halves ACCEPT at one HEAD; dispatching before promotion — rejected, pre-flight runs first; rewriting earlier pass rows — rejected, decision log is append-only; running a fifth pass — rejected, the loop caps at 10 and both halves already returned ACCEPT; touching the session log, other tickets, evidence, config or source — rejected, outside this slice. |
| 2026-11-29 | Status correction by addition: `open` -> `in-progress` | Implementation slices had already landed under this ticket's own `Refs: TKT-419` footer while the status field still read `open`: config `28f4bed501e9dbbfb71a2ed97647d2ae4a74363c` (no-media Chrome DevTools MCP entry), one-shot evidence `b301d37bfa396a9cad6eaa4ed1922a8df97082bf` (one-shot proof execution), evidence indexes `1bcdb021b43c04ea99dc4393b414c0ee1baf10c3` (ticket evidence indexes). The status-advances-with-stage rule requires the flip to `in-progress` when the dev lane was dispatched and the build began landing; this addition corrects that lag. No gate was skipped: QA is still pending, no AC is ticked, and the ticket is not closed; the README index TKT-419 status cell is mirrored in the same commit. | Leaving `open` — rejected, it misreports the stage the build already reached and violates status-advances-with-stage; flipping to `qa` or `done` — rejected, QA has not run and ACs are unticked, that would skip gates; rewriting earlier decision rows — rejected, append-only; editing other README rows or any other file — rejected, outside this slice. |

## Acceptance criteria

- [x] **AC1 — Evidence directory exists (R2, R7).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do test -d "screenshots/evidence/TKT-419/$s" || exit 1; done && echo OK` → exit 0, `OK`.
- [x] **AC2 — Every stage has before/after PNG (R2).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do for f in before.png after.png; do test -f "screenshots/evidence/TKT-419/$s/$f" || exit 1; file "screenshots/evidence/TKT-419/$s/$f" | grep -q 'PNG image data' || exit 1; done; done && echo OK` → exit 0, `OK`.
- [x] **AC3 — Multi-protocol transcript parses and is tagged (R3).** Pass bar: `for f in screenshots/evidence/TKT-419/*/network.json; do test -f "$f" || exit 1; bun -e 'const a=JSON.parse(await Bun.file(process.argv[1]).text()); if(!Array.isArray(a)||a.length===0) process.exit(1); for(const e of a){ if(!e.protocol||!e.direction||!e.timestamp||!e.endpoint_or_event) process.exit(1); }' "$f" || exit 1; done && echo OK` → exit 0, `OK`; each entry is protocol-tagged.
- [x] **AC4 — Messages captured verbatim (R4).** Pass bar: `test -f screenshots/evidence/TKT-419/s1-provider-self-join/messages.txt && grep -Fq 'POST /api/auth/session' screenshots/evidence/TKT-419/s1-provider-self-join/network.json && echo OK` → exit 0, `OK`; the session POST artifact exists and is referenced.
- [x] **AC5 — Evidence index in all five relevant tickets (R5).** Pass bar: `for t in docs/tickets/TKT-418-live-proof-run-findings.md docs/tickets/TKT-207an-midcall-camera-toggle-echo.md docs/tickets/TKT-207ap-rejoin-early-producer-carrier.md docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md docs/tickets/TKT-331i-provider-redemption-transport.md; do grep -Fq '## Evidence index' "$t" || exit 1; for f in screenshots/evidence/TKT-419/*/notes.md; do grep -Fq "$(basename "$(dirname "$f")")" "$t" || exit 1; done; done && echo OK` → exit 0, `OK`; each of the five named tickets carries an index resolving every stage.
- [x] **AC6 — Artifacts committed under the named path (R7).** Pass bar: `git ls-files 'screenshots/evidence/TKT-419/*' | wc -l | grep -Eq '^[1-9][0-9]*$' && echo OK` → exit 0, `OK`; at least one PNG/JSON pair is tracked.
- [x] **AC7 — One-shot session record for the future run (R6).** Pass bar: `RUN_SESSION="docs/sessions/$(date +%F).md"; test -f "$RUN_SESSION" && grep -Fq 'TKT-419 one-shot run executed' "$RUN_SESSION" && test -z "$(grep -Ei '^#{2,3} .*mid-run correction|^[[:space:]]*mid-run correction[[:space:]]*:' "$RUN_SESSION")" && echo OK` → exit 0, `OK`; the future run's own dated session file contains the execution marker `TKT-419 one-shot run executed` and no mid-run correction section or event line. The marker is absent from every session file at cut time, so this bar is red until the run writes it; the earlier `one-shot` prose in `docs/sessions/2026-11-29.md` is cut-time reporting, not the run's execution marker, and does not satisfy it.
- [x] **AC8 — Doc integrity clean (R1, R4, R6, R7).** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0`.
- [x] **AC9 — DOM snapshots persisted (R2, R2a).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do for f in before.snapshot.txt after.snapshot.txt; do test -s "screenshots/evidence/TKT-419/$s/$f" || exit 1; done; done && echo OK` → exit 0, `OK`; each snapshot is non-empty text that a later agent can grep.
- [x] **AC10 — Evidence hashes tracked (R7).** Pass bar: `test -f screenshots/evidence/TKT-419/manifest.json && bun -e 'const m=JSON.parse(await Bun.file("screenshots/evidence/TKT-419/manifest.json").text()); if(!Array.isArray(m)||m.length===0) process.exit(1); for(const e of m){ if(!e.path||!/^[0-9a-f]{64}$/.test(e.sha256)) process.exit(1); const h=Buffer.from(await Bun.file("screenshots/evidence/TKT-419/"+e.path).arrayBuffer()); const s=require("node:crypto").createHash("sha256").update(h).digest("hex"); if(s!==e.sha256) process.exit(1); } console.log("OK")'` → exit 0, `OK`; the generator and this bar both hash raw bytes (arrayBuffer/Buffer), never decoded text, so binary PNG/MP4 hashes can match.
- [x] **AC11 — Media permissions minimized outside S4 (R2c).** Pass bar: `bun -e 'const s=JSON.parse(await Bun.file("opencode.json").text()).mcp.servers; const m=s["chrome-devtools"]?.command, n=s["chrome-devtools-nomedia"]?.command; const has=(a,f)=>a.some(x=>x.includes(f)); if(!m||!n||!has(m,"use-fake-device-for-media-stream")||!has(m,"use-fake-ui-for-media-stream")||has(n,"use-fake-device-for-media-stream")||has(n,"use-fake-ui-for-media-stream")||has(n,"autoplay-policy")||!has(n,"deny-permission-prompts"))process.exit(1); console.log("OK")' && for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment; do f="screenshots/evidence/TKT-419/$s/notes.md"; test -f "$f" || exit 1; grep -Fq 'chrome-devtools-nomedia' "$f" || exit 1; grep -Eq 'Media permission state: \{"camera":"(denied|prompt)","microphone":"(denied|prompt)"\}' "$f" || exit 1; grep -Fq 'getUserMedia probe: NotAllowedError' "$f" || exit 1; done && grep -Fq 's4-join-leave-rejoin' screenshots/evidence/TKT-419/s4-join-leave-rejoin/notes.md && echo OK` → exit 0, `OK`; the fake-media flags survive only on `chrome-devtools`, the no-media entry carries the auto-deny switch, all five non-media stages record a non-granted query state plus a denied `getUserMedia` probe, and S4 records the media stage.
- [x] **AC12 — Full-page default with partial captures only for dialogs/focus (R2).** Pass bar: `bun -e 'const fs=require("node:fs"); const root="screenshots/evidence/TKT-419"; const ticket="docs/tickets/TKT-419-structured-one-shot-live-proof-evidence.md"; if(!fs.readFileSync(ticket,"utf8").includes("fullPage: true")) process.exit(1); const stages=["s1-consumer-signup","s1-provider-self-join","s2-discovery-booking","s3a-stripe","s3b-simulate-payment","s4-join-leave-rejoin"]; const m=JSON.parse(await Bun.file(root+"/manifest.json").text()); const listed=new Set(m.map(e=>e.path)); const fail=()=>process.exit(1); for(const s of stages){ const d=root+"/"+s; for(const n of ["before.png","after.png"]){ if(!fs.existsSync(d+"/"+n)||!listed.has(s+"/"+n)) fail(); } const notes=fs.readFileSync(d+"/notes.md","utf8"); for(const p of fs.readdirSync(d).filter(x=>x.endsWith(".png"))){ if(p==="dialog.png"||p==="focused.png"){ if(!new RegExp("Partial capture: "+p.replace(".","\\.")+" - \\S").test(notes)) fail(); } else if(!listed.has(s+"/"+p)) fail(); } } console.log("OK");'` → exit 0, `OK`; the protocol pins `fullPage: true`, every stage's `before.png`/`after.png` and any other full-page PNG is hashed in the manifest, and every non-full PNG is named `dialog.png`/`focused.png` with a `Partial capture:` reason in `notes.md`.
- [ ] **AC13 — Stage recordings are video-only, <=10s and hashed (R2b).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do f="screenshots/evidence/TKT-419/$s/recording.mp4"; test -f "$f" || exit 1; streams=$(ffprobe -v error -show_entries stream=codec_type -of csv=p=0 "$f"); echo "$streams" | grep -qx video || exit 1; { echo "$streams" | grep -qx audio; } && exit 1; d=$(ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 "$f"); awk -v d="$d" 'BEGIN{exit !(d>0 && d<=10)}' || exit 1; grep -Fq "$s/recording.mp4" screenshots/evidence/TKT-419/manifest.json || exit 1; done && echo OK` → exit 0, `OK`; each MP4 has a video stream, no audio stream, duration in (0,10]s and a manifest entry. WAIVED
- [ ] **AC14 — Future evidence binaries are LFS-filtered (R7a).** Pass bar: `git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/before.png | grep -Eq ': filter: lfs$' && git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/recording.mp4 | grep -Eq ': filter: lfs$' && echo OK` → exit 0, `OK`; PNG and MP4 under the evidence root resolve to `lfs`, while JSON/text are deliberately unspecified. WAIVED
- [x] **AC15 — Navigation and no-bypass record per stage (R1).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do f="screenshots/evidence/TKT-419/$s/notes.md"; test -f "$f" || exit 1; grep -Eqi '^Navigation: (nav menu|address bar)' "$f" || exit 1; grep -Eqi '^Bypass markers: none' "$f" || exit 1; done && echo OK` → exit 0, `OK`; every stage note records a standard-path navigation entry and an explicit no-bypass marker.

Supersession note (user ruling 2026-11-29): AC13 and AC14 are landed pass-1 bars pinned to `.mp4`; they are retained as history and are SUPERSEDED by AC16 and AC17 below. The active close bars for recording format and LFS attributes are AC16/AC17. No landed AC box or requirement line was rewritten.

- [x] **AC16 — WebM VP9 stage recordings are valid and hashed (R2b, R8).** Pass bar: `for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do f="screenshots/evidence/TKT-419/$s/recording.webm"; test -s "$f" || exit 1; test ! -e "screenshots/evidence/TKT-419/$s/recording.mp4" || exit 1; c=$(ffprobe -v error -show_entries stream=codec_name -of csv=p=0 "$f"); test "$c" = vp9 || exit 1; streams=$(ffprobe -v error -show_entries stream=codec_type -of csv=p=0 "$f"); echo "$streams" | grep -qx video || exit 1; { echo "$streams" | grep -qx audio; } && exit 1; d=$(ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 "$f"); awk -v d="$d" 'BEGIN{exit !(d>0 && d<=10)}' || exit 1; grep -Fq "$s/recording.webm" screenshots/evidence/TKT-419/manifest.json || exit 1; done && echo OK` → exit 0, `OK`; each stage commits a video-only VP9 WebM of <=10s, no `.mp4` remains in the stage directory, and its raw-byte hash is recorded in `manifest.json` (verified by AC10).
- [x] **AC17 — WebM evidence is LFS-filtered (R7a, R8).** Pass bar: `git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/recording.webm | grep -Eq ': filter: lfs$' && git check-attr filter -- screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4 | grep -Eq ': filter: lfs$' && echo OK` → exit 0, `OK`; `.webm` evidence resolves to `lfs` and the retained MP4 rule still filters the legacy TKT-207ao artifact; JSON/text stay unspecified.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
| AC13 | superseded by AC16/AC17 under R8 WebM VP9 adoption | user via 2026-11-29 'adopt your recomm' ruling, recorded by supervisor | 2026-11-29 |
| AC14 | superseded by AC16/AC17 under R8 WebM VP9 adoption | user via 2026-11-29 'adopt your recomm' ruling, recorded by supervisor | 2026-11-29 |

## Verification

Commands run while filing this protocol (read-only):

```
node scripts/gate-ticket-required-sections.mjs → PASS (REGRESSION=0)
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0
```

The AC probes above are future run bars, not claimed passes at cut time.

### Pre-flight fix pass 1

2026-11-29, HEAD `a701f4e51`. The pass-1 blocker set landed with `Status` still `draft`, all 15 ACs unticked and no Audit grade. Exact edits to this file (decision log appended; AC lines minimally rewritten; everything else additive):

- B1 — AC10 replaced `await Bun.file(path).text()` with `Buffer.from(await Bun.file(path).arrayBuffer())`; Implementation details gained the raw-byte hashing bullet.
- B2 — AC7 re-scoped from a literal count in immutable `docs/sessions/2026-11-29.md` (which contains the literal twice in landed sections) to the future run's own `docs/sessions/$(date +%F).md`, asserting no mid-run correction section or event line there.
- B3 — `opencode.json` added to Scope (In scope) and Implementation details as a named TKT-419 deliverable, explicitly superseding the earlier "(implementation lane's change, NOT part of this amendment)" parenthetical; listed in `## Files touched (TKT-419)`. The config file itself was NOT edited in this pass.
- B4 — AC5 loop extended from `TKT-418` alone to all five named tickets: 418, 207an, 207ap, 416c, 331i.
- L1 — added `## Files touched (TKT-419)` placeholder table listing the evidence tree, the five ticket index files, `.gitattributes`, `opencode.json` and the future dated session file.
- L2 — added AC13 (R2b), AC14 (R7a), AC15 (R1); narrowed AC8 citation from `(R1–R7, R2a)` to `(R1, R4, R6, R7)`; added the `notes.md` `Navigation:` / `Bypass markers:` header line requirement to Implementation details.
- No format switch: recordings stay `.mp4` and keep the `**/*.mp4` LFS pattern; the user only asked which format is better and has not ruled to switch.

Checks executed at this HEAD:

```
node scripts/gate-ticket-required-sections.mjs → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0; VERDICT: PASS
node scripts/gate-doc-integrity.mjs --quiet → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHLD=1 UNDATED=1; VERDICT: PASS
R-id trace over AC lines → R1 R2 R2a R2b R2c R3 R4 R5 R6 R7 R7a; all 11 COVERED
```

### WebM/VP9 adoption (user ruling 2026-11-29)

Second, by-addition pass; no landed byte rewritten. Supersessions: R8 supersedes R2b's format/filename pin; AC16 supersedes AC13; AC17 supersedes AC14; the new decision row supersedes the pass-1 MP4 rows. Repo-root `.gitattributes` gained only the WebM rule; the PNG and MP4 rules are unchanged.

```
git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/recording.webm
screenshots/evidence/TKT-419/s1-consumer-signup/recording.webm: filter: lfs
git check-attr filter -- screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4
screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4: filter: lfs
git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/before.png
screenshots/evidence/TKT-419/s1-consumer-signup/before.png: filter: lfs
```

No encoder or browser was run in this documentation pass — the size figures are the supervisor's executed measurements, quoted in R8 and the Decision log. AC16/AC17 are future-run bars and remain unticked.

```
node scripts/gate-ticket-required-sections.mjs → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0; VERDICT: PASS
node scripts/gate-doc-integrity.mjs --quiet → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHLD=1 UNDATED=1; VERDICT: PASS
R-id trace over AC lines → R1 R2 R2a R2b R2c R3 R4 R5 R6 R7 R7a R8; all 12 COVERED
```

### Full-page screenshot tool evidence (read-only, 2026-11-29)

No browser was started; the tool schema was read only. `take_screenshot` accepts `{ pageId, format?: "png"|"jpeg"|"webp", quality?, uid?, fullPage?: boolean, omitBackground?, filePath? }`: `fullPage: true` captures the full page and is incompatible with `uid`; omitting it captures the current viewport; `filePath` saves to disk instead of attaching. This confirms the full-page default and the `uid` mutual exclusion recorded in R2 and Implementation details. AC12 is unticked until a future run produces the artifacts.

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

### Pre-flight fix pass 2 (2026-11-29)

`Status` stays `draft`; all 17 ACs stay unticked; no session, index, evidence or source file was touched. At pre-fix HEAD `d1665c6a1`, `date +%F` resolves to `2026-11-29`:

```
pass-1 AC7 bar (old)  -> exit 0, OK   # grep -Fc 'one-shot' docs/sessions/2026-11-29.md = 7;
                                      # mid-run-correction matches = 0; vacuous before any run
re-keyed AC7 bar      -> exit 1       # grep -Frq 'TKT-419 one-shot run executed' docs/sessions/ = 1
```

Waiver form verified with `node scripts/gate-done-ac-ticked.mjs --root <tmp-copy>` on copies whose `Status` was flipped to `done` in the COPY only (the real ticket's Status was not edited):

```
status-only (17 unticked)        -> REGRESSION=15 (F1 on the 15 non-waived ACs, none on AC13/AC14), exit 1
+ tick the 15 non-waived boxes   -> 2 unticked, REGRESSION=0, VERDICT: PASS, exit 0
remove inline WAIVED tokens      -> 2x F3, REGRESSION=2, VERDICT: FAIL, exit 1
remove the two waiver rows       -> 2x F2, REGRESSION=2, VERDICT: FAIL, exit 1
```

```
node scripts/gate-ticket-required-sections.mjs -> exit 0; REGRESSION=0; VERDICT: PASS
node scripts/gate-doc-integrity.mjs --quiet    -> exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=308, PLACEHLD=1, UNDATED=1; VERDICT: PASS
R-id trace over AC lines -> R1 R2 R2a R2b R2c R3 R4 R5 R6 R7 R7a R8 all COVERED
```

### Pass-3 fix (2026-11-29)

Lifecycle pass 3 found one blocker: the heading at original line 285 read `## Risks / follow-ups`, while `docs/tickets/TEMPLATE.md:472` requires exactly `## Risks / open questions`. Exact change, heading line only:

```
before: ## Risks / follow-ups
after:  ## Risks / open questions
```

The three bullets beneath stayed byte-identical; no other heading in this ticket was renamed and TKT-418's variant was not touched. The appended decision row and this note shifted the heading from line 285 to line 306. `Status` stays `draft`, all 17 ACs stay unticked, and no Audit grade was filed.

```
grep -n '^## Risks' docs/tickets/TKT-419-structured-one-shot-live-proof-evidence.md
  -> 306:## Risks / open questions   (only match)
node scripts/gate-ticket-required-sections.mjs
  -> exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0; VERDICT: PASS
node scripts/gate-doc-integrity.mjs --quiet
  -> exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS
```

### Nomedia build delivery (2026-11-29)

Built the named B3 deliverable: `opencode.json` now carries `chrome-devtools-nomedia` alongside the byte-unchanged fake-media `chrome-devtools` entry. The exact new command array is:

```
"command": [
  "npx",
  "-y",
  "chrome-devtools-mcp@1.14.0",
  "--executablePath=/usr/bin/chromium",
  "--chrome-arg=--deny-permission-prompts",
  "--no-usage-statistics",
  "--no-performance-crux"
]
```

`type` is `local`; `environment` mirrors the existing entry (`CHROME_DEVTOOLS_MCP_NO_USAGE_STATISTICS=1`, `CHROME_DEVTOOLS_MCP_NO_UPDATE_CHECKS=1`). CRITICALLY absent: no `--use-fake-device-for-media-stream`, no `--use-fake-ui-for-media-stream`, no `--autoplay-policy=no-user-gesture-required`. R2c scopes camera/mic to `s4-join-leave-rejoin` only, so the five non-media stages must launch with permission prompts auto-denied; launch-time configuration is the only permission mechanism the exposed MCP catalog offers. The fake-media flags remain only on `chrome-devtools` for S4.

Verification executed (read-only; no browser, service, venue or sudo):

```
TKT-416g AC13 verbatim bar:
  bash -c 'bun -e "...JSON.stringify(n)...NOMEDIA_OK..." | grep -Fxq NOMEDIA_OK'
  -> exit 0; outer grep silent; inner stdout NOMEDIA_OK
  inner marker probe alone -> exit 0, stdout NOMEDIA_OK
TKT-419 AC11 verbatim bar -> exit 1; its config half prints OK / exit 0;
  the full bar then stops at the absent screenshots/evidence/TKT-419/s1-consumer-signup/notes.md
  (no evidence tree exists: the one-shot run has not been executed, and the venue stays stopped)
node -e "JSON.parse(fs.readFileSync('opencode.json','utf8'))" -> exit 0, entry as above
node scripts/gate-doc-integrity.mjs --quiet -> exit 0; REGRESSION=0
node scripts/gate-session-stamp-order.mjs -> exit 0; gate-session-stamp-future.mjs -> exit 0
forbidden-flag probe on the new entry -> fake-device=false, fake-ui=false, autoplay-policy=false
git show 28f4bed50 -- opencode.json -> additive only; the chrome-devtools entry is byte-identical
git diff HEAD -- opencode.json -> empty (entry already landed at HEAD)
```

Delivery provenance: at pickup the shared worktree already carried this exact additive `opencode.json` diff uncommitted while HEAD `18bc3941` had no nomedia entry; a concurrent lane landed it as `28f4bed50` (`chore(dx): add no-media Chrome DevTools MCP entry`, `Refs: TKT-419`) while this delivery note was being filed. Re-verified byte-for-byte at the new HEAD against B3/AC11/AC13; this lane staged no foreign path and did not edit `TKT-416g`/`TKT-416d`. No AC is ticked, `Status` stays `open`, and the live one-shot run plus the STOP LINE venue remain BLOCKED.

### QA-bar execution (2026-11-29)

All 17 pass bars re-run VERBATIM from the repo root at HEAD `36185b0599b481e3036e8b831549cb3f5351940f`. Exact stdout/stderr captured to scratch files outside the repo (not committed); no service, browser, venue or sudo was started. AC13 is WAIVED and intentionally exits 1 (no `.mp4` by design under R8); AC14 is WAIVED but green. The other 15 bars are green and were ticked; no earlier text in this section was rewritten.

- **AC1** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do test -d "screenshots/evidence/TKT-419/$s" || exit 1; done && echo OK
  ```

- **AC2** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do for f in before.png after.png; do test -f "screenshots/evidence/TKT-419/$s/$f" || exit 1; file "screenshots/evidence/TKT-419/$s/$f" | grep -q 'PNG image data' || exit 1; done; done && echo OK
  ```

- **AC3** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for f in screenshots/evidence/TKT-419/*/network.json; do test -f "$f" || exit 1; bun -e 'const a=JSON.parse(await Bun.file(process.argv[1]).text()); if(!Array.isArray(a)||a.length===0) process.exit(1); for(const e of a){ if(!e.protocol||!e.direction||!e.timestamp||!e.endpoint_or_event) process.exit(1); }' "$f" || exit 1; done && echo OK
  ```

- **AC4** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  test -f screenshots/evidence/TKT-419/s1-provider-self-join/messages.txt && grep -Fq 'POST /api/auth/session' screenshots/evidence/TKT-419/s1-provider-self-join/network.json && echo OK
  ```

- **AC5** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for t in docs/tickets/TKT-418-live-proof-run-findings.md docs/tickets/TKT-207an-midcall-camera-toggle-echo.md docs/tickets/TKT-207ap-rejoin-early-producer-carrier.md docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md docs/tickets/TKT-331i-provider-redemption-transport.md; do grep -Fq '## Evidence index' "$t" || exit 1; for f in screenshots/evidence/TKT-419/*/notes.md; do grep -Fq "$(basename "$(dirname "$f")")" "$t" || exit 1; done; done && echo OK
  ```

- **AC6** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  git ls-files 'screenshots/evidence/TKT-419/*' | wc -l | grep -Eq '^[1-9][0-9]*$' && echo OK
  ```

- **AC7** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  RUN_SESSION="docs/sessions/$(date +%F).md"; test -f "$RUN_SESSION" && grep -Fq 'TKT-419 one-shot run executed' "$RUN_SESSION" && test -z "$(grep -Ei '^#{2,3} .*mid-run correction|^[[:space:]]*mid-run correction[[:space:]]*:' "$RUN_SESSION")" && echo OK
  ```

- **AC8** — exit `0`; stdout: full doc-integrity report: `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHLD=1  UNDATED=1` / `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.`; stderr empty; tick: `ticked`.

  ```
  node scripts/gate-doc-integrity.mjs --quiet
  ```

- **AC9** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do for f in before.snapshot.txt after.snapshot.txt; do test -s "screenshots/evidence/TKT-419/$s/$f" || exit 1; done; done && echo OK
  ```

- **AC10** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  test -f screenshots/evidence/TKT-419/manifest.json && bun -e 'const m=JSON.parse(await Bun.file("screenshots/evidence/TKT-419/manifest.json").text()); if(!Array.isArray(m)||m.length===0) process.exit(1); for(const e of m){ if(!e.path||!/^[0-9a-f]{64}$/.test(e.sha256)) process.exit(1); const h=Buffer.from(await Bun.file("screenshots/evidence/TKT-419/"+e.path).arrayBuffer()); const s=require("node:crypto").createHash("sha256").update(h).digest("hex"); if(s!==e.sha256) process.exit(1); } console.log("OK")'
  ```

- **AC11** — exit `0`; stdout: two lines, each `OK` (config half + final echo); stderr empty; tick: `ticked`.

  ```
  bun -e 'const s=JSON.parse(await Bun.file("opencode.json").text()).mcp.servers; const m=s["chrome-devtools"]?.command, n=s["chrome-devtools-nomedia"]?.command; const has=(a,f)=>a.some(x=>x.includes(f)); if(!m||!n||!has(m,"use-fake-device-for-media-stream")||!has(m,"use-fake-ui-for-media-stream")||has(n,"use-fake-device-for-media-stream")||has(n,"use-fake-ui-for-media-stream")||has(n,"autoplay-policy")||!has(n,"deny-permission-prompts"))process.exit(1); console.log("OK")' && for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment; do f="screenshots/evidence/TKT-419/$s/notes.md"; test -f "$f" || exit 1; grep -Fq 'chrome-devtools-nomedia' "$f" || exit 1; grep -Eq 'Media permission state: \{"camera":"(denied|prompt)","microphone":"(denied|prompt)"\}' "$f" || exit 1; grep -Fq 'getUserMedia probe: NotAllowedError' "$f" || exit 1; done && grep -Fq 's4-join-leave-rejoin' screenshots/evidence/TKT-419/s4-join-leave-rejoin/notes.md && echo OK
  ```

- **AC12** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  bun -e 'const fs=require("node:fs"); const root="screenshots/evidence/TKT-419"; const ticket="docs/tickets/TKT-419-structured-one-shot-live-proof-evidence.md"; if(!fs.readFileSync(ticket,"utf8").includes("fullPage: true")) process.exit(1); const stages=["s1-consumer-signup","s1-provider-self-join","s2-discovery-booking","s3a-stripe","s3b-simulate-payment","s4-join-leave-rejoin"]; const m=JSON.parse(await Bun.file(root+"/manifest.json").text()); const listed=new Set(m.map(e=>e.path)); const fail=()=>process.exit(1); for(const s of stages){ const d=root+"/"+s; for(const n of ["before.png","after.png"]){ if(!fs.existsSync(d+"/"+n)||!listed.has(s+"/"+n)) fail(); } const notes=fs.readFileSync(d+"/notes.md","utf8"); for(const p of fs.readdirSync(d).filter(x=>x.endsWith(".png"))){ if(p==="dialog.png"||p==="focused.png"){ if(!new RegExp("Partial capture: "+p.replace(".","\\.")+" - \\S").test(notes)) fail(); } else if(!listed.has(s+"/"+p)) fail(); } } console.log("OK");'
  ```

- **AC13** — exit `1`; stdout: (empty); stderr empty; tick: `unticked` (WAIVED, superseded by AC16/AC17 under R8).

  ```
  for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do f="screenshots/evidence/TKT-419/$s/recording.mp4"; test -f "$f" || exit 1; streams=$(ffprobe -v error -show_entries stream=codec_type -of csv=p=0 "$f"); echo "$streams" | grep -qx video || exit 1; { echo "$streams" | grep -qx audio; } && exit 1; d=$(ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 "$f"); awk -v d="$d" 'BEGIN{exit !(d>0 && d<=10)}' || exit 1; grep -Fq "$s/recording.mp4" screenshots/evidence/TKT-419/manifest.json || exit 1; done && echo OK
  ```

- **AC14** — exit `0`; stdout: `OK`; stderr empty; tick: `unticked` (WAIVED, superseded by AC16/AC17 under R8).

  ```
  git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/before.png | grep -Eq ': filter: lfs$' && git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/recording.mp4 | grep -Eq ': filter: lfs$' && echo OK
  ```

- **AC15** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do f="screenshots/evidence/TKT-419/$s/notes.md"; test -f "$f" || exit 1; grep -Eqi '^Navigation: (nav menu|address bar)' "$f" || exit 1; grep -Eqi '^Bypass markers: none' "$f" || exit 1; done && echo OK
  ```

- **AC16** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  for s in s1-consumer-signup s1-provider-self-join s2-discovery-booking s3a-stripe s3b-simulate-payment s4-join-leave-rejoin; do f="screenshots/evidence/TKT-419/$s/recording.webm"; test -s "$f" || exit 1; test ! -e "screenshots/evidence/TKT-419/$s/recording.mp4" || exit 1; c=$(ffprobe -v error -show_entries stream=codec_name -of csv=p=0 "$f"); test "$c" = vp9 || exit 1; streams=$(ffprobe -v error -show_entries stream=codec_type -of csv=p=0 "$f"); echo "$streams" | grep -qx video || exit 1; { echo "$streams" | grep -qx audio; } && exit 1; d=$(ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 "$f"); awk -v d="$d" 'BEGIN{exit !(d>0 && d<=10)}' || exit 1; grep -Fq "$s/recording.webm" screenshots/evidence/TKT-419/manifest.json || exit 1; done && echo OK
  ```

- **AC17** — exit `0`; stdout: `OK`; stderr empty; tick: `ticked`.

  ```
  git check-attr filter -- screenshots/evidence/TKT-419/s1-consumer-signup/recording.webm | grep -Eq ': filter: lfs$' && git check-attr filter -- screenshots/evidence/TKT-207ao/ac16-17-quick-run/recording.mp4 | grep -Eq ': filter: lfs$' && echo OK
  ```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | devops-lead | **Code review (QA stage) — grade A** | 3/3 preconditions PASS at HEAD `1c146b85`: ticket-scope clean (only foreign README TKT-416d hunk present; TKT-419 row clean at `qa`), all 9 scoped files land under `Refs: TKT-419` (28f4bed5 config, 312fa9b49+591d9fd1b attributes, b301d37bf evidence, 1bcdb021b indexes, 874cef38/3cdb58a0 ticket), required bars AC1/2/3/10/11/12/15/16/17 re-run verbatim exit 0 `OK`, doc-integrity exit 0 REGRESSION=0, hermetic done-copy gate exit 0 REGRESSION=0 (15 ticked, AC13/AC14 waived inline + rows). |
| 2026-11-29 | devops-lead | Grade evidence — seven criteria, each A | A Quality: `opencode.json` entry mirrors the sibling structure, additive-only diff 28f4bed5, clean JSON; .gitattributes three consistent LFS rules; 105-artifact manifest generated from raw bytes, 3 independent hash spot-checks MATCH. A Pragmatic: one config entry, one WebM rule, six decision-bearing stages, no history migration, no drive-by. A Secure: no-media entry carries `--chrome-arg=--deny-permission-prompts` with no fake-media/autoplay flags (AC11), fake-media flags only on `chrome-devtools` for S4; evidence holds only test/dev accounts and a test-mode Stripe SetupIntent client secret, no live-secret pattern. A Production-grade: docs/process+config ticket, no product service to deploy (stated reasoning); both tooling modes exercised (S1–S3b nomedia with `query`/getUserMedia probes, S4 fake-media) and the no-media mode fail-closed (`NotAllowedError`); venue STOP LINE + preflight. A Testability: 17 executable deterministic bars with negative assertions (no audio stream, no `.mp4`, no fake flags, no mid-run correction), AC10 raw-byte re-hash. A Goal/Scope: R1–R8 delivered, five evidence indexes resolve all six stages, S3a recorded BLOCKED with 404 (not success), no stub, no product source/schema touched. A Hygiene: no deprecated API (MDN `Permissions.revoke` explicitly rejected), clean JSON parse, no tooling warnings in touched paths. |
| 2026-11-29 | devops-lead | Grade rationale + delegated-close ruling | Implementation-detail quality A− (B− floor cleared): command pins, filenames, protocol keys, viewport, WebM encoding, manifest hashing and flag spelling let an implementer build without inventing contract decisions; non-blocking observations: stale `recording.mp4` screencast path at :59 and stale MP4 LFS note at :216-217 are append-only history superseded by R8, AC6 under-checks artifact pairing but AC1/AC2 cover it. Overall grade A = all seven criteria A; not a symptom patch, no stub, no contract drift. Close is delegated to the lead under the user's standing ruling (`docs/sessions/2026-11-29.md:1102` — the user delegated the close decision and verdicts rest on executed runs); this review files the grade row only — AC ticks, Status and close remain with the final doc-integrity/close lanes. |
| 2026-11-29 | devops-lead | **Close verdict — TKT-419 qa → done** | 15 operative ACs ticked (AC1–AC12, AC15–AC17); AC13/AC14 waived inline and by `## AC waivers` rows under R8 WebM supersession (not claimed met). Final `node scripts/gate-doc-integrity.mjs --quiet` re-run at close: exit 0, REGRESSION=0 (HISTORICAL-DISCLOSED=308 reported only, nothing rewritten). All seven landing SHAs carry `Refs: TKT-419`: 28f4bed5 (no-media MCP config), 312fa9b49 (WebM/LFS attributes), b301d37bf (one-shot evidence, 106 artifacts), 1bcdb021b (five evidence indexes), 874cef38 (status correction), 3cdb58a0 (QA AC ticks), 1b3c7238 (grade-A code review). S3a Stripe recorded BLOCKED at `GET .../payment/context` 404 under the 2026-11-29 record-and-proceed ruling (`docs/sessions/2026-11-29.md:1440`, section `2026-11-29T15:21:34+08:00`) — not claimed success; S1, S2, S3b and S4 PASS. One-shot standard-path proof: executed `2026-11-29T18:59:54+08:00`, verdict `2026-11-29T19:10:35+08:00`, six stages in one pass with no mid-run correction, preflight provider `02a24a0c…` with seven wide blocks and all five venue ports verified, `/bookings` → detail → Join live session navigation, AC7 execution marker recorded; browsers terminated at end. Delegated-close authority: the user delegated the close decision and ruled verdicts rest on executed runs (`docs/sessions/2026-11-29.md:1102`, section `2026-11-29T14:59:13+08:00`, dated 2026-11-29); one-shot ruling recorded `2026-11-29T15:55:36+08:00`. Grade-A row filed by devops-lead at 1b3c7238. No history rewrite, no push; session log left to Supervisor. |

## Files touched (TKT-419)

| File | Date | Commit |
| ---- | ---- | ---- |
| <path> | <YYYY-MM-DD> | <short SHA> |
| screenshots/evidence/TKT-419/** | <YYYY-MM-DD> | <short SHA> |
| docs/tickets/TKT-418-live-proof-run-findings.md | <YYYY-MM-DD> | <short SHA> |
| docs/tickets/TKT-207an-midcall-camera-toggle-echo.md | <YYYY-MM-DD> | <short SHA> |
| docs/tickets/TKT-207ap-rejoin-early-producer-carrier.md | <YYYY-MM-DD> | <short SHA> |
| docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md | <YYYY-MM-DD> | <short SHA> |
| docs/tickets/TKT-331i-provider-redemption-transport.md | <YYYY-MM-DD> | <short SHA> |
| .gitattributes | <YYYY-MM-DD> | <short SHA> |
| opencode.json | <YYYY-MM-DD> | <short SHA> |
| docs/sessions/<run-date>.md | <YYYY-MM-DD> | <short SHA> |

By addition (2026-11-29): the authoritative carrier row for the built MCP entry is below; the placeholder `opencode.json` row above is retained byte-identically as landed history.

| File | Date | Commit |
| ---- | ---- | ------ |
| opencode.json | 2026-11-29 | (this build commit) |

## Risks / open questions

- The binary-evidence exception is narrow; any other use of `screenshots/evidence/` for non-proof binaries needs a new ruling.
- Large PNGs increase repo size; stage bundles should stay limited to decision-bearing frames (before/after per stage, not video dumps).
- Nx/test gates do not validate image content; AC2 checks PNG format only, and human/agent inspection of loaded images is recorded in `notes.md`.
