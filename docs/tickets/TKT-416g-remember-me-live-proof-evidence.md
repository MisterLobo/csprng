<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Remember-me one-shot live-proof evidence (TKT-416g, lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, dx, security
- **Status:** draft
- **Responsible agent:** supervisor (run conductor)
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); supervisor (run conductor); frontend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`
- **Depends on:** [TKT-419-structured-one-shot-live-proof-evidence.md](TKT-419-structured-one-shot-live-proof-evidence.md) — `draft` protocol ticket, cited as the evidence format only; NOT claimed accepted, and no build gate is taken from it. It defines the one-shot structured evidence protocol this child follows.
  - By-addition supersession (2026-11-29, F1b): the `chrome-devtools-nomedia` MCP entry in `opencode.json` IS a build prerequisite of this run and a named build deliverable of draft TKT-419 — the run cannot launch without it. R6 and AC10 already consume that entry, so the "no build gate is taken from it" clause in the line above is false of the tree and is superseded by this line; that clause is retained as landed history. TKT-419 stays `draft` and is NOT edited here — only its evidence format and this prerequisite are consumed.

## Goal

ONE structured one-shot live proof run, conducted by the user and recorded by an agent under the protocol cited in [TKT-419](TKT-419-structured-one-shot-live-proof-evidence.md), leaves committed evidence that the remember-me feature actually keeps a user authenticated across an access-token expiry — the exact symptom the user reported (remember me logs out within a few hours even though durable session rows exist). The stage artifacts, their hash manifest, and the evidence indexes in the tickets whose ACs the proof backs let any other agent load and verify the verdict without repeating the run. If the symptom reproduces, the run records FAIL evidence and this ticket stays open; there is no silent pass.

## Requirements

- **R1 — One-shot discipline, no mid-run corrections.** The proof is a single execution of the stage flow in Implementation details; every navigation, decision and observed message is recorded once, verbatim, as it happens. No provisioning fix, code edit, service action, retry-with-different-input or post-hoc correction is made between stage start and stage end; a blocked or corrected stage is recorded as FAIL with its exact evidence and the run stops claiming PASS. Supersedes: none.
- **R2 — Complete staged artifact set.** Every decision-bearing boundary of the stage leaves committed artifacts in the form fixed by Implementation details: before/after images, before/after DOM-derived snapshots, a protocol-tagged transcript, verbatim console and UI messages, an expected-vs-actual note and a video recording; the evidence root carries a generated manifest giving a raw-byte SHA-256 and byte size for every artifact. No decision-bearing exchange exists only in a tool response. Supersedes: none.
- **R3 — Verbatim transcript and messages.** The transcript is an array of protocol-tagged entries (HTTP request/response with method, URL, status and timing; socket frames; RPC; referenced server-log lines) each carrying protocol, direction, timestamp, endpoint_or_event and payload_or_excerpt, and it proves the expiry discriminator and exactly one refresh POST. UI banners and console lines are copied byte-for-byte, never paraphrased. Supersedes: none.
- **R4 — Committed evidence through existing LFS rules.** Artifacts and manifest are committed under the named evidence path using the repository-root PNG/WebM git-lfs attributes that already exist; no new attribute rule, no history migration, no binary outside the evidence path. The screencast intermediate stays outside the evidence tree and is discarded before commit. Supersedes: none.
- **R5 — Evidence index duty.** This ticket carries its own `## Evidence index` table; the run must also add an `## Evidence index` section to `TKT-416c-refresh-cookie-and-bff-consumer.md` and `TKT-416d-single-flight-refresh-and-signout.md`, whose ACs the continuity proof backs. Those two closed tickets are NOT edited in this cut; the index addition is an owed delivery step of the run. Supersedes: none.
- **R6 — Media permission minimization.** The remember-me stage needs no camera or mic: the browser is launched without fake-device, fake-UI or autoplay flags, with permission prompts auto-denied; the literal permission-query result and the rejected `getUserMedia` probe are recorded in the stage note. A granted probe blocks the stage. Supersedes: none.
- **R7 — Live venue STOP LINE.** The run consumes an already-running venue only: web `:3000`, gateway `:3001`, core gRPC `:50051`, NATS `:4222`, Postgres `:5432`. If any endpoint is closed, the conductor records the exact missing endpoint in the stage note and STOPS; no service is started, no port-forward is created, and the disposable scratch venue is never retargeted as a substitute. Supersedes: none.
- **R8 — Test credentials only, no numeric TTL in binding sections.** Captures may contain only test/dev credentials (user ruling: no live secrets are exposed). ADR-017c is accepted and byte-frozen; no access or refresh duration number is written into any binding section of this family, only the words ratified defaults and dev overrides, so the parent's exception-filtered no-numeric-TTL bar stays green. Supersedes: none.
- **R9 — User-run proof, agent-recorded, no fabricated evidence.** The user performs the live run; the agent captures and commits what it observes. The stage note names the run conductor, records the user's verification and states an explicit expected vs actual and verdict. Synthesized, copied-from-a-prior-run or fixture-derived artifacts are forbidden; a PASS verdict requires the user's observed confirmation of continued authentication. Supersedes: none.

## Background / context

The user reported that "remember me" still logs out within a few hours, with 13 `auth_sessions` rows present in the durable store. The family's six implementation children are closed ([TKT-416](TKT-416-remembered-session-continuity-implementation.md) and 416a–416f), including [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md), whose missing production client trigger was reopened, wired and re-closed. The BFF cookie contract is owned by [TKT-416c](TKT-416c-refresh-cookie-and-bff-consumer.md) and the expiry-only single-flight trigger by 416d; this child adds neither code nor a new contract — it supplies the recorded proof that the composed behavior holds in the live venue. The 2026-11-29 [TKT-418](TKT-418-live-proof-run-findings.md) run proved the two-peer media path in prose but left tool-transient snapshots and transcripts; [TKT-419](TKT-419-structured-one-shot-live-proof-evidence.md) (still `draft`) defines the structured one-shot protocol this child adopts, adding one new stage (`s5-remember-me-continuity`) in the same artifact format as its s1–s4 stages.

## Scope

- In scope:
  - This ticket: protocol citation, stage definition, artifact set, evidence index, requirements, ACs and the record of the user's ruling.
  - The single user-run live proof and the agent's committed artifacts under `screenshots/evidence/TKT-416g/`.
  - The owed `## Evidence index` additions to 416c and 416d, delivered by the run, not by this cut.
  - One session section in `docs/sessions/2026-11-29.md` recording this cut.
- Out of scope / non-goals:
  - All product code, config, schema, migration, ADR and service changes; no service start or venue provisioning.
  - Any edit to TKT-419 (draft, supervisor-owned), to ADR-017b/017c (accepted, byte-frozen), to the six closed sibling tickets, or to any ADR.
  - Any status flip beyond `draft`, any AC tick, any dispatch authorization, any numeric duration value.
  - Re-running the 2026-11-29 media proof or the TKT-418 findings; no `/conference` or direct-room bypass.
- Boundary with consumed interfaces: TKT-419 (draft) owns the evidence format and one-shot protocol; this child owns only the `s5-remember-me-continuity` stage and its artifacts. 416c and 416d own their ACs and contract bytes; this child adds evidence index rows to them but never rewrites their pass bars. The parent TKT-416 owns the family map; its seventh-child row and seven-child bars are a separate, parent-owned change.

## Implementation details

- Stage name: `s5-remember-me-continuity`, a new stage following the TKT-419 stage-directory format (its s1–s4 stages are the format reference, not stages re-run here). Evidence root: `screenshots/evidence/TKT-416g/`; stage directory: `screenshots/evidence/TKT-416g/s5-remember-me-continuity/`.
- Files per stage: `before.png`, `after.png`, `before.snapshot.txt`, `after.snapshot.txt`, `network.json`, `console.json`, `messages.txt`, `notes.md`, `recording.webm`; root file `screenshots/evidence/TKT-416g/manifest.json` with one `{path, sha256, size}` entry per artifact. PNGs are full-page by default (`take_screenshot({ pageId, filePath, format: "png", fullPage: true })`); snapshots are written with `take_snapshot({ pageId, filePath })`; a dialog-only or focused capture is named `dialog.png`/`focused.png` with a `Partial capture:` reason in `notes.md` and is mutually exclusive with `fullPage`.
- Recording: `screencast_start`/`screencast_stop` write a transient MP4 at `tmp/tkt416g-s5.mp4` (a gitignored project working path, never a system temp path and never inside the evidence tree); re-encode with `ffmpeg -i tmp/tkt416g-s5.mp4 -c:v libvpx-vp9 -crf 36 -b:v 0 -an screenshots/evidence/TKT-416g/s5-remember-me-continuity/recording.webm`, then delete the MP4 before commit. The committed video is video-only VP9 WebM, duration at most ten seconds, starting immediately before the decisive refresh action and stopping immediately after; verify with `ffprobe` (codec `vp9`, stream `video` only, duration in (0, 10]). The WebM's raw bytes are hashed in the manifest.
- Manifest generation: hash raw bytes (`Buffer.from(await Bun.file(path).arrayBuffer())` into `createHash("sha256")`), never decoded text; record each artifact's byte size with it. The verification bar re-hashes the same raw bytes and cross-checks `sha256sum` output.
- LFS: the repo-root `.gitattributes` already carries `screenshots/evidence/**/*.png` and `screenshots/evidence/**/*.webm` rules (`filter=lfs diff=lfs merge=lfs -text`); reuse them, add no rule and migrate no history. JSON/text files stay ordinary tracked files.
- Exact flow (executed once by the user, in order, with no mid-run correction):
  1. Verify the venue STOP LINE endpoints first; if any is closed, write the exact missing endpoint into `notes.md` and stop — never start a service or retarget the scratch venue.
  2. Navigate through the nav menu or address bar to sign in WITH the "Remember me" checkbox checked; record `Navigation: nav menu` or `Navigation: address bar` and `Bypass markers: none` at the top of `notes.md`.
  3. Capture the BFF session exchange in `network.json` (`POST /api/auth/session` success), and capture via the BFF/DevTools that the refresh cookie is present and HttpOnly; put both observations verbatim in `messages.txt`/`notes.md`.
  4. Capture `before.png` + `before.snapshot.txt` on the authenticated dashboard, recording the literal authenticated-state marker used by the snapshot bar.
  5. Wait past the access-token expiry using the short dev override of the ratified default (a dev-only configuration value, never a literal in this ticket), without changing any product behavior; record the policy line `TTL policy: ratified defaults / dev overrides; no numeric TTL in captures` in `notes.md`.
  6. Trigger a protected request from the dashboard through the UI; in `network.json` prove the tagged sequence: `POST /api/auth/session` (or the protected hop) returns 401 carrying `code: 'access_token_expired'`, exactly one `POST /api/auth/refresh` follows, and the session rehydrates with the protected request succeeding afterward. Start and stop the WebM recording around this decisive window.
  7. Capture `after.png` + `after.snapshot.txt` showing the same authenticated marker and no logout/sign-in screen; write `messages.txt`/`console.json` verbatim and `notes.md` with `Expected:`, `Actual:`, `Verdict: PASS|FAIL`, `User verified: yes|no`, `Run command:`, `STOP LINE: checked, no endpoint closed`, `Credentials: test/dev only`, the media permission state and the `getUserMedia` probe result.
  8. Generate `manifest.json` from the actual bytes, commit artifacts + manifest by explicit pathspec, and add an `## Evidence index` row to this ticket plus `## Evidence index` sections to 416c and 416d in the run's delivery change. If step 7's verdict is FAIL (the user is still logged out), keep this ticket open with the FAIL evidence; do not tick any box and do not rewrite the artifact to force PASS.
- No-media browser: launch Chromium through the `chrome-devtools-nomedia` MCP entry run-controlled by the user (same binary, no fake-media flags, `--chrome-arg=--deny-permission-prompts`); record the exact `Run command:` line in `notes.md`. At stage start record `navigator.permissions.query({name:'camera'|'microphone'})` verbatim and the rejected `getUserMedia` probe (`NotAllowedError`); a `GRANTED-UNEXPECTED` result blocks the stage.
- Evidence index rows use `| Stage | Artifacts | ACs supported |`, with relative paths from repo root; the index in this ticket is filled at cut, the indexes in 416c/416d at run time.
- Build prerequisite entry shape (F1c, by addition): draft TKT-419's implementation lane adds the `chrome-devtools-nomedia` MCP entry in `opencode.json` using the SAME `chrome-devtools-mcp@1.14.0` binary as the existing `chrome-devtools` entry, with `--executablePath=/usr/bin/chromium`, `--no-usage-statistics`, `--no-performance-crux` and `--chrome-arg=--deny-permission-prompts`, and WITHOUT any fake-media or autoplay flag (no `use-fake-device-for-media-stream`, no `use-fake-ui-for-media-stream`, no `autoplay-policy`) — per TKT-419 R2c. This child does not edit `opencode.json`; AC13 checks that exact effective shape, so a `Run command:` prose string alone cannot satisfy it.
- One-shot execution marker (F2, by addition): at the end of the run the conductor writes the literal `TKT-416g one-shot run executed` into that day's session file `docs/sessions/$(date +%F).md`; no `mid-run correction` heading or event line may appear in that same file. This mirrors TKT-419 AC7's re-keyed future-run marker (its pass-1 generic `one-shot` literal was vacuously green in landed session prose). AC14 checks the literal; it is absent from every session file at cut and stays RED until the run writes it.

## Prerequisites

- Live venue already running (asserted, never provisioned here): web `:3000`, gateway `:3001`, core gRPC `:50051`, NATS `:4222`, Postgres `:5432`. STOP LINE: if a port is closed, record the exact endpoint and stop; never start a service or retarget the scratch venue.
- The user is available to conduct the one-shot run and verify the observed behavior; an agent records and commits only what is observed.
- Test/dev credentials only; no live secret is captured (user ruling).
- BUILD PREREQUISITE (F1a, by addition): draft TKT-419 must deliver the `chrome-devtools-nomedia` MCP entry in `opencode.json` in the exact shape pinned in Implementation details; this run cannot launch without it. TKT-419 remains `draft` and is not edited by this ticket — this child only consumes its named build deliverable, and AC13 bars the launch on its absence.

## Plan

1. Pre-flight this ticket with two read-only lanes (every AC pass bar executed, fix → re-review, max 10 passes) before any run; no dev lane is dispatched by this cut.
2. The user verifies the venue endpoints and conducts the single one-shot stage flow; the agent records artifacts, generates the manifest and commits by explicit pathspec, adding the evidence indexes to 416c/416d in that same run-delivery change.
3. QA gate (owner: testing + QA agents + team lead): re-run every AC bar verbatim, including hash re-verification and the FAIL-if-reproduced verdict, and file the code-review grade in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked only on a recorded PASS verdict, all commits landed with `Refs: TKT-416g`, and the parent's seven-child bars re-run at one HEAD; record the close verdict + SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent records every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut a seventh lettered child TKT-416g for recorded evidence instead of reopening a closed child or cutting a standalone ticket | The user explicitly ruled "add a subticket for recorded evidence" and chose the lettered-family-child option; the proof spans the 416c cookie half and the 416d trigger half, so no single closed child owns it, and a standalone ticket would sit outside the parent's composed proof | Reopen 416c or 416d — rejected, both are closed with grade-A audits and ruled contracts; standalone ticket — rejected by the user's choice and it would break family cohesion; fold into TKT-419 — rejected, that ticket owns the protocol, not this family's evidence |
| 2026-11-29 | Cut at `draft` with all ACs unticked and no dispatch | Draft pre-flight is a gate that has not run; the user ruled DOC-ONLY for this cut and the live run remains owed | Cut at `open`/`in-progress` — rejected, it would imply pre-flight ACCEPT and a dispatched lane; tick ACs at cut — rejected, no evidence exists yet |
| 2026-11-29 | Follow TKT-419's protocol exactly and add one new stage `s5-remember-me-continuity` in the same artifact format | The user ruled the recorded evidence must be one structured one-shot run; TKT-419 defines that format, and reusing its stage shape avoids inventing a second evidence convention. TKT-419 is cited as a `draft` protocol, NOT claimed accepted | Invent a bespoke evidence layout — rejected, it would not be loadable by agents following 419; re-run 419's s1–s4 stages — rejected, this proof is about token continuity, not the media path; claim 419 is accepted — rejected, its status is `draft` |
| 2026-11-29 | One-shot flow with no mid-run corrections; FAIL evidence and an open ticket if the logout reproduces | The user's symptom is exactly a logout within a few hours; a run that quietly retries or "fixes" its way to PASS would prove nothing. One-shot discipline is TKT-419 R1 | Incremental retry with a different input — rejected by the one-shot ruling; record PASS on a symptom reproduction — rejected, it would be fabricated evidence; silently skip the expiry wait — rejected, it is the decisive boundary |
| 2026-11-29 | Commit PNG + text artifacts plus a generated raw-byte hash manifest and a video-only VP9 WebM recording | Committed artifacts let another agent inspect the proof without repeating the run; raw-byte hashing is the only way a binary SHA can match; the WebM/VP9 rule is TKT-419's adopted recording format | Local uncommitted evidence — rejected by the user's committed-evidence ruling; manifest from decoded text — rejected, it can never match a binary SHA; native MP4 recording — rejected, superseded by the adopted WebM rule |
| 2026-11-29 | Reuse the existing repo-root PNG/WebM LFS attributes; add no rule and migrate no history | `.gitattributes` already carries both filters, so the committed binary evidence lands as pointers without weakening history; a new rule or migration would be an out-of-scope, history-touching change | Add a new attribute rule — rejected, unnecessary and out of scope; `git lfs migrate import` — rejected, it rewrites committed history; commit the transient MP4 — rejected, only WebM is the stage artifact |
| 2026-11-29 | This ticket carries its own evidence index; the run owes index sections in 416c and 416d, which stay byte-identical in this cut | The proof backs the closed children's ACs, so their indexes must point at it; the user ruled DOC-ONLY now, so the closed tickets are not edited here | Edit 416c/416d now — rejected by the DOC-ONLY ruling and their closed status; omit the index entirely — rejected, it would leave the proof unfindable; rely on TKT-419's five-ticket AC5 — rejected, this child extends that set and TKT-419 is not edited here |
| 2026-11-29 | No camera/mic for this stage: no fake-media flags, auto-denied permissions, literal probe results in `notes.md` | The stage proves token continuity, not media; R2c of TKT-419 requires least privilege and stage-scoped grants, and a false camera signal must not contaminate the proof | Reuse the global fake-media browser entry — rejected, it keeps camera/mic grants global; skip the permission probe — rejected, R2c requires the literal observed state; grant then revoke mid-run — rejected, that is a mid-run correction |
| 2026-11-29 | Assert the live venue endpoints and STOP on the first closed port; never start a service or retarget the scratch venue | Venue discipline forbids improvised access; a scratch venue would not prove the user's live symptom, and starting services is a forbidden action without an explicit user instruction | Start Tilt/port-forward — rejected, forbidden and out of scope; retarget port 15432 — rejected, it is the disposable scratch venue, not the live venue; assume the ports are open — rejected, venue is asserted, never assumed |
| 2026-11-29 | Test/dev credentials only; no numeric duration in binding sections | The user ruled no live secrets are exposed in captures; ADR-017c is accepted and byte-frozen and the parent's exception-filtered AC8 must stay green, so binding prose uses "ratified defaults / dev overrides" with no figure | Put a numeric TTL in the stage note to describe the wait — rejected, it would turn the parent's filtered bar red; edit ADR-017c — rejected, accepted and architect-owned; capture live credentials — rejected by the user's ruling |
| 2026-11-29 | The user runs the proof; the agent records and commits only observations, and a PASS requires the user's verification | Evidence must not be fabricated by an agent; an observed, user-verified verdict is the only honest close bar for a symptom the user reported | Agent simulates the run with fixtures — rejected, no live verdict; copy a prior run's artifacts — rejected, fabrication; close on an unverified PASS — rejected, R9 forbids it |
| 2026-11-29 | Priority P1 with tags `frontend, dx, security` | The symptom is a live auth-perimeter failure on a browser login path; P1 orders it near the other family evidence work without waiving any gate. Three tags stay within the taxonomy cap | P0 — rejected, no new production defect is dispatched here; more than three tags — rejected, the README taxonomy cap is three |
| 2026-11-29 | By-addition fix F1 through F4: declare the `opencode.json` nomedia entry a build prerequisite of draft TKT-419, pin its exact shape, add AC13 and AC14, and strengthen the index, commit and LFS bars additively | The unprimed technical pre-flight returned HOLD C+ (below the B minus floor): line 13 claimed TKT-419 contributed no build gate while R6 and AC10 already depend on `chrome-devtools-nomedia`, and AC10 only greps a recorded `Run command:` string so prose alone could pass with no real MCP entry; R1 had no AC carrier; AC8's whole-file greps could be satisfied by prose; AC1 checked working-tree existence, not committed state. Original bytes stay landed and the new truth is recorded by addition, so no decision or AC line is rewritten | Edit line 13 in place — rejected, landed bytes are append-only; edit TKT-419 — rejected, draft and supervisor-owned, explicitly out of scope; weaken the nomedia prerequisite — rejected, the run cannot launch without the entry; leave R1 unbarred — rejected, no close bar; rewrite original ACs — rejected, append-only; cut a new ticket — rejected, one coherent fix set with internal AC dependencies |
| 2026-11-29 | Re-key R1 with AC14 and the literal `TKT-416g one-shot run executed`, mirroring TKT-419 AC7 | TKT-419 pass 2 re-keyed its one-shot bar from a generic `one-shot` literal (vacuously green in already-landed session prose) to a future-run execution marker plus a no-mid-run-correction probe; this child's R1 had no AC carrier, so the same shape is adopted by addition. The marker is absent from every session file at cut, so AC14 is red until the run writes it | Rely on generic `one-shot` prose — rejected, vacuous green; leave R1 unbarred — rejected, an uncloseable discipline claim; rewrite AC6 or other landed bytes — rejected, append-only; edit TKT-419 AC7 — rejected, another ticket's landed bytes |
| 2026-11-29 | Record the foreign sweep in commit `986428396` (`Refs: TKT-416g`) by addition, with no history rewrite | That commit's session append included the supervisor's TKT-420 section (stamp `2026-11-29T17:57:29+08:00`) with its content intact; its footer attributes the whole file to TKT-416g, so the code-review footer precondition cannot read that section as TKT-420-owned. This is an owner and Supervisor action recorded here as a fact: amending, rebasing or reverting a commit that is not HEAD-and-yours is forbidden, and the by-addition record leaves the landed bytes untouched | Amend or rebase `986428396` — rejected, history rewrite on a commit that is not ours; `git revert` — rejected, it would delete landed work; rewrite the session section — rejected, not this ticket's scope and immutable; push — forbidden; leave the misattribution unrecorded — rejected, the footer is the attribution record |

## Acceptance criteria

- [ ] **AC1 — Stage artifacts all exist with nonzero bytes (R2).** Pass bar: `bash -c 'd=screenshots/evidence/TKT-416g/s5-remember-me-continuity; for f in before.png after.png before.snapshot.txt after.snapshot.txt network.json console.json messages.txt notes.md recording.webm; do test -s "$d/$f" || exit 1; done && echo OK'` → exit 0, `OK`.
- [ ] **AC2 — Stage PNGs are loadable images (R2).** Pass bar: `bash -c 'd=screenshots/evidence/TKT-416g/s5-remember-me-continuity; for f in before.png after.png; do test -s "$d/$f" || exit 1; file "$d/$f" | grep -q "PNG image data" || exit 1; done && echo OK'` → exit 0, `OK`.
- [ ] **AC3 — Snapshots carry the expected authenticated UI markers (R2).** Pass bar: `bash -c 'd=screenshots/evidence/TKT-416g/s5-remember-me-continuity; test -s "$d/before.snapshot.txt" || exit 1; test -s "$d/after.snapshot.txt" || exit 1; grep -Fqi "dashboard" "$d/before.snapshot.txt" || exit 1; m=$(grep -F "Authenticated marker:" "$d/notes.md" | head -1 | cut -d: -f2- | awk "{\$1=\$1;print}"); test -n "$m" || exit 1; grep -Fq "$m" "$d/after.snapshot.txt" || exit 1; ! grep -Fqi "Sign in" "$d/after.snapshot.txt" || exit 1; echo MARKERS_OK'` → exit 0, `MARKERS_OK`; the marker literal is recorded in `notes.md` by the run, not invented at cut.
- [ ] **AC4 — Tagged transcript proves expiry code and exactly one refresh POST (R3).** Pass bar: `bash -c 'f=screenshots/evidence/TKT-416g/s5-remember-me-continuity/network.json; test -s "$f" || exit 1; bun -e "const a=JSON.parse(require(\"node:fs\").readFileSync(process.argv[1],\"utf8\")); if(!Array.isArray(a)||a.length===0) process.exit(1); for(const e of a){if(!e.protocol||!e.direction||!e.timestamp||!e.endpoint_or_event) process.exit(1);} const j=JSON.stringify(a); if(!j.includes(\"access_token_expired\")) process.exit(1); if((j.match(/\\/api\\/auth\\/refresh/g)||[]).length!==1) process.exit(1); console.log(\"TRANSCRIPT_OK\")" "$f" | grep -Fxq TRANSCRIPT_OK'` → exit 0; every entry is tagged and exactly one refresh exchange appears.
- [ ] **AC5 — Console and UI messages are verbatim (R3).** Pass bar: `bash -c 'd=screenshots/evidence/TKT-416g/s5-remember-me-continuity; test -s "$d/console.json" || exit 1; test -s "$d/messages.txt" || exit 1; bun -e "JSON.parse(require(\"node:fs\").readFileSync(process.argv[1],\"utf8\"))" "$d/console.json" || exit 1; u=$(grep -F "Verbatim UI message:" "$d/notes.md" | head -1 | cut -d: -f2- | awk "{\$1=\$1;print}"); c=$(grep -F "Verbatim console line:" "$d/notes.md" | head -1 | cut -d: -f2- | awk "{\$1=\$1;print}"); test -n "$u" || exit 1; test -n "$c" || exit 1; grep -Fq -- "$u" "$d/messages.txt" || exit 1; grep -Fq -- "$c" "$d/console.json" || exit 1; echo VERBATIM_OK'` → exit 0, `VERBATIM_OK`.
- [ ] **AC6 — Expected-vs-actual, user verification and PASS verdict recorded (R1, R9).** Pass bar: `bash -c 'f=screenshots/evidence/TKT-416g/s5-remember-me-continuity/notes.md; test -s "$f" || exit 1; grep -Eq "^Expected:" "$f" || exit 1; grep -Eq "^Actual:" "$f" || exit 1; grep -Fq "Run conductor: user" "$f" || exit 1; grep -Fq "User verified: yes" "$f" || exit 1; grep -Fq "Verdict: PASS" "$f" || exit 1; ! grep -Fq "Verdict: FAIL" "$f" || exit 1; echo VERDICT_PASS'` → exit 0, `VERDICT_PASS`; a reproduced logout leaves `Verdict: FAIL` and this bar RED.
- [ ] **AC7 — Manifest hashes and byte sizes match actual bytes (R4).** Pass bar: `bash -c 'root=screenshots/evidence/TKT-416g; test -s "$root/manifest.json" || exit 1; bun -e "const fs=require(\"node:fs\"),c=require(\"node:crypto\"); const r=\"screenshots/evidence/TKT-416g\"; const m=JSON.parse(fs.readFileSync(r+\"/manifest.json\",\"utf8\")); if(!Array.isArray(m)||m.length===0) process.exit(1); for(const e of m){const b=fs.readFileSync(r+\"/\"+e.path); if(c.createHash(\"sha256\").update(b).digest(\"hex\")!==e.sha256||b.length!==e.size) process.exit(1);} console.log(\"OK\")" | grep -Fxq OK && for f in before.png after.png recording.webm; do h=$(sha256sum "$root/s5-remember-me-continuity/$f" | cut -d" " -f1); grep -Fq "$h" "$root/manifest.json" || exit 1; done && echo MANIFEST_OK'` → exit 0, `MANIFEST_OK`.
- [ ] **AC8 — Evidence index present in this ticket and in 416c and 416d (R5).** Pass bar: `bash -c 'for t in docs/tickets/TKT-416g-remember-me-live-proof-evidence.md docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md docs/tickets/TKT-416d-single-flight-refresh-and-signout.md; do grep -Fq "## Evidence index" "$t" || exit 1; grep -Fq "s5-remember-me-continuity" "$t" || exit 1; done && echo INDEX_OK'` → exit 0, `INDEX_OK`; the two closed children are owed by the run and are untouched at cut.
- [ ] **AC9 — No numeric TTL in binding sections; test/dev credentials only (R8).** Pass bar: `bash -c 'for f in docs/tickets/TKT-416*.md; do awk "/^## (Scope|Requirements|Implementation details|Acceptance criteria|Risks)/{v=1;next} /^## /{v=0} v" "$f"; done | grep -niE "[0-9]+[[:space:]]*(minute|hour|min|sec|h|m)\b" | grep -viE "DefaultAccessTTL|DefaultRefreshTTL|CSPRNG_ACCESS_TOKEN_TTL|CSPRNG_REFRESH_TOKEN_TTL|dev.sh|apps/core/.env|explicit exceptions" && exit 1; f=screenshots/evidence/TKT-416g/s5-remember-me-continuity/notes.md; test -s "$f" || exit 1; grep -Fq "TTL policy: ratified defaults / dev overrides" "$f" || exit 1; grep -Fq "Credentials: test/dev only" "$f" || exit 1; echo NO_NUMERIC_TTL'` → exit 0, `NO_NUMERIC_TTL`; the filter is the parent AC8 operative filter, so lawful ADR-ratified lines stay green while a stray figure fails closed.
- [ ] **AC10 — No fake-media flags in the recorded run command; permissions auto-denied (R6).** Pass bar: `bash -c 'f=screenshots/evidence/TKT-416g/s5-remember-me-continuity/notes.md; test -s "$f" || exit 1; cmd=$(grep -F "Run command:" "$f" | head -1); test -n "$cmd" || exit 1; ! echo "$cmd" | grep -Eq "use-fake-device-for-media-stream|use-fake-ui-for-media-stream|autoplay-policy" || exit 1; echo "$cmd" | grep -Fq "chrome-devtools-nomedia" || exit 1; grep -Fq "Media permission state:" "$f" || exit 1; grep -Fq "getUserMedia probe: NotAllowedError" "$f" || exit 1; ! grep -Fq "getUserMedia probe: GRANTED-UNEXPECTED" "$f" || exit 1; echo NO_MEDIA_FLAGS'` → exit 0, `NO_MEDIA_FLAGS`.
- [ ] **AC11 — STOP-LINE compliance; no service-start command in the evidence (R7).** Pass bar: `bash -c 'd=screenshots/evidence/TKT-416g; test -s "$d/s5-remember-me-continuity/notes.md" || exit 1; grep -Fq "STOP LINE: checked, no endpoint closed" "$d/s5-remember-me-continuity/notes.md" || exit 1; ! grep -RqiE "tilt up|kubectl (apply|create|port-forward)|docker (run|start)|systemctl (start|restart)|service start" "$d" || exit 1; echo STOP_LINE_OK'` → exit 0, `STOP_LINE_OK`; a run that stopped on a closed endpoint records it and leaves this bar RED.
- [ ] **AC12 — WebM is video-only VP9, at most ten seconds and LFS-filtered (R4).** Pass bar: `bash -c 'f=screenshots/evidence/TKT-416g/s5-remember-me-continuity/recording.webm; test -s "$f" || exit 1; test ! -e screenshots/evidence/TKT-416g/s5-remember-me-continuity/recording.mp4 || exit 1; c=$(ffprobe -v error -show_entries stream=codec_name -of csv=p=0 "$f"); test "$c" = vp9 || exit 1; streams=$(ffprobe -v error -show_entries stream=codec_type -of csv=p=0 "$f"); echo "$streams" | grep -qx video || exit 1; { echo "$streams" | grep -qx audio; } && exit 1; dur=$(ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 "$f"); awk -v dur="$dur" "BEGIN{exit !(dur>0 && dur<=10)}" || exit 1; git check-attr filter -- "$f" | grep -Eq ": filter: lfs$" && echo WEBM_OK'` → exit 0, `WEBM_OK`.
- [ ] **AC13 — No-media MCP entry exists with the exact TKT-419 R2c shape (F1, R6).** Pass bar: `bash -c 'bun -e "const s=JSON.parse(require(\"node:fs\").readFileSync(\"opencode.json\",\"utf8\")).mcp.servers; const n=s[\"chrome-devtools-nomedia\"]; if(!n) process.exit(1); const a=JSON.stringify(n); if(!a.includes(\"deny-permission-prompts\")||a.includes(\"use-fake-device-for-media-stream\")||a.includes(\"use-fake-ui-for-media-stream\")||a.includes(\"autoplay-policy\")) process.exit(1); console.log(\"NOMEDIA_OK\")" | grep -Fxq NOMEDIA_OK'` → exit 0 with inner marker `NOMEDIA_OK` (the outer `grep -Fxq` is silent); RED at draft with exit 1 because the entry does not exist in `opencode.json`. This is the build prerequisite owned by draft TKT-419; this ticket does not edit `opencode.json`.
- [ ] **AC14 — One-shot execution marker recorded, no mid-run correction (F2, R1).** Pass bar: `bash -c 'RUN_SESSION="docs/sessions/$(date +%F).md"; test -f "$RUN_SESSION" && grep -Fq "TKT-416g one-shot run executed" "$RUN_SESSION" && test -z "$(grep -Ei "^#{2,3} .*mid-run correction|^[[:space:]]*mid-run correction[[:space:]]*:" "$RUN_SESSION")" && echo ONE_SHOT_OK'` → exit 0, `ONE_SHOT_OK`; RED at draft with exit 1 because the literal `TKT-416g one-shot run executed` is absent from every session file. Mirrors TKT-419 AC7's re-keyed marker.

### Additive close bars (F3–F4, by addition)

These bars strengthen AC8 and AC1/AC12 without rewriting any original AC byte; they are mandatory at QA close alongside the 14 AC bars above.

- F3 — Evidence index must be a real section, not prose (strengthens AC8). Bar: `bash -c 'for t in docs/tickets/TKT-416g-remember-me-live-proof-evidence.md docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md docs/tickets/TKT-416d-single-flight-refresh-and-signout.md; do awk "/^## Evidence index/{v=1;next} /^## /{v=0} v" "$t" | grep -Fq "s5-remember-me-continuity" || exit 1; done && d=screenshots/evidence/TKT-416g/s5-remember-me-continuity && for f in before.png after.png before.snapshot.txt after.snapshot.txt network.json console.json messages.txt notes.md recording.webm; do test -s "$d/$f" || exit 1; done && echo INDEX_SCOPE_OK'` → exit 0, `INDEX_SCOPE_OK`.
- F4a — Artifacts and manifest are committed, not merely present in the worktree (strengthens AC1). Bar: `bash -c 'd=screenshots/evidence/TKT-416g/s5-remember-me-continuity; for f in before.png after.png before.snapshot.txt after.snapshot.txt network.json console.json messages.txt notes.md recording.webm; do git ls-files --error-unmatch "$d/$f" >/dev/null 2>&1 || exit 1; done && git ls-files --error-unmatch screenshots/evidence/TKT-416g/manifest.json >/dev/null 2>&1 || exit 1; echo COMMITTED_OK'` → exit 0, `COMMITTED_OK`.
- F4b — PNG artifacts resolve to the existing LFS filter (strengthens AC12). Bar: `bash -c 'for f in before.png after.png; do git check-attr filter -- "screenshots/evidence/TKT-416g/s5-remember-me-continuity/$f" | grep -Eq ": filter: lfs$" || exit 1; done && echo PNG_LFS_OK'` → exit 0, `PNG_LFS_OK`; uses the existing `.gitattributes` rules with no edit to that file.

## Evidence index

| Stage | Artifacts | ACs supported |
| ----- | --------- | ------------- |
| s5-remember-me-continuity | `screenshots/evidence/TKT-416g/s5-remember-me-continuity/before.png`, `after.png`, `before.snapshot.txt`, `after.snapshot.txt`, `network.json`, `console.json`, `messages.txt`, `notes.md`, `recording.webm`; root `screenshots/evidence/TKT-416g/manifest.json` | AC1–AC12 |

## Verification

Draft exits executed 2026-11-29 before the first commit — every bar is RED because no evidence artifact exists yet (stdout empty unless noted):

```
AC1  exit 1 (stdout empty)   AC2  exit 1 (stdout empty)
AC3  exit 1 (stdout empty)   AC4  exit 1 (stdout empty)
AC5  exit 1 (stdout empty)   AC6  exit 1 (stdout empty)
AC7  exit 1 (stdout empty)   AC8  exit 1 (stdout empty)
AC9  exit 1 (stdout empty)   AC10 exit 1 (stdout empty)
AC11 exit 1 (stdout empty)   AC12 exit 1 (stdout empty)
```

Gates executed at cut:

```
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0
node scripts/gate-ticket-uniqueness.mjs     → exit 0 (lettered child shares the 416 numeric ID)
node scripts/gate-ticket-required-sections.mjs → exit 0, REGRESSION=0
node scripts/gate-session-stamp-order.mjs   → exit 0
node scripts/gate-session-stamp-future.mjs  → exit 0
node scripts/gate-ticket-index-order.mjs    → exit 0
```

All 12 AC bars are future-run bars, not claimed passes at cut. No box is ticked and no run has been performed.

### By-addition pre-flight fix evidence (2026-11-29)

The sentence above is retained as landed cut-time history. After the by-addition fix set there are 14 AC bars; all were executed verbatim at draft HEAD and every one is RED for the legitimate future-run reason (no evidence artifacts, no marker, no `chrome-devtools-nomedia` entry):

```
AC1  exit 1   AC2  exit 1   AC3  exit 1   AC4  exit 1   AC5  exit 1   AC6  exit 1   AC7  exit 1
AC8  exit 1   AC9  exit 1   AC10 exit 1   AC11 exit 1   AC12 exit 1
AC13 exit 1 (no chrome-devtools-nomedia entry in opencode.json)
AC14 exit 1 (TKT-416g one-shot run executed absent from every session file)
```

Mandatory additive close bars (F3–F4), also RED at draft: `INDEX_SCOPE_OK` exit 1, `COMMITTED_OK` exit 1, `PNG_LFS_OK` exit 0 (attributes already exist; the artifacts are still absent from the other two bars).

Gates re-run at the fixed content:

```
node scripts/gate-doc-integrity.mjs --quiet       -> exit 0, REGRESSION=0
node scripts/gate-ticket-uniqueness.mjs           -> exit 0
node scripts/gate-ticket-required-sections.mjs    -> exit 0, REGRESSION=0
node scripts/gate-session-stamp-order.mjs         -> exit 0
node scripts/gate-session-stamp-future.mjs        -> exit 0
node scripts/gate-ticket-index-order.mjs          -> exit 0
```

`Status` stays `draft`, zero AC boxes ticked, no evidence line added, TKT-419, the ADRs, the session file, `opencode.json` and `.gitattributes` byte-unchanged.

## Audit

Evidence ticket at `draft`; no code review or close verdict filed yet. The owning lane will file an `## Audit` row with the QA-stage grade and commit SHAs at close (the code-review precondition requires this ticket's own `Refs: TKT-416g` footer on every in-scope file).

## Files touched (TKT-416g)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416g-remember-me-live-proof-evidence.md | 2026-11-29 | <short SHA at cut> |
| docs/tickets/README.md (TKT-416g row) | 2026-11-29 | <short SHA at cut> |
| docs/sessions/2026-11-29.md (cut section) | 2026-11-29 | <short SHA at cut> |
| screenshots/evidence/TKT-416g/** (run-delivery) | 2026-11-29 | <short SHA at run delivery> |
| docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md (run-delivery index) | 2026-11-29 | <short SHA at run delivery> |
| docs/tickets/TKT-416d-single-flight-refresh-and-signout.md (run-delivery index) | 2026-11-29 | <short SHA at run delivery> |

## Risks / open questions

- The user's reported symptom is the proof target: "remember me" logs out within a few hours with 13 `auth_sessions` rows present. TKT-416d's missing production client trigger is now wired and closed, so this run tests the composed behavior after that fix; if the logout still reproduces, the run records FAIL and this ticket stays open.
- TKT-419 is cited as the evidence protocol but is `draft`, not accepted; this child does not claim ADR-level or protocol-level ratification, and TKT-419 is not edited here. AC5 of 419 names five tickets including 416c; this child extends that set with 416g/416d, without editing 419.
- These ACs are evidence bars, not code bars: no product code, ADR or service configuration is delivered by this ticket, and a green bar means the committed artifacts exist and match the observed verdict, never that a code change was reviewed here.
- Venue availability is outside this ticket's control: a closed port stops the run with the exact endpoint recorded; no agent may start a service or retarget the scratch venue.
- No live secret may be captured; the user ruled test/dev credentials only. A future evidence-retention ruling could narrow the committed-binary exception, which is owned by TKT-419.
