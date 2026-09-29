# Ticket: In-cluster CI runner — a k8s Job + CronJob that runs the repo's gates

- **Type:** feature
- **Tags:** devops, security, process
- **Status:** open
- **Responsible agent:** devops-ci
- **Created:** 2026-09-30
- **Linked sessions:** `docs/sessions/2026-09-30.md`
- **Refs:** TKT-172 (`docs/tickets/TKT-172-nx-executors-and-ci.md` — **discharges AC `:55`**, _"A CI workflow runs the affected graph on push/PR and reports results"_; do not duplicate its executor work), TKT-194 (`docs/tickets/TKT-194-rls-tenant-isolation-red.md` — owns `apps/core/internal/db/rls_integration_test.go`, the file whose venue requirement forces the Postgres provisioning in Scope), TKT-196 (`docs/tickets/TKT-196-dev-db-non-superuser-role.md` — the dev app-role ticket; **coordinate, do not duplicate** the role shape), `docs/architecture/license-policy.md` (the pre-adoption gate this ticket rules on)

## Goal

A Kubernetes `Job` (on-demand) and a `CronJob` (scheduled) exist in the `csprng` namespace that
clone the repo, obtain a CI image, and run the repo's gates — `core:test` and `go vet` — so a red
lands **without a human remembering to look**. The Job is **green on the current tree and provably
red when the tree is broken**, the source it builds is the git clone rather than the host's 21G
working tree, DB credentials arrive from a Kubernetes Secret and never appear in a log, and neither
the host Docker daemon nor `sudo` is on the critical path. This is the implementation path for
TKT-172's AC `:55`, which is the largest remaining hole in the workspace: there is **no CI at
all** (no `.github/workflows/`) and a green `core:test` is enforced by convention only.

## Background / context

TKT-172 increment 1 (`7a90b97`, plus `d1117fc`, `9941135`, `16f6261`) turned `core:test` from
`nx:noop` into a real, hermetic, green gate — `npx nx run core:test` → exit 0, 21 packages ok,
`go vet ./...` → exit 0. It left TKT-172 AC `:53` at **1 of 5** and AC `:55` untouched, with that
ticket stating plainly that until AC `:55` lands the gate "is a convention".

**Everything in this section was measured on the dev cluster and the repo on 2026-09-30, not
assumed.** Items tagged `verify` were not independently re-measured while writing the ticket.

### The cluster

- k3d, single node `k3d-csprng-server-0`, Kubernetes **v1.31.5+k3s1**, container runtime
  **containerd 1.7.23-k3s2**. `kubectl`, `k3d`, `minikube`, `helm`, `tilt` are present.
- **The host Docker socket is DOWN** — `/run/user/1001/docker.sock` is missing. Any design that
  reaches for the host daemon is dead on arrival today, and would be a hidden dependency even on a
  day it happens to be up.
- The node has **`ctr`** (containerd's CLI) but **no `nerdctl` and no `buildctl`**. This is the
  single biggest design constraint on the ticket: with the host daemon down, `ctr` is the only
  image-manipulation surface on the node, and `ctr` cannot build an image from a `Dockerfile`.
- Egress works: `registry.npmjs.org=200`, `proxy.golang.org=200`, `github.com=200`. The node can
  pull and run images (`alpine:3.20` pulled and ran). A Job can therefore clone and a Job can pull —
  a runner is feasible; only the **build** step is constrained.
- Namespace `csprng` (age 23d) already runs the local infra: Postgres (Percona Operator) at
  `postgres.csprng.svc.cluster.local:5432`, valkey, openbao, nats, seaweedfs, temporal, grafana.
  **Postgres requires a password** — a client with none gets `fe_sendauth: no password supplied`.
  Secrets `pgadmin-secret` and `postgres-tls` exist.
- **Pre-existing unhealthy workloads:** `loki-0`, `mimir-5d54b9f77b-n8ndm` (~175 restarts) and
  `temporal-frontend-0` (~175 restarts) are in `CrashLoopBackOff`; `temporal-history-0`,
  `temporal-matching-0` and `temporal-worker-0` are stuck at `Init:0/1`. **Out of scope** — this
  ticket neither fixes nor depends on them, and the runner must be built so that none of them is a
  precondition for a verdict (see Risks).

### The source and the toolchains

- git clone is **47M**; tracked source is **22M**. The **21G** working tree is gitignored build
  output (`apps/parser/target` alone is 2.7G) and **never needs to travel to a runner**.
- `apps/core/go.mod` declares **`go 1.26.0`**; the host has go1.27.1. Node is v22.22.0.
  `package.json` declares **no `engines`** and **no `packageManager`**, so the lockfile — not a
  declared engine — decides the package manager.
- `infrastructure/kustomize/base/` holds the deploy manifests (`core.yaml`, `gateway.yaml`,
  `signal.yaml`, `ai.yaml`, `ops.yaml`, `valkey.yaml`, `namespace.yaml`, `kustomization.yaml`);
  `infrastructure/helm/` holds values files; `infrastructure/dockerfiles/` holds the per-service
  Dockerfiles. `core.Dockerfile` builds with **`golang:1.23-alpine`**, which is **older than the
  `go 1.26.0` directive** — pre-existing drift the runner inherits and must not paper over.
- There is **no `.github/workflows/`**. The only in-cluster one-shot precedent is the Temporal `Job`
  set (`infrastructure/kustomize/infra/temporal/job-schema-setup.yaml`, `job-namespace-setup.yaml`,
  `job-namespace.yaml`) — a pattern to follow, not a system to extend.

### The venue constraint that makes this harder than a `kubectl apply`

`internal/db`'s RLS lane **refuses to run** without a named, qualified venue. Since TKT-194 removed
the default venue, a bare `go test ./...` is **exit 1 on any machine**: four RLS tests fail with
`no RLS venue named — refusing to run, and NOTHING was applied`. A qualified venue needs a role
that is `NOSUPERUSER`, not `BYPASSRLS`, and **owns** its database — PostgreSQL evaluates no policy
for a superuser or a bypass role, so a stock dev superuser connection can never be qualified.
`apps/core/scripts/provision-rls-venue.sh` (from `7a90b97`) is CREATE-only, idempotent, and
reserved-name-guarded; it is the thing the runner must **reuse** rather than reinvent. Two measured
facts constrain it in-cluster, and both are load-bearing:

1. The role is created with **no password**, because the host dev venue authenticates by trust.
   The in-cluster Postgres **requires a password** (`fe_sendauth: no password supplied`), so an
   in-cluster venue needs a credential the current script has no way to set. Without it,
   provisioning can look green while the lane is still red — the exact false-assurance shape this
   area of work exists to prevent.
2. Provisioning needs an **admin** DSN to create a role and a database, and that DSN carries the
   cluster's real credential, so it is a Secret-handling concern, not just a config concern.

### Why not a CI system

Adopting Tekton, Woodpecker, Drone, GitLab CI or Jenkins means adopting a new third-party project:
a license-gate review under `docs/architecture/license-policy.md`, a registry row, a security
review of a new control plane, and an operator-facing CRD/controller surface to keep alive — all to
run **one working gate**. That is a far larger build than the thing it runs, and the license gate
alone makes it a different ticket. The user chose the in-cluster Job explicitly. This ticket
therefore **adopts no new third-party tool, CI system, or runtime**, and records that ruling rather
than leaving it implied.

## Scope

- In scope:
  - A `Job` manifest (own file under `infrastructure/kustomize/`) that clones the repo, obtains a CI
    image, runs the repo's gates, and **propagates a non-zero exit on failure**.
  - A `CronJob` wrapping the same gate body on a schedule, with `concurrencyPolicy` and
    `startingDeadlineSeconds` set so a hung run cannot stack up or silently skip.
  - **The image build story, decided and recorded** — the node has `ctr` but no `nerdctl`/
    `buildctl`, and the host daemon is down (Decision log, row 3).
  - **The qualified venue**, provisioned in the in-cluster Postgres by reusing
    `apps/core/scripts/provision-rls-venue.sh` with a password-bearing role, so the RLS lane is
    actually armed rather than skipped or vacuously green.
  - **Secret handling**: the admin DSN and the venue credential read from a Kubernetes Secret via
    `env`/`valueFrom` only — never hardcoded, never printed. Verified by reading the Job's logs for
    the credential value, not by inspecting the manifest and assuming.
  - **Hermeticity**: the source under test is the git clone at a recorded ref; the gate runs in a
    scrubbed environment; a host-local untracked file (e.g. an `apps/*/.env`) cannot change the
    verdict.
  - A **first proof that is green-then-deliberately-red**, with both runs' output recorded.
  - A runbook: run the Job on demand, read a red, re-run after a fix.
- Out of scope / non-goals:
  - **Adopting a CI system** — Tekton, Woodpecker, Drone, GitLab CI, Jenkins, or any other. That
    path needs its own license-gated ticket (research → registry row → security review → adopt); it
    is not smuggled in here as "just a Helm chart".
  - **Fixing the CrashLooping workloads** — `loki-0`, `mimir-5d54b9f77b-n8ndm`,
    `temporal-frontend-0`, and the `temporal-history-0` / `temporal-matching-0` /
    `temporal-worker-0` pods stuck at `Init:0/1`. Pre-existing; the runner must simply not depend
    on any of them.
  - **The shared `csprng` and `csprngtest` databases.** The runner provisions its own venue, and
    the reserved-name guard in `provision-rls-venue.sh` keeps it away from both.
  - **`apps/core/internal/db/rls_integration_test.go`** — owned by **TKT-194**. This ticket reads
    its venue contract and satisfies it from outside; it does not edit the file.
  - **The other four TKT-172 AC `:53` targets** (`core:build`, `core:lint`, `signal:test`,
    `signal:build`) and the `buf` gate (AC `:54`). TKT-172 owns them; the runner executes whatever is
    real on the day it runs and **fails loudly on a target that is still `nx:noop`**.
  - **Fixing `core.Dockerfile`'s `golang:1.23-alpine` vs `go 1.26.0` drift.** Recorded as a finding
    for the Dockerfile's owner; the runner's own image is specified independently and correctly.
  - **A push/PR webhook trigger.** The trigger surface is `kubectl create job` plus the CronJob;
    wiring a webhook needs a remote the repo does not have and is the remaining half of TKT-172
    AC `:55`.
  - **Host-side `sudo` steps of any kind.** If a step ever needs elevation it is written into
    `/tmp/opencode/run-as-user.sh` and handed to the user to run.

## Plan

1. **Decide and write down the image build story** (Decision log, row 3) before writing any YAML —
   every later step depends on it, and the constraint is real: `ctr` on the node, no
   `nerdctl`/`buildctl`, host daemon down. Discovering it halfway through step 4 is how this ticket
   turns into a yak-shave.
2. **Land the CI image** as a committed, reproducible build context under
   `infrastructure/dockerfiles/` — Go toolchain at or above the `go 1.26.0` directive, plus `psql`,
   `git`, and the Nx/pnpm toolchain the gates need — and show it builds reproducibly on a cold
   cache.
3. **Land the venue provisioning**: reuse `apps/core/scripts/provision-rls-venue.sh` with a
   password-bearing in-cluster role, **coordinate the role shape with TKT-196 rather than declaring
   a second one**, and confirm the RLS lane is armed and passing.
4. **Land the `Job`**: clone → obtain image → run gates → non-zero exit on failure. Record the clone
   ref, the image digest, and the exact gate commands.
5. **First proof — green, then deliberately red.** Record the green run on the current tree. Then
   break something the runner actually depends on (a deliberately failing test in a scratch branch, or
   a gate command pointed at a target that is still `nx:noop`), record the Job going red with the
   failure **named in the output**, and revert. A runner that has never been observed failing is
   not a gate — this is the same bar TKT-172 AC `:53` set, which is why it is AC `:1` here.
6. **Land the `CronJob`** on the same gate body, with `concurrencyPolicy` and a deadline.
7. **Secrets pass**: Secret-backed DSNs via `valueFrom`, no hardcoded credential, no password in any
   log line.
8. **Hermeticity pass**: prove a host-local untracked `apps/*/.env` cannot change the verdict. This
   exact defect was found and fixed in `7a90b97` and must not silently return; the in-cluster runner
   is a second, independent opportunity for it to reappear, and the clone's lack of any `.env` is
   the structural reason it cannot.
9. **Runbook, then close**: document run-on-demand, read-a-red and re-run, then hand the ticket to
   `devops-ci` for close with the commit SHA recorded.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-30 | **An in-cluster `Job` + `CronJob`; do NOT adopt a CI system (Tekton / Woodpecker / Drone / GitLab CI / Jenkins).** | What is missing is a gate that runs unattended, and one working gate already exists (`core:test`, green in `7a90b97`). Adopting any of those systems means adopting a new third-party project: a license-gate review under `docs/architecture/license-policy.md`, a registry row, a security review of a new control plane, and a CRD/controller surface an operator must keep alive — all to run the single gate we already have working. The build is larger than the thing it runs, and the license gate alone makes it a different ticket. The user chose this explicitly. | **Tekton** (rejected: Apache-2.0, but a control plane plus CRDs plus a webhook — the largest adoption in this list, for one gate). **Woodpecker** (rejected: Apache-2.0, but an agent/CLI architecture plus a server to operate; same objection). **Drone** (rejected: Apache-2.0, but a server + runner-agent split to operate). **GitLab CI / Jenkins** (rejected: neither is local-first, and both are platform migrations rather than a runner). **Do nothing and rely on convention** (rejected: that is the status quo AC `:55` exists to end, and it is how the `group.proto:85` missing import and TKT-153's `DATE`-as-`string` scan bug survived undetected in the first place). |
| 2026-09-30 | **The source of truth under test is the git clone at a recorded ref — never the host's 21G working tree.** | The working tree is 21G of which only **22M** is tracked source; the rest is gitignored build output (`apps/parser/target` alone is 2.7G). Transferring it would be slow, would carry state the gate is not entitled to see, and would make the verdict a property of one developer's disk. The clone is 47M including `.git`, is reproducible from a ref anyone can name, and — decisively — **cannot contain an untracked local file**. That last point is not hygiene: a host-local `apps/*/.env` changed `core:test`'s verdict in a real run, was found and fixed in `7a90b97`, and the clone is the structural reason it cannot recur rather than merely being unlikely to. | **Copy the working tree into the runner** (rejected: 21G of build output, non-reproducible, and it re-opens the `.env` class of defect the fix just closed). **Build from a host-side `docker build` context** (rejected: requires the host daemon, which is down). **Run the gates on the host and copy only the result** (rejected: not a runner — the point is that the gate executes somewhere that is not the developer's machine). **`rsync` a subset of the tree** (rejected: "which subset" is an unstated judgement about what matters, and the omission is invisible in the result). |
| 2026-09-30 | **Image build: the CI image is built OFF-cluster by a builder that already exists, then loaded into the node's containerd and pinned by digest. The in-cluster Job does NOT build.** | The node has **`ctr` but no `nerdctl` and no `buildctl`**, and the **host Docker socket is down**. That combination removes every in-cluster build path that would not require a new tool: `ctr` pulls and runs but cannot build from a `Dockerfile`; `nerdctl` and BuildKit are both **new third-party tools**, which is precisely the adoption this ticket's first decision rules out; and a pod mounting `/run/containerd/container.sock` to build in place is a privileged, host-coupled path in a namespace that also holds Postgres credentials. So the build is decoupled from the run: build elsewhere, load into containerd, run by digest. This keeps the runner hermetic, host-daemon-free **at run time**, and tool-neutral. The cost is real and is recorded rather than buried: **the first build needs a builder that this cluster does not have**, so Plan step 2 has a named external prerequisite and the load path is a documented, reproducible command rather than an assumption. | **`nerdctl` + BuildKit in-cluster** (rejected: two new third-party tools → license gate → the exact adoption ruled out in row 1; also needs a privileged containerd-socket mount). **`ctr` building directly** (rejected: `ctr` has no Dockerfile build capability — that is the measured constraint, not an oversight in this plan). **`kaniko` or `buildkit` as an in-cluster build Job** (rejected: a new third-party tool plus a privileged-namespace footprint; it needs its own license-gated ticket if it is ever wanted). **`docker build` on the host at Job time** (rejected: the host daemon is **down**, and a gate that depends on the host daemon is not a gate). **`k3d image import` from the host** (rejected: same host-daemon dependency; it is a *load* mechanism, not a build). **Run the gates inside an existing app image** (rejected: `core.Dockerfile` builds with `golang:1.23-alpine`, **older than the `go 1.26.0` directive**, so it may not even compile the tree; and a service image is not a CI image — it has no `psql`, no Nx toolchain, and its entrypoint is the service). |
| 2026-09-30 | **The runner provisions its OWN qualified venue in the in-cluster Postgres, reusing `apps/core/scripts/provision-rls-venue.sh`, and never touches `csprng` or `csprngtest`.** | Since TKT-194 removed the default venue, `internal/db`'s RLS lane **refuses to run** without a named, qualified venue, so a runner that does not provision one cannot be green at all. Worse, a runner that provisions an *unqualified* one would be green **for the wrong reason** — the false-assurance shape this whole area of work exists to prevent. The existing script is already the right shape: CREATE-only (no `DROP`/`TRUNCATE`/`ALTER`/`DELETE`/`grant`/`revoke`), idempotent, and reserved-name-guarded against `csprng csprngtest postgres temporal temporal_visibility template0 template1`. Reuse beats a second implementation, and the reserved-name guard is what makes "never destructive" true by construction. The one thing it must gain is a **password**, because the in-cluster server rejects passwordless auth. | **Point the runner at the shared `csprngtest`** (rejected: a shared database — explicitly out of scope, and a gate that mutates shared state is not a gate). **Connect as the `csprng` superuser** (rejected: PostgreSQL evaluates no policy for a superuser, so the venue can never be qualified and the RLS lane refuses or skips — a green that means nothing). **Write a runner-specific provisioning script** (rejected: a second implementation of create-only role+database provisioning is how two implementations end up disagreeing about the reserved-name guard). **Set `CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE=1` to make it green** (rejected: that converts four FAILs into four SKIPs — a documented opt-in that turns a refusal into a pass, and the exact bypass TKT-194/TKT-195 B4 exist to close). **Set `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL` without a real venue** (rejected: arms the lane against a venue that does not exist, so the failure surfaces as a connection error rather than a venue diagnosis). |
| 2026-09-30 | **DB credentials come from a Kubernetes Secret via `valueFrom` only, and redaction is verified against the Job's own logs — never hardcoded, never printed.** | The in-cluster Postgres requires a password, so a DSN with a credential is on the Job's critical path; and `provision-rls-venue.sh` already goes to real trouble to keep the admin password out of `argv` (`PGPASSWORD` exported from the environment, `psql` invoked with no connection arguments). That discipline must survive the move into a pod, where a manifest mistake or an `echo` in a script is one `kubectl describe` away from being printed. The named threat is not hypothetical: `docs/tickets/README.md` and TKT-196 both record credential-equivalent artifacts that nearly landed in git, and TKT-196's `globals.sql` SCRAM verifier is stored outside the repo **specifically** so a later session does not helpfully commit it. | **Put the DSN in the manifest as a literal** (rejected: a committed credential; house rules forbid it outright). **Put the DSN in a ConfigMap** (rejected: ConfigMaps are not secret-bearing and are readable by anything that can read the namespace). **Pass the password as a `psql` command-line argument** (rejected: it lands in `argv` and is visible to any process on the node — the script's header already documents why it does not do this). **Rely on trust auth as the dev venue does** (rejected: measured — the in-cluster server answers `fe_sendauth: no password supplied`). **Assume redaction because the code path looks careful** (rejected: redaction is a claim about output, and only reading the logs tests it). |
| 2026-09-30 | **License review is recorded, and the ruling is that no new third-party tool is adopted — so the pre-adoption gate in `docs/architecture/license-policy.md` is not triggered.** | The policy's rule is that no new tool, infra or runtime is adopted until its license is verified against a primary source and recorded as GREEN/YELLOW/ORANGE-with-waiver. The tempting reading is that a "CI runner" is a new tool needing a registry row. It is not: this ticket adds **no** CI system, no build controller, and no new runtime. What it adds is Kubernetes `Job`/`CronJob` manifests — the same primitives the repo already uses for the Temporal setup Jobs — plus a base image. Base images used: a **Go toolchain image at or above the `go 1.26.0` directive** (Go itself is BSD-3-Clause-style, already a cleared row in the registry) and a **PostgreSQL client** for `psql` (PostgreSQL Licence, already cleared). Both are already-cleared rows, so the policy's gate is not re-triggered, and this ticket adds **no registry row**. The absent-`engines`/absent-`packageManager` fact in `package.json` is recorded here too: the lockfile decides the package manager, which is a reproducibility input for the image, not a license question. | **Adding a CI-system row to the registry and adopting it** (rejected: the adoption this ticket exists to avoid). **Adopting `nerdctl`/BuildKit and filing the license row** (rejected: two tools for a build step that can be done off-cluster). **Leaving the license question unstated** (rejected: a reader cannot tell whether the gate was passed or forgotten, and "no row needed" is exactly the kind of conclusion that needs a recorded reason). **Assuming a base image's license from its name** (rejected: the policy requires a primary source; here no new claim is made because the components are already-cleared rows, which is a stronger position than a fresh unverified assertion). |

## Acceptance criteria

- [ ] **A `Job` runs the repo's gates and propagates a non-zero exit on failure.** Proven by a
      **deliberate-red run**: the Job goes red, the failing test or gate is **named in the output**,
      and the Job's exit status is non-zero — not a warning, not a retry, not a `continueOnError`.
      A runner that cannot be shown failing is not a gate, and this is the same bar TKT-172 AC
      `:53` set.
- [ ] **Green on the current tree, and the gates actually execute** — not skipped, not vacuously
      green, no `continueOnError`, no "tests disabled" branch. The RLS lane is **armed and passing
      against a qualified venue**: a `NOSUPERUSER NOBYPASSRLS` role that **owns** its database,
      provisioned by the runner in the in-cluster Postgres (not assumed, not borrowed).
      `CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE` is never set by the runner.
- [ ] **A `CronJob` runs the same gate body on a schedule**, with `concurrencyPolicy` and a
      `startingDeadlineSeconds` set, so a hung run cannot stack or silently skip. At least one
      scheduled run is observed, and its result is recorded.
- [ ] **Hermetic and reproducible**: the source under test is the git clone at a recorded ref, not
      the host's 21G working tree. A host-local untracked file (e.g. an `apps/*/.env`) **provably
      cannot change the verdict** — demonstrated, not argued. This exact defect was found and fixed
      in `7a90b97` and must not silently return.
- [ ] **The host Docker daemon is not on the critical path**, and **no step requires `sudo`**. The
      runbook is executable end to end by a user with no elevated access; any step that ever needs
      elevation is handed to the user via `/tmp/opencode/run-as-user.sh` and is not a gate
      precondition.
- [ ] **Secrets handled correctly**: the admin DSN and the venue credential come from a Kubernetes
      Secret via `valueFrom` only. No credential is hardcoded in any manifest, script, or ticket.
      **No password appears in any log line** — verified by reading the Job's logs for the
      credential value, not by reading the manifest. This is a named security requirement.
- [ ] **The image build story is decided and recorded in the Decision log** with the reasoning and
      the rejected alternatives named, given `ctr`-without-`nerdctl`/`buildctl` and the host daemon
      being down. Any new tool the story would need is either avoided or gated behind its own
      license-reviewed ticket.
- [ ] **License review is recorded per `docs/architecture/license-policy.md`**: the ruling is that
      no new third-party tool, CI system, or runtime is adopted, the policy's pre-adoption gate is
      therefore not triggered, and the base images used are named.
- [ ] **The `Job` fails loudly on a target that is still `nx:noop`** rather than reporting a green
      it did not earn. `core:build`, `core:lint`, `signal:*` and `buf` remain TKT-172's
      (`7a90b97` delivered 1 of 5 AC `:53` targets) — the runner does not paper over them.
- [ ] **Out-of-scope items are not touched**: no CI system adopted; the CrashLooping
      `loki`/`mimir`/`temporal` pods unchanged; the shared `csprng` and `csprngtest` databases
      untouched; `apps/core/internal/db/rls_integration_test.go` has a **zero-byte diff**
      (TKT-194's file).
- [ ] **TKT-172 AC `:55` is updated to reference this ticket's implementation** rather than being
      satisfied twice — no duplicated AC, no two tickets claiming the same gate.

## Verification

No gate has been run yet — this section is the record to fill in, with **commands and observed
output**, not narrative. Each row is a required proof, not a checklist item.

| Check | Command / method | Result to record |
| ----- | ---------------- | ---------------- |
| Green on current tree | `kubectl -n csprng create job --from=cronjob/csprng-ci ci-proof-<n>` then `kubectl -n csprng logs job/ci-proof-<n>` | exit 0, every package `ok`, 0 `FAIL`, the RLS lane running (not `SKIP`) |
| **Deliberately red** | introduce a failing test on a scratch branch, re-run, observe, revert | Job exit non-zero, the failure **named**, `kubectl get job` shows `Failed` |
| Target-still-noop guard | point a gate command at a target that is still `nx:noop` | Job **fails loudly**; no green is reported for a target that ran nothing |
| RLS lane armed | the run's own output + `psql` against the runner's venue | venue is `NOSUPERUSER` / `NOBYPASSRLS` and **owns** its database; `rolsuper = f`, `rolbypassrls = f`; lane reports pass, not skip |
| Venue idempotency | two consecutive runs | `created=0 found=2` on the second; no second role or database created |
| Reserved-name guard | the script's guard, plus a run with `CSPRNG_RLS_TEST_DATABASE=csprngtest` | refuses; `csprng` and `csprngtest` never created or written |
| CronJob fires | `kubectl -n csprng get cronjob` over a schedule window | a `Job` appears on schedule; `concurrencyPolicy` honoured; a hung run does not stack |
| **Hermeticity** | place a hostile untracked `apps/core/.env` on the host, re-run | verdict **unchanged** — the clone cannot see it |
| **Secrets** | `kubectl -n csprng logs job/…` and `kubectl -n csprng get secret … -o yaml`, read in full | the credential value appears in **no** log line and in no committed file |
| No host-daemon dependency | run the runbook with the host socket still down | the gate runs to a verdict |
| No `sudo` | read the runbook | no elevated command on the critical path; any that exists is in `/tmp/opencode/run-as-user.sh` |
| License review | read the Decision log row + `docs/architecture/license-policy.md` | no new tool adopted; base images named; no registry row required |
| Out-of-scope untouched | `git diff HEAD -- apps/core/internal/db/rls_integration_test.go`; `kubectl -n csprng get pods` | **0 bytes**; loki/mimir/temporal pod states unchanged from the 2026-09-30 baseline |
| TKT-172 cross-link | read TKT-172 AC `:55` | references TKT-199; not satisfied twice |

TKT-172's own gate record is the precedent for the shape of this table: it records `exit 0`,
`exit 1`, and the **named** failure rather than asserting that a gate "works".

## Risks / open questions

- **Node stability is a real risk, not a footnote.** `mimir-5d54b9f77b-n8ndm` and
  `temporal-frontend-0` are at ~175 restarts and `loki-0` is CrashLooping, with three more
  `temporal-*` pods stuck at `Init:0/1`. A build-and-test Job is memory- and CPU-hungry, and a
  single-node k3d cluster has nowhere to shed that load. **Mitigation:** resource `limits` and
  `requests` on the Job, `activeDeadlineSeconds` so a wedged run is killed rather than left
  consuming the node, and a gate that runs **one** target at a time rather than the whole graph.
  **Trigger for escalation:** if Job runs start `OOMKilled` or `Evicted`, this stops being a runner
  problem and becomes a node-capacity problem owned elsewhere. These pods are **out of scope** — the
  runner is built so that none of them is a precondition for a verdict.
- **Cold-cache image pulls and registry rate limits.** The node's cache is cold for a new CI image,
  and a Go toolchain plus the Nx/pnpm dependency tree is a large pull. Anonymous Docker Hub rate
  limits apply. **Mitigation:** pin the base image **by digest**, load the built CI image into
  containerd once (Decision log row 3) so the Job's steady-state pulls are Go module and npm
  fetches rather than image layers, and give the Job a generous `timeoutSeconds`.
- **A 22M source tree plus a full toolchain build will be slower than the host.** The host has
  go1.27.1, a warm module cache, and a warm Nx cache. In-cluster the first run pays a full compile
  and module download. **This is a property of the gate being honest, not a defect** — a runner
  that inherited the host's caches would not be measuring the committed tree. Budget accordingly
  and do not "optimise" it by sharing the host's caches.
- **The verdict depends on in-cluster Postgres health.** The RLS lane's venue lives in the same
  Postgres the runner talks to. If Postgres is unhealthy, the gate goes red for an
  infrastructure reason — which is the **correct** direction (a gate that goes green because it
  could not reach its venue is the failure mode this ticket exists to prevent), but it must be
  distinguishable in the output from a real test failure. The provisioning script's
  `VENUE PROVISIONING DID NOT COMPLETE` banner and the lane's own `no RLS venue named` refusal are
  the two shapes to preserve; neither may be swallowed.
- **The build has a named external prerequisite.** The CI image is built off-cluster and loaded
  into containerd (Decision log row 3), so the first build needs a builder this cluster does not
  have. **If the developer's host daemon stays down**, the load path is blocked and Plan step 2
  cannot complete. Open question: is a `nerdctl`/BuildKit install acceptable *as a separate,
  license-gated ticket*? It is not acceptable inside this one.
- **`core.Dockerfile` builds with `golang:1.23-alpine`, older than the `go 1.26.0` directive.** A
  pre-existing drift, out of scope here, but it means the runner's CI image must specify its own
  toolchain version rather than deriving it from the service Dockerfiles — and whoever owns
  `core.Dockerfile` has a real (separate) bug.
- **`package.json` declares no `engines` and no `packageManager`,** so the image's package-manager
  choice is pinned by lockfile inspection rather than by a declaration. A future upstream lockfile
  change could change the tool silently. Worth an `engines` entry in the slice that owns the
  workspace manifest.
- **A CronJob green is not the same as a reviewed gate.** A scheduled run can be green on a branch
  nobody intended. The runbook must say which ref a scheduled run tests (default: the default
  branch), and the Job's output must name the ref — otherwise a green CronJob is a signal with no
  referent.
- **The webhook half of TKT-172 AC `:55` remains open.** `kubectl create job` + CronJob is the
  trigger surface; a push/PR trigger needs a remote the repo does not have. This ticket does not
  close that, and its index row must not imply otherwise.
