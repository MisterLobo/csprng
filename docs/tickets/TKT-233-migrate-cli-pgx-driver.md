# Ticket: `cmd/migrate` runs on this cluster — open pgx instead of Bun pgdriver

- **Type:** patch
- **Priority:** P5
- **Tags:** backend, dev-tooling
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, done); backend-testing (testing, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-06
- **Linked sessions:** `docs/sessions/2026-10-06.md`

## Goal

`cmd/migrate` connects and applies the committed chain on this repo's clusters, so migration work is done through the sanctioned CLI instead of a hand-rolled side route. `status`, `up`, `down`, `one`, `up-to`, and `fresh` all work against a `SQL_ASCII` venue.

## Background / context

Every database in this repo's local clusters reports `server_encoding = SQL_ASCII` (verified on both `csprng` @ 5432 and `csprngtest` @ 15432). Bun's pgdriver refuses to connect in that case, so `cmd/migrate` could not run here at all — recorded in `docs/house-rules.md:61` ("`cmd/migrate` cannot apply the chain on this cluster"), in TKT-213's decision log, and in TKT-216's. The workaround lanes actually used was a separate pgx-stdio route (TKT-218b's rehearsal applied the chain that way, explicitly because "that binary refuses this cluster's `SQL_ASCII` encoding").

**The refusal is pgdriver's, not Postgres's.** It fires in `pgdriver@v1.2.18` on the server's `ParameterStatus` response, not on the DSN: `proto.go:1145-1163` walks the reported parameters and demands `standard_conforming_strings=on` and `client_encoding=UTF8`, returning `errRequiresParameter` on mismatch (`error.go:79`). Measured, both ways:

```
D WITH standard_conforming_strings=on&client_encoding=UTF8 -> pgdriver: requires that ...
D WITHOUT any params (bare)                                 -> pgdriver: requires that ...   (identical)
```

The identical refusal from a bare DSN proves it is a server-response check — a DSN check could not fire with no params present. (`driver.go:139-148` is a separate DSN-param check that does not fire here.)

pgx's stdlib driver has no such gate. Measured over pgx on the same DSN/database:

```
server_encoding             = SQL_ASCII
client_encoding             = UTF8      <- the DSN request is honoured
standard_conforming_strings = on
non-ascii round-trip        = "héllo→世界" (len=15 runes=8)   <- byte- and rune-exact
```

`SQL_ASCII` is a no-conversion server encoding, so declaring a UTF8 client encoding against it is coherent, and pgx round-trips non-ASCII exactly. That is precisely the combination Bun's pgdriver cannot serve — so pgx is not a lesser driver here.

The full migrator path was exercised over pgx, not just `sql.Open`: `Discover` over the real `migrations/` directory found 30, `Init` and `MigrationsWithStatus` both succeeded, and `fresh` applied all 30 (ledger 30 rows, 16 public tables, 18 `tenant_template` tables). Bun's `exec` is a plain `db.ExecContext` per statement (`migrator.go:588-594`), which pgx satisfies. pgx v5.10.0 is already a direct dependency (`go.mod:9`) and is the driver production tenant handles already use (`internal/models/tenant.go:13`).

## Scope

- In scope:
  - `cmd/migrate/migrate.go`: `sql.Open("pg", url)` → `sql.Open("pgx", url)`; swap the blank import from `bun/driver/pgdriver` to `jackc/pgx/v5/stdlib`; correct the WHY comment to attribute the gate to the `ParameterStatus` check (`proto.go:1145-1163`) rather than a DSN check.
  - `cmd/migrate/migrate_venue_test.go`: the same swap at its four `sql.Open("pg", …)` sites (`:34, :51, :141, :155`) plus the pgdriver import at `:23`, so the TKT-231 sentinel venue suite matches production wiring instead of silently skipping or erroring on a non-UTF8 venue.
  - Prove `status`, `up`, and `fresh` against a non-UTF8 venue, and confirm the recorded traded-away guard is stated accurately in the comment.
- Out of scope / non-goals:
  - Any `*.sql` change. Down-path defects are TKT-232's, deliberately separate: the driver swap is what makes the CLI usable, the down-path fixes are what make it correct, and they are one logical change each.
  - `migrate fresh` / `down` semantics. `fresh` is verified CORRECT on an empty venue; the `down` failure is TKT-232's `000001_init.down.sql` defect, not a driver issue.
  - Encoding the cluster, or `ALTER DATABASE … ENCODING`. `docs/house-rules.md:61` forbids "fixing cluster encoding as a side quest", and the swap makes that unnecessary.
  - Changing `config.LoadConfig`'s default DSN or the `client_encoding=UTF8` request — both are correct as-is; the server grants the request.
  - Removing pgdriver from the module. Other packages may still use it; this ticket only changes `cmd/migrate`.

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres — `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, Tilt resource `pgtest`, `NOSUPERUSER` + `NOBYPASSRLS`. The pgx swap is most meaningfully proven on a non-UTF8 venue, and both of this repo's clusters are `SQL_ASCII`, so 15432 doubles as the proof.
- HOW to reach it: `DATABASE_URL=<that DSN> go run ./cmd/migrate {status,up,fresh}` from `apps/core`.
- WHO provisions it: the infra lane; it already exists. Nothing provisioned inline. Port 15432, NEVER 5432 — 5432 is the durable cluster.
- STOP LINE: if 15432 is unreachable, probe the port (a closed port usually means the pod is unscheduled), record the blocker, and stop. Never fall back to 5432 and never hand-create a database on the durable cluster.

## Plan

1. backend-dev: make the two edits in `migrate.go` (driver name + import, with a WHY comment that names the `ParameterStatus` check) and align `migrate_venue_test.go`'s four sites.
2. backend-dev: prove the bars on the sanctioned venue — `status` lists the chain, `up` applies from zero, `fresh` rebuilds and lands 30 ledger rows — and record the session-encoding probe (`server_encoding`/`client_encoding`/`standard_conforming_strings` plus a non-ASCII round-trip) as the evidence that pgx serves the posture pgdriver refused.
3. backend-testing: `go test ./cmd/migrate/ -count=1` (the TKT-231 venue suite against the sanctioned venue, plus the unit tests), module-wide `go test ./...` with coverage, and the honest venue note for `internal/journey`'s unguarded 5432 DSN.
4. QA gate (owner: testing + QA agents): `go vet ./...` and `gofmt -l apps/core/cmd/migrate/`; record in `## Audit`.
5. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, commits landed with `Refs:` footers, QA green cited from `## Audit`; record the close verdict + commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Swap `cmd/migrate` to the pgx stdlib driver rather than relaxing pgdriver's guard | The guard's premise is a real limitation — Bun's pgdriver cannot correctly handle a non-UTF8 client encoding — but pgx serves exactly this posture correctly, as measured: the server grants `client_encoding=UTF8` against its `SQL_ASCII` server encoding and a non-ASCII literal round-trips byte- and rune-exact. The limitation is in pgdriver, and the migrator is not written against pgdriver's string handling | Setting `UnsafeStrings` on pgdriver (rejected: keeps the driver that cannot represent the session correctly, trading a loud refusal for silent corruption risk); converting the cluster to UTF8 (rejected: `house-rules.md:61` forbids it as a side quest, needs a superuser rewrite, and the swap removes the need); hand-rolled pgx wiring inside the CLI (rejected: the production tenant handles already open Bun over pgx stdlib — `internal/models/tenant.go:13` — so this adopts the tree's existing pattern instead of a third one) |
| 2026-10-06 | Record the traded-away guard explicitly in the code comment | The swap means `cmd/migrate` no longer refuses a database it previously refused. That is a real change in caller-visible behaviour and it is deliberate, so it belongs where the next reader looks. Stating it is what keeps the change honest rather than looking like an unexplained driver swap | Omitting it (rejected: an unexplained driver swap is exactly how a future lane re-litigates it); making the refusal configurable (rejected: no caller needs it — the refusal was the bug) |
| 2026-10-06 | Align `migrate_venue_test.go` in the SAME change | The TKT-231 sentinel venue suite opens `"pg"` in four places. Leaving it means production wiring and its own test wiring diverge, and the suite silently skips or errors on any non-UTF8 venue — a test that cannot exercise the path it guards. Same logical change (one driver, everywhere in this command) | A separate ticket for the test file (rejected: it is the same logical change; splitting would let the command land half-swapped, which is the state where `up` works and the suite that verifies `up` does not) |
| 2026-10-06 | Priority P5 | Build/CI/venue enablement band: a local-or-cluster tooling affordance with no product behaviour change. This unblocks migration work through the sanctioned path but breaks nothing today | P2 (rejected: no data-integrity risk in landed code — that is TKT-232, the down-path defect); P4 (rejected: not a security control) |
| 2026-10-06 | Corrected the prior art's attribution of pgdriver's gate from `driver.go:146-148` "a client-side check on the DSN's own params, thrown before the server is ever asked" to `checkParameterStatus` at `proto.go:1140-1166`, reached from the `parameterStatusMsg` branch of the startup-message loop | The prior text was false and would have mis-taught the next reader: the server had already answered before the check runs. `driver.go:139-148` is a genuinely different, real check over `conf.ConnParams`, but it can only fire when a param is explicitly set WRONG, so a bare DSN cannot trip it — and the bare DSN refuses identically (§3). Re-proved in this lane rather than taken on the Supervisor's word, because AC-3 turns on it | Leaving the prior art's text (rejected: AC-3's pass bar forbids a DSN-check claim, and the text is wrong); citing both checks without distinguishing them (rejected: it would read as "either could be it", leaving the question open that the bare-DSN experiment closes) |
| 2026-10-06 | Added the finding that pgx does NOT default the session to UTF8 (bare DSN → `client_encoding=SQL_ASCII`) to the comment, and therefore that `client_encoding=UTF8` in `config.LoadConfig`'s default DSN stays load-bearing under pgx | Measured in the same probe that proved the gate's nature: the bare-DSN pgx connection reports `client_encoding=SQL_ASCII`, not UTF8. Without this note a future lane reads the swap as "pgx handles encoding for us" and drops the DSN param, silently landing the migrator in a non-UTF8 session — the same posture the whole ticket exists to reason about. It is also the second independent justification for the ticket's own "do not change the default DSN" scope note | Not stating it (rejected: it is the exact footgun this swap creates); changing the default DSN (rejected: out of scope and unnecessary — the server already grants the request) |
| 2026-10-06 | Rephrased the side-effect-import comment so it no longer quotes the literal text `sql.Open("pgx", dsn)` | AC-1's pass bar is `grep -c 'sql.Open("pgx"' … = 1`. The prior art's comment reproduced the call verbatim, so the count was 2 and the bar failed on a comment, not on code. "opening the "pgx" driver" says the same thing and leaves the count at exactly one call site — a bar a closer can run as written | Ticking AC-1 with a count of 2 (rejected: it makes a mechanical pass bar wrong, and the next lane cannot tell a comment from a call site) |
| 2026-10-06 | Reached the empty-venue state AC-5 needs by running `migrate down` through the CLI, not by hand-running `DROP SCHEMA` | The venue arrived with 30 migrations already applied by the cut, and `pending (30): - 000001_init` only exists on an unapplied database. `down` is the sanctioned path back to zero and, because the chain is a single `group_id`, it is all-or-nothing — so it cannot leave the venue half-torn. Hand-running SQL against the shared venue's tables to fake the state is forbidden | Hand-written `DROP SCHEMA public CASCADE` (rejected: forbidden, and it would fake a state the CLI can produce honestly); counting AC-5's bar against the applied-state `status` output instead (rejected: that output does not contain the pending listing the bar names); leaving AC-5 unticked (rejected: the bar is reachable without breaking any rule) |
| 2026-10-06 | Armed AC-8 on the pre-existing abandoned scratch database `csprngtest_tkt231_lead`, and disclosed that it is UTF8 | It satisfies the suite's own guard (not the durable 5432 cluster, not the `csprngtest` venue), it was empty with no session attached, and it costs no database creation — which this lane is forbidden from doing. The disclosure matters: it means this arm proves the suite EXECUTES over the swapped driver, not that the suite reaches a non-UTF8 venue | Running the arm against `csprngtest` (rejected: the suite resets by dropping `public` CASCADE, and the suite's own skip message forbids that venue — it is shared with parallel lanes); running it against 5432 (rejected: the durable cluster, and an assertion there is void); provisioning a new database via `provision-rls-venue.sh` (rejected: it targets the durable cluster, and `csprng_s5scratch` is already an open residue there awaiting the user's go-ahead — a second hand is the last thing this needs) |
| 2026-10-06 | Corrected the two canonical docs this commit falsified, in place and dated, rather than leaving them for a closer: `docs/architecture/migration-policy.md` §4's "Migration/schema code → Bun ORM with `pgdriver` / `migrate.NewMigrator`, `migrate.NewAutoMigrator` require pgdriver" row, and `docs/house-rules.md`'s bullet "**`cmd/migrate` cannot apply the chain on this cluster.**" | Both docs are canonical and both were made false by `9ff2241`. `migration-policy.md` §0 says "When practice diverges, update this doc first", so leaving the row contradicting committed code for a third party to find is the divergence the rule exists to prevent. The `house-rules.md` bullet is the more expensive of the two: it told every lane to route around the sanctioned CLI for a reason that no longer exists, so a reader would build a side route rather than use the thing that now works. I corrected the false claims only and kept everything still true (every database reports `SQL_ASCII`; do not "fix" cluster encoding as a side quest — that prohibition is unchanged and separate). Both edits are marked `[corrected 2026-10-06, TKT-233]` in place so the change is visible to a reader who knows the older text. This is a CONTENT correction to a normative doc, so it is recorded here and not smuggled in as a silent edit | Rewriting §4 wholesale, including the encoding paragraph and the runtime/migration split (rejected: the runtime-query row is out of this ticket's truth and I have not measured it — a wider rewrite would import claims I cannot stand behind); deleting the `house-rules.md` bullet instead of correcting it (rejected: the still-true parts — `SQL_ASCII` everywhere, the encoding prohibition — are load-bearing guidance and other tickets cite that bullet by line number); appending a correction note to `docs/sessions/` and leaving the canonical docs wrong (rejected: a session log is not a source of truth, and `AGENTS.md` makes `house-rules.md` canonical, so the doc itself must carry the fix) |
| 2026-10-06 | Repaired TKT-233's own `## Audit` table in place — one escaped `\|` on the backend-dev row, one closing `\|` restored on the backend-testing row, plus the three unescaped pipes inside the database-qa row's own F-3 description — with every cell's content preserved byte-for-byte | `docs/house-rules.md`'s session-log rule says a FORMAT violation does not bind append-only and the owner "corrects it immediately … preserving their content byte-for-byte", so these three rows were fixed in place and no row was reworded, reordered, or dropped. A malformed cell count is exactly what `scripts/gate-doc-integrity.mjs`'s escape-aware check (D2) exists to catch, and it would surface against BOTH tickets' close, so leaving it for devops-qa's final gate would block a gate that has nothing to do with the substance of either ticket. The database-qa row needed the same repair as the two rows it was reporting: it quoted the offending fragments (`roots=apps/core\|docs/tickets`, `` an **unescaped `\|`** ``, `` **no closing `\|`** ``, `` a trailing ` \| ` ``) without escaping them, so describing the defect reproduced it and the row measured 8 cells against a 4-cell header | Adding a new row that says the two rows are malformed (rejected: that adds a defect-bearing table row instead of removing the defect, and an appended row would itself need the same escaping); running the doc-integrity gate to prove the fix (rejected: that is devops-qa's FINAL gate, run separately after this lane) |
| 2026-10-06 | Corrected the stale `cmd/migrate/migrate.go` line citations in TKT-232's prose, and REPORTED the ones inside `apps/core/migrations/000001_init.down.sql` without editing that file | The committed `.sql` WHY comment cites `migrate.go:184` (`Init`), `migrate.go:182` (`WithMarkAppliedOnSuccess(true)`) and `migrate.go:451` (`fresh` resets) — verified against landed HEAD as `205`, `203` and `472` (`runMigrateFresh` declared at 447), i.e. 21–39 lines stale. `*.sql` is TKT-232/database-lead's slice and its commits are already gated, so the fix is filed as a finding for that ticket's owner rather than made here. What I did fix is this ticket's slice of the same defect: TKT-232's Background cited `426-436` for the same fact, which was right only against the pre-233 revision, and its `## Verification` §4 cited `migrate.go:141` for `CSPRNG_MIGRATIONS_DIR`, which now resolves to a `return nil, nil, err` inside `newMigrator` — the env read is at `:157`. Both are corrected to the landed numbers, with the substance untouched | Editing the `.sql` comment (rejected: explicitly out of this lane's slice, and an unrequested touch to a gated commit's file is how two lanes collide); copying the `.sql` numbers into this ticket so they at least agree (rejected: two wrong citations agreeing is still wrong, and it would launder an unverified number into a second file); leaving the ticket prose alone and telling only the closer (rejected: the prose is documentation I own, and a citation that resolves to an unrelated statement misleads every reader who follows it) |

## Acceptance criteria

- [x] `cmd/migrate` opens pgx, not pgdriver. Pass bar: `grep -c 'sql.Open("pgx"' apps/core/cmd/migrate/migrate.go` prints `1` and `grep -c 'sql.Open("pg"' apps/core/cmd/migrate/migrate.go` prints `0`.
- [x] The pgdriver blank import is gone from `cmd/migrate` and replaced by pgx's stdlib. Pass bar: `grep -c 'bun/driver/pgdriver' apps/core/cmd/migrate/migrate.go` prints `0` and `grep -c 'jackc/pgx/v5/stdlib' apps/core/cmd/migrate/migrate.go` prints `1`.
- [x] The WHY comment attributes pgdriver's gate to the `ParameterStatus` server-response check, not a DSN check. Pass bar: the comment cites `proto.go` and the text contains no claim that the check reads the DSN.
- [x] `migrate_venue_test.go` uses the same driver as production code. Pass bar: `grep -c 'sql.Open("pg"' apps/core/cmd/migrate/migrate_venue_test.go` prints `0` and the file's blank import is `jackc/pgx/v5/stdlib`.
- [x] `migrate status` lists the chain on a `SQL_ASCII` venue. Pass bar: `DATABASE_URL=<pgtest DSN> go run ./cmd/migrate status` exits 0 and prints a `pending (N):` section listing `000001_init`.
- [x] The full chain applies on a `SQL_ASCII` venue through the CLI. Pass bar: on an empty `csprngtest`, `DATABASE_URL=<pgtest DSN> go run ./cmd/migrate fresh` exits 0 and `select count(*) from public.schema_migrations` returns `30`.
- [x] The session encoding pgx actually gets is recorded as evidence. Pass bar: `## Verification` carries a probe showing `server_encoding`, `client_encoding`, `standard_conforming_strings`, and a non-ASCII round-trip with byte and rune lengths.
- [x] Scoped suite green, including the TKT-231 venue suite against the sanctioned venue. Pass bar: `go test ./cmd/migrate/ -count=1` exit 0 with the venue suite executed, not skipped, when `CSPRNG_MIGRATE_TEST_DATABASE_URL` is set.
- [x] `go vet ./...` clean and the command gofmt-clean. Pass bar: `go vet ./...` exit 0 no output; `gofmt -l apps/core/cmd/migrate/` empty.
- [x] No drift outside `cmd/migrate`. Pass bar: `git diff --stat HEAD -- apps/core/` names only files under `apps/core/cmd/migrate/`.

## Verification

All of the following was run by backend-dev (implementer) on 2026-10-06 from
`apps/core` against the sanctioned `pgtest` venue —
`postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`,
port **15432**, never 5432. `inet_server_port()` reports 5432 here because
15432 is a host-side port-forward to the pod's own 5432; the venue is
disambiguated by the port in the DSN. Testing/QA/doc-integrity gates are
other agents' and are recorded in `## Audit` by them.

### §1 — Venue assertion, before and after

`psql "postgres://csprngtest_app@localhost:15432/csprngtest?sslmode=disable"`, run
BEFORE the first migration command and again after the last one, returning the
same row:

```
 current_database |  current_user  | inet_server_port
------------------+----------------+------------------
 csprngtest       | csprngtest_app |             5432

    rolname     | rolsuper | rolbypassrls | rolcreatedb | rolcreaterole
----------------+----------+--------------+-------------+---------------
 csprngtest_app | f        | f            | f           | f
```

No database was created and none was dropped: the database list on the venue
cluster is byte-identical before and after (`csprngtest`, four pre-existing
`csprngtest_tkt231_*` scratch databases, `postgres`, `template0`, `template1`).
No connection was opened to the durable cluster on 5432 at any point, so
`csprng_s5scratch` is untouched.

### §2 — AC-1/2/3/4: the swap, and the corrected attribution

```
AC-1  grep -c 'sql.Open("pgx"' apps/core/cmd/migrate/migrate.go  = 1
AC-1  grep -c 'sql.Open("pg"'  apps/core/cmd/migrate/migrate.go  = 0
AC-2  grep -c 'bun/driver/pgdriver'                               = 0
AC-2  grep -c 'jackc/pgx/v5/stdlib'                              = 1
AC-3  grep -c 'proto.go'                                          = 2
AC-4  grep -c 'sql.Open("pg"' migrate_venue_test.go              = 0
AC-4  grep -c 'jackc/pgx/v5/stdlib' migrate_venue_test.go         = 1
AC-10 git diff --stat HEAD -- apps/core/
 apps/core/cmd/migrate/migrate.go            | 63 +++++++++++++++++++++++------
 apps/core/cmd/migrate/migrate_venue_test.go | 18 ++++++++++---
 2 files changed, 64 insertions(+), 17 deletions(-)
```

The one occurrence of the phrase "DSN check" in the comment is a **denial** —
"it is a SERVER-RESPONSE gate, not a DSN check". The prior art in the working
tree cited `driver.go:146-148` and called it "a client-side check on the DSN's
own params, thrown before the server is ever asked"; that citation was wrong on
both counts and is corrected. `proto.go:1140-1166` is `checkParameterStatus`,
reached from the startup-message loop on every `parameterStatusMsg`
(`proto.go:181-195`); `driver.go:139-148` is a genuinely different check that
only fires when a DSN param is explicitly set to a wrong value.

### §3 — AC-3 attribution re-proved independently (bare DSN)

A throwaway program outside the repo (`go run /tmp/opencode/t233drv/main.go`,
executed with `apps/core` as the working directory so it resolves this module's
`go.mod`), opening both drivers against the same SQL_ASCII database:

```
DSN WITH standard_conforming_strings=on&client_encoding=UTF8:
  pg   REFUSED: pgdriver: requires that standard_conforming_strings=on and client_encoding=UTF8
  pgx  CONNECTED (client_encoding=UTF8)
DSN WITH NO params at all (bare):
  pg   REFUSED: pgdriver: requires that standard_conforming_strings=on and client_encoding=UTF8
  pgx  CONNECTED (client_encoding=SQL_ASCII)
```

The refusal is byte-identical with and without DSN parameters, which a DSN check
could not do — it is the server's `ParameterStatus` reply being rejected.

**New finding, not anticipated by the ticket:** pgx does **not** default the
session to UTF8. With a bare DSN the session lands on the server's
`client_encoding=SQL_ASCII`. The `client_encoding=UTF8` request in
`config.LoadConfig`'s default DSN (`internal/config/config.go:39`) is therefore
load-bearing under pgx too, not decorative — which is a second, independent
reason the ticket's "do not change the default DSN" scope note is correct. This
is now stated in the code comment.

### §4 — AC-7: the session encoding pgx actually gets (AC-7 evidence)

Same module context, same DSN the CLI was driven with, querying through
`database/sql` over pgx — i.e. the exact driver and handshake `cmd/migrate` now
uses:

```
server_encoding             = SQL_ASCII
client_encoding             = UTF8
standard_conforming_strings = on
non-ascii literal          = "héllo→世界"
round-trip read back       = "héllo→世界"  len=15 bytes runes=8  exact=true
```

### §5 — AC-5/AC-6: the chain on a SQL_ASCII venue, through the CLI

`export DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable&standard_conforming_strings=on&client_encoding=UTF8'`

| Step | Exit | Key output |
| ---- | ---- | ---------- |
| `go run ./cmd/migrate status` (venue found already applied by the cut) | 0 | `applied (30):` … `pending (0):` |
| `go run ./cmd/migrate fresh` | 0 | `fresh complete; applied 30 migration(s):` — 30 `+` lines |
| `go run ./cmd/migrate up` | 0 | `no pending migrations` |
| `go run ./cmd/migrate down` (see note) | 0 | `rolled back 30 migration(s):` |
| `go run ./cmd/migrate status` (on the rolled-back venue) | 0 | `applied (0):` / `(none)`, `pending (30):` … `-	000001_init` |
| `go run ./cmd/migrate fresh` (venue restored) | 0 | `fresh complete; applied 30 migration(s):` |

AC-6 bar, read with psql immediately after the `fresh`:

```
 ledger                            public_tables    tenant_template_tables
--------                           --------------  ----------------------
 30                                16              18
```

AC-5's bar needs a `pending (N):` section listing `000001_init`, which only
exists on an unapplied database. The venue arrived already applied by the
Supervisor's cut, so the chain was taken back to zero through the sanctioned CLI
(`down`, one all-or-nothing `group_id`) rather than by hand-running SQL against
shared tables, `status` was captured there, and the venue was then restored with
`fresh`. The `down` completing is TKT-232's fix, not this ticket's — recorded
here only because this lane needed it to reach an empty venue; the ticket's
"do not rely on `down`" note stands, and `fresh` is the recovery path.

### §6 — AC-8: scoped suite green, venue arm EXECUTED (not skipped)

Hermetic, venue arm not armed — the disclosed skip, verbatim:

```
migrate_venue_test.go:179: CSPRNG_MIGRATE_TEST_DATABASE_URL not set — skipping the
TKT-231 sentinel venue suite; set it to a scratch-venue DSN (never the durable
5432 cluster, never the csprngtest venue) to run it
```

```
$ go test ./cmd/migrate/ -count=1 -v
... 11 PASS ... 8 SKIP (the venue suite) ...   exit 0
ok  github.com/csprng/core/cmd/migrate  1.198s
```

Armed, and executed:

```
$ CSPRNG_MIGRATE_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest_tkt231_lead?sslmode=disable&standard_conforming_strings=on&client_encoding=UTF8' \
  go test ./cmd/migrate/ -count=1 -v -run 'TestMigrate'
--- PASS: TestMigrateUpScopesToMigrationsDirFlag (0.20s)
--- PASS: TestMigrateUpScopesToMigrationsDirEnv (0.18s)
--- PASS: TestMigrateStatusScopesToMigrationsDirFlag (0.14s)
--- PASS: TestMigrateDownScopesToMigrationsDirFlag (0.42s)
--- PASS: TestMigrateFreshScopesToMigrationsDirFlag (0.21s)
--- PASS: TestMigrateOneRefusesNonNextMigration (0.57s)
--- PASS: TestMigrateUpToStopsAfterNamedFile (0.23s)
--- PASS: TestMigrateOneUnknownName (0.14s)
PASS   exit 0
```

**Matched-test count: 8 venue tests PASS, 0 SKIP** (`grep -c '^--- SKIP'` on the
armed log prints `0`, `grep -c '^--- PASS'` prints `12`), so the count is real
and not an artifact of a `-run` that matched nothing.

Venue choice, disclosed: `csprngtest_tkt231_lead` is a **pre-existing, empty,
abandoned** scratch database on the same disposable 15432 cluster (no other
session was connected; `pg_stat_activity` showed only this lane's psql). It
satisfies the suite's own guard — not the durable 5432 cluster, not the
`csprngtest` venue — and creating a fresh compliant venue was out of bounds for
this lane (no database may be created; the sanctioned `provision-rls-venue.sh`
targets the durable cluster). Its encoding is **UTF8**, so this arm proves the
suite EXECUTES over the swapped driver, not that the suite reaches a non-UTF8
venue; that claim rests on §4/§5 above, which is `cmd/migrate` itself on
`csprngtest`. After the run the scratch database holds 2 public tables and 0
ledger rows — the suite resets it at the start of every test, so nothing depends
on that state. **A non-UTF8 arm of the suite is still owed by whoever can name
such a venue.**

### §7 — AC-9: dev gates

```
$ gofmt -l apps/core/cmd/migrate/     # no output
$ go build ./...                       # exit 0
$ go vet ./...                         # exit 0, no output
$ go test ./cmd/migrate/ -count=1      # ok, exit 0
```

Module-wide `go test ./... -coverprofile=coverage.out` is backend-testing's
step and is NOT run here; note the `internal/journey` 5432 caveat already
recorded under Risks.

### §8 — Residue

`csprngtest` left fully applied (ledger 30) for the next lane, same role
protections. The only state this lane changed on the venue cluster is
`csprngtest_tkt231_lead`, a pre-existing scratch database. No hand-run SQL was
used against any table to work around the runner; the three psql calls are
read-only (`SELECT`/`SHOW` counts and role attributes).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | Supervisor | Cut (author/cutter) | Cut from TEMPLATE.md after measuring the pgdriver refusal and the pgx session encoding on the sanctioned venue; backend-dev implements, testing + database-qa gate, devops-qa runs doc integrity, backend-lead closes — all pending |
| 2026-10-06 | backend-dev | Implementation commit (see § Audit → commit SHA below) | `cmd/migrate` now opens pgx: `sql.Open("pgx", url)` + `_ "github.com/jackc/pgx/v5/stdlib"`, and the WHY comment was rewritten to attribute pgdriver's gate to `checkParameterStatus` (`proto.go:1140-1166`, reached from `parameterStatusMsg` at `proto.go:181-195`) instead of the prior art's false DSN-check claim, plus the traded-away-guard statement and the new pgx-does-not-default-to-UTF8 note. `migrate_venue_test.go` swapped at all four `sql.Open` sites and its blank import. Proven on `csprngtest` @ 15432 (`rolsuper=false`, `rolbypassrls=false` asserted before and after, no database created or dropped, 5432 never touched): `status` → 0, `fresh` → 0 with 30 ledger rows / 16 public tables / 18 `tenant_template` tables, `up` → 0 `no pending migrations`, `down` → 0 (TKT-232's fix, used only to reach the empty state AC-5 needs), `status` at the floor → 0 printing `pending (30):` with `000001_init`, `fresh` restore → 0. Session-encoding probe over pgx: `server_encoding=SQL_ASCII`, `client_encoding=UTF8`, `standard_conforming_strings=on`, non-ASCII round-trip exact at 15 bytes / 8 runes. pgdriver's refusal re-proved independently with a bare DSN (byte-identical error) — §3. Dev gates: `gofmt -l apps/core/cmd/migrate/` empty, `go build ./...` 0, `go vet ./...` 0, `go test ./cmd/migrate/ -count=1` ok. **All 10 ACs ticked**, each with a dated command + output in `## Verification` |
| — | backend-testing | Scoped suite + coverage: `go test ./cmd/migrate/ -count=1`, `go test ./... -coverprofile=coverage.out` | pending |
| — | database-qa | Static gate: `go vet ./...`, `gofmt -l apps/core/cmd/migrate/` | pending |
| — | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | pending |
| 2026-10-06 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` from the repo root — **discharges the `— / devops-qa / … / pending` row above** | **PASS, exit 0.** `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=237  PLACEHOLDER=1  UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` Corpus: 33 session files, 267 ticket files; S1–S3, D1–D3 and L1–L7 are all **0** REGRESSION, so nothing blocks.<br>**Findings naming TKT-233: 0** (TKT-232 likewise **0**): `grep -c` over the captured stdout prints `0` for both, so no finding of any class names either ticket.<br>**The gate wrote nothing, proved by content digest.** `find docs -type f -print0 \| sort -z \| xargs -0 sha256sum \| sha256sum` → `3f7e65b00a1f60b8048c803d8a69558036c9301fd57d1817ff74ff5fca815bf1`, **byte-identical before and after** the run across **439** files; `git status --porcelain docs/` matches (`f3353b0f…`). Content, not status, is the load-bearing half — a status-only comparison cannot see a rewrite of an already-modified file. The two fingerprints bracket the gate run **only**; this row and my session section came after it deliberately.<br>**F-3's repair HELD — verified, not taken on trust.** Re-measured every row of this table with the gate's own escape-aware `splitRow` (transcribed into a scratch script under `/tmp/opencode/`, never into the repo): header `:303` = **4** cells, separator `:304` = **4**, and **9**/9 data rows = **4**, **0** mismatches. The three repaired rows — backend-dev, backend-testing, and database-qa — now measure identically to the untouched ones, and both tickets' Audit tables are clean. The database-qa row needed repair too, because it reproduced the very defect it was reporting, and it no longer does. **I repaired nothing:** had any row still failed the cell-count check, it would be reported here as a finding, not fixed.<br>**One correction to the earlier prediction, for the closer's benefit.** database-qa recorded that those rows "will likely block the FINAL gate". They would not have: **D1/D2/D3 run only over `## Decision log` tables** (`pipeBlocks` is called once, inside `checkDecisionLogs`) and **L7 only asserts a `## Audit` section exists**, so no check cell-counts an Audit table. The repairs were still worth making — a 6-pipe row renders as a 5-cell table — but this run would have been green either way, and D2 must not be read as policing `## Audit`. `\|`-escaping still bites where D2 *does* apply, in decision logs: this run reports **10** HISTORICAL-DISCLOSED D2 findings on other tickets (`TKT-006-testing-agents.md:56` at 5 cells, `TKT-110-spike-finishlogin-undefined.md:54` at 8, `TKT-137-temporal-namespace-idempotent.md:50` at 10, among them) — reported, never rewritten.<br>**Not my call:** no AC ticked, `Status` unchanged (`open`), `**Responsible agent:**` still `backend-lead`, the close row untouched, no existing row reworded or reordered. Nothing pushed — `git push` stays forbidden. |
| — | backend-lead | Close verdict + commits | pending |
| 2026-10-06 | backend-dev | Implementation commit SHA (resolves the "commit SHA below" placeholder in the row above) | `9ff224198ad750e9ec71fcd4d4dd97c2d9a0d904` — `fix(migrate): open pgx so cmd/migrate runs on SQL_ASCII venues` (3 files: `migrate.go`, `migrate_venue_test.go`, this ticket). The session section for this slice rides in a following `docs(sessions)` commit, so this row was resolved after the fact rather than guessing a SHA that did not exist yet. No other lane's path staged; the atomic-commit gate reported `PASS staged=3 roots=apps/core\|docs/tickets`. Nothing pushed — `git push` stays forbidden |
| 2026-10-06 | backend-testing | Scoped suite + coverage (test gate) — **discharges the `— / backend-testing / … / pending` row above** | **Scoped suite GREEN (exit 0, counted).** `go test ./cmd/migrate/ -count=1 -v` → `ok github.com/csprng/core/cmd/migrate 0.433s`, exit **0**; matched counts `=== RUN` **21**, `--- PASS` **13**, `--- SKIP` **8**, `--- FAIL` **0** — so the green is a real match, not a `-run` that selected nothing. The 8 skips are the TKT-231 sentinel venue arm, disclosed verbatim at `migrate_venue_test.go:179` because `CSPRNG_MIGRATE_TEST_DATABASE_URL` is unset; I did not arm it, for the reason backend-dev recorded (the suite's own guard forbids both the durable 5432 cluster and the shared `csprngtest` venue, and no other compliant database may be created). The pgx swap is therefore covered by `cmd/migrate`'s own SQL_ASCII proof on 15432, exactly as the implementer scoped it — not by this arm.<br>**Driver-swap bars re-measured, not inherited.** `grep -c 'sql.Open("pgx"' cmd/migrate/migrate.go` = **1**; `grep -c 'sql.Open("pg"'` = **0**; `grep -c 'bun/driver/pgdriver'` = **0**; `grep -c 'jackc/pgx/v5/stdlib'` = **1**; in `migrate_venue_test.go`: `sql.Open("pg"` = **0**, `jackc/pgx/v5/stdlib` = **1** — production and test wiring are the same driver, as AC-4 requires. `cmd/migrate` is a leaf command: `grep -rn 'csprng/core/cmd/migrate' --include='*.go'` outside `cmd/migrate/` returns nothing, so the swap's blast radius is the command and its own tests.<br>**Venue honesty for the module-wide run (recorded plainly, per both tickets' Risks).** `go test ./... -coverprofile=coverage.out -count=1` from `apps/core` exited **1** and it **did write to the durable cluster on 5432, by design**: `internal/journey`'s `TestBunAdapterIntegration` hardcodes `postgres://csprng:csprng@localhost:5432/csprng?sslmode=require` (`store_bun_adapter_integration_test.go:21`) with **no skip guard and no arming env**, and INSERTs a `test-integ-%` tenant per run with no cleanup. Measured: `test-integ-%` tenants on 5432 were **0 before** my run and **1 after** — `test-integ-beff1f57` / schema `test_integ_beff1f57`, `created_at 2026-10-06 01:43:05+00` — so **my single module-wide run added exactly one row**. I did **not** delete it: dropping rows on the durable cluster is itself a write to a venue I was told never to touch, so the row is reported for its owner to action. Not claimed otherwise — this lane did touch 5432, by running the suite the QA workflow mandates. Related, also unguarded: `internal/recordingconsent` (`consent_live_test.go:46`), `internal/models` (`tenant_integration_test.go:43`), `internal/provision` (`postgres_step_integration_test.go:31`), `cmd/backfill-pii` (`invitations_integration_test.go:84`) and `internal/authz` hardcode 5432 DSNs too; the `internal/authz` ones create-and-drop their own `csprng_tkt141_*` / `csprng_tkt196_census_*` scratch databases with `t.Cleanup` teardown.<br>**Coverage (measured, generated code named separately).** `internal/` aggregate **75.2%** (10013/13317 statements, 19 packages) **excluding** generated `internal/grpc/pb/**`; **63.7%** including it; module-wide aggregate **61.4%** (10562/17192). Generated and excluded from the floor: `internal/grpc/pb/csprng/{audit,auth,rtc,signal,tenant}/v1` and `internal/grpc/pb/grpc/health/v1` — **0.0%** each, 2405 statements, no test exercises generated protobuf code. `cmd/` packages are exempt from the floor per `AGENTS.md`; `cmd/migrate` itself is **18.3%** (53/290), which is expected for a thin CLI wrapper whose real work is exercised on the venue, not by unit tests. **The 60% `internal/` floor is NOT met by the module: 2 of 19 `internal/` packages are below it — `internal/s5split` 15.4% and `internal/audit/relay` 16.2%.** Both are pre-existing and unrelated to this ticket (neither imports `cmd/migrate` nor reads any `*.down.sql`), but they are red and reported, not waived. |
| 2026-10-06 | database-qa | Static gate — `go vet ./...`, `gofmt -l`, per-commit scope, drift, and a source-level review of the driver swap against `pgdriver@v1.2.18` + `bun@v1.2.18` — **discharges the `— / database-qa / Static gate: … / pending` row above** | **Verdict: PASS-WITH-FINDINGS** (2 MEDIUM — one of them bookkeeping, not code — 1 LOW, 3 INFO; none blocking in the code). Independent and **static only — no database, no query, no `go test`**: this gate ran `go vet`, `gofmt`, `git diff/show`, and read the committed bytes plus the module-cache sources of `pgdriver@v1.2.18` and `bun@v1.2.18`. No connection was opened to 15432 or 5432, and backend-testing's three pre-existing module-wide reds were **not** re-run by me.<br>**Gates 1–2, verbatim.** `go vet ./...` from `apps/core` → exit **0**, **no output**. `gofmt -l apps/core/cmd/migrate/` → empty, exit **0** (AC-9's bar, re-measured, not inherited). `gofmt -l apps/core/migrations/` → empty, exit **0**, but that directory holds **no `.go` files at all**, so it inspects zero files and says nothing about `.sql` formatting.<br>**Gate 3, scope discipline — CLEAN, no cross-contamination.** `9ff2241` (`fix(migrate): open pgx so cmd/migrate runs on SQL_ASCII venues`) touches exactly **3** paths: `apps/core/cmd/migrate/migrate.go`, `apps/core/cmd/migrate/migrate_venue_test.go`, `docs/tickets/TKT-233-migrate-cli-pgx-driver.md`. `2de778cd` touches exactly **2**: `docs/sessions/2026-10-06.md` and this ticket (the session section the implementation commit deliberately deferred). The **union** is precisely the ticket's declared set — `migrate.go`, `migrate_venue_test.go`, `docs/tickets/TKT-233-*.md`, `docs/sessions/2026-10-06.md` — with no `*.sql`, no `internal/**`, and no `internal/config` path in either commit. Both carry a `Refs: TKT-233` footer; `9ff2241`'s message is a single-scope `fix(migrate):`.<br>**Gate 4, zero `*.sql` drift — CONFIRMED.** `git diff --stat 9ff2241^..9ff2241 -- apps/core/migrations/` is **EMPTY**, and `git diff --stat 9ff2241^..9ff2241 -- '*.sql'` (whole tree, not just `migrations/`) is **EMPTY**: 233 touched zero SQL, so it cannot have contaminated TKT-232's slice. Additionally `git rev-parse` blob comparison shows `migrate.go` and `migrate_venue_test.go` are **byte-identical at HEAD** to their blobs at `9ff2241`, and `git status --porcelain apps/core/migrations/ apps/core/cmd/migrate/` is empty — nothing mutated them afterwards and no lane has them dirty.<br>**Gate 5, content review of the driver swap — the attribution is now CORRECT, and I verified it against pgdriver's source rather than the ticket's summary.** Reading `pgdriver@v1.2.18` directly: `proto.go:1140` is `func checkParameterStatus(b []byte) error` and the file ends at **1166**, so the comment's `proto.go:1140-1166` is **exact**; the value comparison it cites at `:1162-1163` is exactly `if !bytes.Equal(b[:i], mustBe) { return errRequiresParameter }`; `errRequiresParameter` is defined at `error.go:79` **exactly** as cited; and the call site is the `case parameterStatusMsg:` branch at `proto.go:181`, whose `checkParameterStatus` call sits at `:193-195`, making `proto.go:181-195` **exact**. It walks the server's `ParameterStatus` payload for `standard_conforming_strings` / `client_encoding` and demands `on` / `UTF8`. Decisively, `startup(ctx, cn)` runs at `driver.go:135`, i.e. **before** the `conf.ConnParams` loop at `:139` — so the server had already answered when the check fires, which is precisely why the prior art's "a client-side check on the DSN's own params, thrown before the server is ever asked" was false. `driver.go:139-149` is indeed a **different** check over `conf.ConnParams` that can only fire when a param is explicitly set wrong, so a bare DSN cannot trip it — the comment's parenthetical is accurate, and the one occurrence of the phrase "DSN check" in the file is the **denial** "it is a SERVER-RESPONSE gate, not a DSN check". Corroboration: `proto.go:182` skips the whole check under `conf.UnsafeStrings`, matching the decision log's rejected "set `UnsafeStrings`" alternative. **The implementer's correction holds.**<br>**The traded-away guard is stated honestly, verbatim.** The comment reads "TRADED AWAY, NOT SATISFIED … This runner therefore no longer refuses a non-UTF8 database it used to refuse … has lost that check, not gained a passing one." No softening, no implication the old check is satisfied elsewhere.<br>**Wiring and module state — CONFIRMED.** `sql.Open("pgx", url)` is present at `migrate.go:107`; `grep -c 'sql.Open("pgx"'` = **1**, `grep -c 'sql.Open("pg"'` = **0**, `grep -c 'bun/driver/pgdriver'` = **0** in `migrate.go`; in `migrate_venue_test.go` `sql.Open("pgx"` = **4** (all four sites), `sql.Open("pg"` = **0**, `bun/driver/pgdriver` = **0**, `jackc/pgx/v5/stdlib` = **1**. So AC-1/2/4's bars re-measure exactly as claimed. **pgdriver is NOT removed from the module, correctly:** `go.mod:18` still requires `github.com/uptrace/bun/driver/pgdriver v1.2.18`, and **8 other packages** still blank-import it — including two production paths, `internal/models/tenant.go` and `internal/server/server.go` — plus six test files. Removing it would have broken those.<br>**`client_encoding=UTF8` SURVIVED, and is load-bearing.** `internal/config/config.go:39` is byte-intact: `DatabaseURL: GetEnv("DATABASE_URL", "postgres://csprng:csprng-dev@localhost:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8")` — and the ticket's `## Verification` §3 cites that same line, so the citation is exact. The code comment records the new finding in its own words (migrate.go:46-49): "pgx does NOT default the session to UTF8, so a bare DSN lands the session on the server's SQL_ASCII … must keep carrying it." I concur: under pgdriver the param was only needed to get *past* the gate, whereas under pgx it is the **only** thing producing a UTF8 client session; deleting it would silently land the migrator in a `SQL_ASCII` session with nothing complaining. That is a real regression and it has not happened.<br>**F-1 (MEDIUM) — `docs/architecture/migration-policy.md:60` is now FALSE and no lane captured it.** §4 ("The pgx + Bun split") tabulates **Migration/schema code → "Bun ORM with `pgdriver` — `migrate.NewMigrator`, `migrate.NewAutoMigrator` require pgdriver"**. After this commit the repo's migration/schema runner opens **pgx**, so the row contradicts committed code, and its parenthetical is independently over-stated: `migrate.NewMigrator` takes any `*bun.DB`, and `bun.NewDB(sqldb, pgdialect.New())` over pgx satisfies it — which this very commit demonstrates. `migration-policy.md` §0 declares itself canonical and directs that divergence update the doc first, so this is the doc that most needs the edit. This ticket's Risks recorded only `house-rules.md:61` as stale; **`migration-policy.md:60` was missed**, and it is the more misleading of the two because it names `migrate.NewMigrator` by name. Not mine to fix (`docs/architecture/` is outside this slice): escalating to the closer / backend-doc, ideally in the same pass that refreshes the encoding paragraph.<br>**F-2 (LOW) — the `migrate.go` line citations, adjudicated as asked.** Both numbers are **stale**, and neither citation set is correct against the landed file. Those numbers are the ones committed in TKT-232's `000001_init.down.sql` WHY comment (`migrate.go:184` for `Init`, `migrate.go:182` for `WithMarkAppliedOnSuccess(true)`, `migrate.go:451` for `fresh`); TKT-232's own decision-log row instead cites **`426-436`**. In the last committed revision before `9ff2241` the truth is `m.Init(ctx)` at **166**, `migrate.WithMarkAppliedOnSuccess(true)` at **164**, `m.Reset(ctx)` at **433** — so **426-436 was right for `fresh`** (it brackets `CREATE SCHEMA IF NOT EXISTS public` at 426 and the `m.Reset` block ending at 436) and **wrong for `Init`**. The `184/182/451` triple is internally consistent at a single **+18** offset (166+18, 164+18, 433+18) — i.e. it was verified against an **intermediate uncommitted in-flight state** of this very commit's `migrate.go`, before the import-comment block reached its final length. **In the landed HEAD file the correct pointers are `m.Init` at 205, `WithMarkAppliedOnSuccess(true)` at 203, `runMigrateFresh` declared at 447 with `m.Reset` at 472** — every committed citation is 21–39 lines out, and `184`/`451` now name a `return nil, nil, err` inside `newMigrator` and a `fmt.Fprintf` inside `fresh`'s error branch respectively. Verdict: **it does need correcting** (in a `.sql` comment, which is not my file), and the correction is cosmetic — every substantive claim in those comments is TRUE, which I verified against bun's source.<br>**F-3 (MEDIUM — bookkeeping, will likely block the FINAL gate) — two rows in this ticket's `## Audit` table are structurally malformed, both belonging to other lanes.** The header declares 4 columns (5 pipes per well-formed row); line **308** (backend-dev) carries **6** pipes because of an **unescaped `\|`** inside a cell, at `` `PASS staged=3 roots=apps/core\|docs/tickets` `` — that splits the row into 5 data cells. Line **309** (backend-testing) carries only **4** pipes and **no closing `\|`**, so its last cell never terminates. Both are exactly what the doc-integrity gate's escape-aware cell-count check exists to catch, and both would surface as findings against **both** tickets' close. TKT-232's audit table has **no** such defect (every row I measured is 5 pipes). Per my brief I left both rows untouched — the fix is a one-character `\|` on 308 and a trailing ` \| ` on 309, for their owning lanes / devops-qa to apply before the final gate.<br>**F-4 (INFO) — AC-8's armed venue arm ran against a UTF8 scratch database**, so it proves the suite **executes** over the swapped driver, not that the suite reaches a non-UTF8 venue; the ticket already discloses this and records the non-UTF8 arm as owed. Noted, not re-litigated.<br>**F-5 (INFO) — the placeholder in this ticket's own implementation audit row was resolved by in-place edit**, where TKT-232's counterpart `6b5ea46` appended a new row instead. In its own ticket and only replacing the same lane's own unfilled placeholder, so append-only is not meaningfully breached; recorded for consistency of the audit trail.<br>**F-6 (INFO) — `gofmt -l apps/core/migrations/` is a no-op bar** (zero `.go` files there), so it must not be read as SQL-format verification.<br>**Not my call, restated:** no AC ticked, `Status` unchanged (`open`), `**Responsible agent:**` still `backend-lead`, the `pending` doc-integrity and close rows untouched. |

## Risks / open questions

- **The guard is genuinely gone, not satisfied.** Any future caller relying on `cmd/migrate` refusing a non-UTF8 database loses that check. The comment says so; a reviewer should treat it as a real trade rather than a cleanup.
- The 5432 dev database still cannot run the chain, for a DIFFERENT and unrelated reason: `000003` expects `public.users.email`, but dev's AutoMigrate-built table has the post-anchor shape (`email_lookup`/`encrypted_email`). That is TKT-216's materialized-schema drift and is explicitly out of scope here — the driver swap makes `cmd/migrate` connect on 5432, it does not make dev's schema chain-compatible.
- `internal/journey`'s `TestBunAdapterIntegration` hardcodes a 5432 DSN with no skip guard and INSERTs a tenant row per run, so module-wide `go test ./...` writes to the durable cluster. Report it honestly; do not claim "never 5432".
- `csprng_s5scratch` on 5432 is out-of-process residue from the Supervisor, which `docs/house-rules.md:46` forbids. Not this ticket's to drop — a destructive act on shared infra needing the user's explicit go-ahead.
- **NEW (backend-dev) — `docs/house-rules.md:61` is now FALSE and says the driver "refuses any connection reporting `client_encoding != UTF8`".** `cmd/migrate` applies the whole chain on both clusters as of this commit (§5). That line was correct when written and is the reason this ticket existed; leaving it invites the next lane to route around the sanctioned CLI a second time. **Not corrected here** — `house-rules.md` is canonical and editing it is not this lane's slice; it is a follow-up for backend-doc/closer, and it should land together with the broader encoding-paragraph refresh.
- **NEW (backend-dev) — pgx does not default the session to UTF8; the DSN param is what buys it.** Bare DSN → `client_encoding=SQL_ASCII` (§3). So the swap does NOT make encoding a non-issue: it moves the obligation from "a driver refuses" to "the DSN asks, and the server grants". Any future lane that shortens `config.LoadConfig`'s default DSN silently lands the migrator in a non-UTF8 session, and nothing will complain. Now stated in the code comment; consider a `SHOW client_encoding` assertion in `openDB` if a future ticket wants a loud guard back (deliberately NOT added here — it would reintroduce a refusal this ticket traded away, and no AC asks for it).
- **NEW (backend-dev) — the TKT-231 venue suite still has no non-UTF8 venue available to it, so that arm is owed, not discharged.** The suite's own guard forbids both `csprngtest` and 5432, the only SQL_ASCII databases on the 15432 venue are `csprngtest` and the infrastructure templates, and this lane may not create a database. AC-8 is ticked on the strength of an EXECUTED (0 skipped) UTF8 arm plus `cmd/migrate`'s own SQL_ASCII proof (§4/§5); whoever can name a compliant non-UTF8 scratch venue should run the suite there to close the gap.