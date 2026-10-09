# Session-log recovery fixture (hermetic rehearsal — TKT-252)

This file is a hermetic rehearsal payload for `scripts/recover-session-log.sh`
(TKT-252, AC3). It is NOT a live session log and never carried one: it exists so
the dry-run bar has a file that exits 0 — every heading below is canonical
(`## YYYY-MM-DDTHH:MM:SS±HH:MM — topic`), stamps ascend, all sections share one
date, and each section names exactly one distinct TKT ref. Rehearsing here
relaxes nothing about the runbook's break-glass trigger (gates red): this
fixture proves the script's mechanics, not that a live pile may be replayed.

## 2026-10-10T09:00:00+08:00 — fixture slice one (rehearsal)

Refs: TKT-252. One ticket, one section — the shape a replay commit's `Refs:`
footer requires.

## 2026-10-10T09:01:00+08:00 — fixture slice two (rehearsal)

Refs: TKT-252. Ascending stamp, same date as slice one.

## 2026-10-10T09:02:00+08:00 — fixture slice three (rehearsal)

Refs: TKT-252. Final slice; a clean dry-run over these three blocks exits 0.
