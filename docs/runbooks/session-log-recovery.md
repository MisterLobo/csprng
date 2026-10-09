# Runbook: Session-Log Recovery (`recover-session-log.sh`)

**Linked ticket:** TKT-252
**Script:** `scripts/recover-session-log.sh`

> **BREAK-GLASS ONLY.** This skill is NOT routine. Steady state is lettered
> session families (one lane, one file — no fused hunks, no freeze, no
> operator). Freezes do not scale: every freeze stops every lane appending to
> that daily file. If lanes can still append normally — fused hunks or not —
> do NOT reach for this runbook; commit per-lane with `git add -p` and move on.
> TKT-252 records why letters-over-fragments is the steady state and this
> procedure is the exception.

**Runtime choice (recorded with reasoning):** bash, not Node. Break-glass must
run with only coreutils + git + the Node already needed for the cited gates —
no `npm install`, no dependency tree. Hashing is `sha256sum`, section
splitting is `awk`, quiesce is `sleep`. Precedent is split by kind:
repo gates are `.mjs`, runbook-adjacent helpers are `.sh`
(`scripts/gate-pristine.sh`, `scripts/check-ports.sh`).

## Evidence base (no bare assertions)

- `docs/sessions/2026-10-06.md:892` — commit `e909d2d1` absorbed
  backend-lead's uncommitted round-3 block (533 insertions = security's 377 +
  backend-lead's 155) into one commit.
- `docs/sessions/2026-10-06.md:915` — commits `71f0ea8d` / `21339f36` swept
  the architect's uncommitted section into `HEAD`; same shape as `e909d2d1`.
- `docs/sessions/2026-10-06.md:1270` — three lanes appended to one
  append-only log and none could commit it alone; the lane explicitly demands
  "a coordination mechanism (one commit owner, or per-lane fragment files
  merged at end of day)".
- `docs/sessions/2026-10-06.md:1782` — lint-staged's `prettier --write`
  re-staged a partially-staged file and landed the Supervisor's 8-line
  section above the author's, breaking stamp order; the gate caught it.
- `docs/sessions/2026-10-06.md:1814` — a staged set swept whole into another
  lane's commit via no-pathspec `git commit`; repaired by index patch + amend
  of own HEAD.
- `docs/sessions/2026-10-06.md:1892` — one decision-log table hunk carried
  the Supervisor's uncommitted rows into another lane's commit; `git add -p`
  cannot split a table without rewriting it, which append-only forbids.
- `docs/sessions/2026-10-09.md` — 41 added `## ` headings uncommitted in one
  daily file at authoring time (`git diff -U0 -- <file> | grep -c "^+## "`),
  54 headings total: the fused-hunk state this runbook triggers on.
- Operator-observed scripted-surgery abort, per the 2026-10-09 authorizing
  brief (no corpus line): an agent aborted a hand-rolled replay on
  inconsistent hunk arithmetic and left the file intact. Fail-closed worked —
  which is why every step below verifies mechanically instead of by eye.

## 0. Dry-run rehearsal — the proven green bar

Before any live use, prove the helper end-to-end on the hermetic fixture
`docs/runbooks/fixtures/session-log-recovery-fixture.md` (three canonical
sections, ascending same-date stamps, one distinct TKT ref each — a
rehearsal payload, never a live session file). The helper `scripts/recover-session-log.sh`
confines `--file` to `<root>/docs/sessions/`, so the rehearsal stages the
fixture under a throwaway root and passes `--root` (the script's own
hermetic mode, mirroring the gate `--root` precedent):

```bash
T="$(mktemp -d)"
mkdir -p "$T/docs/sessions"
cp docs/runbooks/fixtures/session-log-recovery-fixture.md "$T/docs/sessions/"
bash scripts/recover-session-log.sh --dry-run \
  --root "$T" --file docs/sessions/session-log-recovery-fixture.md
rm -rf "$T"
```

Exit 0 with `VERDICT: DRY-RUN-OK`. The rehearsal proves the script's
mechanics only — it relaxes nothing about the §1 trigger conditions: a live
pile is still recovered only when the gates are red and the Supervisor has
authorized break-glass.

## 1. Trigger conditions

ALL of these must hold; otherwise this skill is NOT routine, keep appending:

1. One daily file under `docs/sessions/` carries fused uncommitted hunks
   from ≥2 lanes (contiguous added lines, no context line between them), so
   no lane can stage its own section with `git add -p` without absorbing
   another lane's.
2. Normal per-lane commits are blocked on that file — not merely
   inconvenient.
3. The Supervisor has authorized break-glass (freeze + single recovery
   operator). No authorization, no freeze, no replay.

## 2. Freeze announcement + quiesce check

1. Announce the freeze on the blocked file (lane channel): no appends, no
   commits touching it, until the operator lifts the freeze.
2. Quiesce check — hash twice with a pause; drift means a lane is still
   writing, so re-announce, never replay onto drift:

```bash
FILE=docs/sessions/2026-10-09.md
sha256sum -- "$FILE"
sleep 10
sha256sum -- "$FILE"   # identical output required; differ → stop, re-announce
```

## 3. Backup OUTSIDE the repo + byte-verify BEFORE reset

Strict order: backup → hash-verify the copy → only then reset.
Reset-before-verify is forbidden.

```bash
BACKUP_DIR=/var/tmp/session-recovery   # OUTSIDE the repo. Never `*.bak` in-tree:
mkdir -p -- "$BACKUP_DIR"              # a stray in-tree scope gets swept (see :1814).
cp -- "$FILE" "$BACKUP_DIR/$(basename "$FILE")"
sha256sum -- "$FILE" "$BACKUP_DIR/$(basename "$FILE")"   # both hashes MUST match
```

Venue is `/var/tmp/session-recovery`, not `/tmp`: on this machine `/tmp` is
tmpfs (a reboot wipes the backup — one reboot from nonexistence), `/var/tmp`
is reboot-persistent and still outside the repo (TKT-252 decision row,
2026-10-10).

Hash mismatch → stop. The backup is untrusted until the hashes match; do not
proceed to §4.

## 4. Scoped reset of that ONE file only

The concurrency protocol (`docs/house-rules.md:40-41`, `AGENTS.md`
concurrency section) bans `git add -A`, `git add .`, `git commit -a`,
`git stash`, `git restore .`, `git checkout -- .`, `git reset --hard`, and
settling interleaves with `git checkout -- <path>` / `git restore` /
`git reset --hard` / amending not-HEAD-and-yours. All bans stand.

**Single file-scoped verified-backup exception**, valid ONLY when every
condition holds: Supervisor-authorized break-glass (§1) + freeze announced
and quiesced (§2) + byte-verified out-of-tree backup (§3) + exactly one
path under `docs/sessions/`. The reset uses `git show HEAD:<path>`
redirection — never the banned `checkout --` / `restore` verbs — so the
exception is auditable by spelling:

```bash
git show "HEAD:$FILE" > "$FILE"   # that ONE file only. Never tree-wide, never `-A`.
git status --short -- "$FILE"      # expect: clean (or only HEAD state)
```

## 5. Replay per SECTION BLOCK programmatically

A section block is `## <heading>` through the line before the next `##`
(or EOF). Blocks come from the verified backup only — never retyped,
never hand-copied lines (hand copying is what the §Evidence abort refused).

Per block, in stamp order (the backup's order; it was ascending when
quiesced — the script re-checks):

1. Extract the block bytes from the backup (`awk`, see the script).
2. Append to the file; `sha256sum` the appended bytes and compare against
   the backup block hash. Mismatch → stop (§8).
3. Commit that block before replaying the next (§6), so every prefix of the
   replay is itself a committable state.

After the final block, gate-check — PASS required on both (flags as
implemented; the future gate scans the corpus and takes no file argument):

```bash
node scripts/gate-session-stamp-order.mjs "$FILE"
node scripts/gate-session-stamp-future.mjs
```

Order FAIL or AHEAD>0 → stop (§8). Do not "fix" a replayed block in place:
append-only governs replayed content exactly as it governs first writes.

## 6. Per-lane commits

One commit per lane-section. Committer = the recovery operator (no
`--author` flag, ever — NO author impersonation). Message carries the lane,
the original stamp, and the backup hash; body carries that section's ticket:

```bash
git add -- "$FILE"   # explicit pathspec: this file, this file only
git commit -m "docs(sessions): replay <STAMP> <lane> (break-glass, backup <HASH8>)" \
  -m "Replayed verbatim from verified backup $BACKUP_DIR/<base> (sha256 <FULL>)." \
  -m "Refs: TKT-NNN"
```

Each commit stages one scope root and names its own `Refs: TKT-NNN` — so no
`Gate-Override:` waiver is needed precisely because commits stay single-lane
(`scripts/gate-atomic-commit.mjs`, TKT-219b). Never `--amend`, never
`--rebase`, never `push` (house-rules hard rule 4; the script contains no
such code path).

## 7. Record-the-surgery

The surgery record (backup hash, sections replayed with stamps + lanes +
per-block hashes, resulting commit SHAs) is committed in the FIRST replay
commit's body AND appended as a final section block with the exact local
clock stamp at writing (newest stamp, so ordering still ascends — a
now-stamped record replayed first would invert every older stamp after it).
Either carrier alone satisfies the audit; both is the default.

## 8. Failure exits (any verify fails → stop)

| State when the verify failed                                                     | What is safe to leave                                                                                    | Next action                                                                                                                            |
| -------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Backup exists, reset NOT yet run (quiesce drift, hash mismatch, dry-run finding) | File untouched; backup in `/var/tmp/session-recovery`. Safe.                                             | Re-announce freeze; fix the cause; re-run from §2. Escalate to the Supervisor if drift never settles.                                  |
| Reset already run, replay not started                                            | File at `HEAD`; backup holds every section. Safe — nothing is lost, only un-replayed.                    | Re-run replay from the backup (§5), or escalate to the Supervisor with the backup path + hash. Never re-append by hand.                |
| Mid-replay (some lane commits landed)                                            | Landed commits name the backup hash in their bodies; `git log` shows exactly where replay stopped. Safe. | Continue from the next un-replayed block, or escalate to the Supervisor naming the last landed SHA. Never amend landed replay commits. |

In every stopped state: lift or extend the freeze explicitly (lanes must not
discover the freeze state by guessing), and escalate to the **Supervisor**
with file path, backup path + hash, last command + exit code, and last
landed SHA if any.

## Exit codes (`scripts/recover-session-log.sh`)

- `0` — clean (dry-run report with no finding; execute replayed + gated PASS).
- `1` — finding / block (drift, non-conforming heading, order violation,
  ticket ambiguity, hash mismatch, gate FAIL). The file is left per §8.
- `2` — usage error (bad flags, `--execute` without `--file` +
  `--backup-dir`, `--file` outside `docs/sessions/`).
