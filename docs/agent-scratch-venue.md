# Agent scratch venue (one-shot live proofs)

> **Target state — `verify`.** This guide describes a venue model and a procedure, not a live
> venue. No cluster, VM, manifest, script, port-forward, or service exists or is created by
> this document. Every command block below is **user-run**: the operator reads it and decides
> whether to execute it. An agent may describe, review, or cite these steps; it may not carry
> them out. Source anchors for every material claim are in [Source notes](#source-notes).

> **Hard rule 5 — authorization boundary (read before any command).** House hard rule 5 forbids
> an agent from running or stopping _any_ service or process — `kubectl`, `k3d`, `k3s`, `tilt`,
> `helm`, `docker`, `packer`, `tofu`, port-forwards, build tools, or test runners — without an
> explicit, direct user instruction for that specific action
> ([house-rules.md:185](./house-rules.md#L185), [dos-and-donts.md:79](./dos-and-donts.md#L79)).
> There is no standing permission granted by this guide. **The scratch venue defines _where_
> agents work, not autonomous access to it.** A proof that needs a restart, an env change, a
> `kubectl set env`, a rebuild, or a teardown waits for the operator to run it. The scratch VM
> exists so that those user-run changes cannot disturb the durable venue; it is not a grant of
> control over either venue.

## Why two venues

The user's ruling separates two jobs that cannot safely share one cluster
([TKT-422:32-40](tickets/TKT-422-agent-scratch-venue.md#L32)):

- **Durable (`k3d-csprng`)** stays up for the operator's manual runs and smoke tests. It is the
  default dev/staging k3d cluster; its PVCs live in `infrastructure/kustomize/data` outside
  Tilt, so `tilt down` does not delete them and only `--recreate` (or deleting a PVC) destroys
  data ([local-k8s-setup-and-deploy.md:9](./local-k8s-setup-and-deploy.md#L9),
  [:54](./local-k8s-setup-and-deploy.md#L54), [:159-161](./local-k8s-setup-and-deploy.md#L159)).
  Agents do not overwrite its workloads, restart its services, or point its suites at test
  venues.
- **Scratch (one disposable single-node k3s VM)** is for agent one-shot live proofs. Env vars
  may be overridden and services restarted there without touching the operator's session. It
  is thrown away after its evidence is committed. One VM is enough: the user rejected HA and a
  two-VM host-control split, and rejected k3d as scratch because k3d _is_ the durable venue
  ([TKT-422:38](tickets/TKT-422-agent-scratch-venue.md#L38),
  [:84](tickets/TKT-422-agent-scratch-venue.md#L84)).

### Two-venue model

| Axis              | Durable — `k3d-csprng` (operator)                                                                                                                                                              | Scratch — `<scratch-cluster>` on one k3s VM (agent proofs)                           |
| ----------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Purpose           | Manual runs, smoke tests, dev/staging-shaped work                                                                                                                                              | One-shot live proofs; free env overrides and restarts                                |
| Cluster / context | k3d cluster `csprng`, context `k3d-csprng` ([setup-local.sh:209](../infrastructure/scripts/setup-local.sh#L209))                                                                               | Separate `<scratch-cluster>` / `<scratch-context>`; never the k3d context            |
| Namespace         | `csprng` ([namespace.yaml:4](../infrastructure/kustomize/infra/namespace.yaml#L4))                                                                                                             | `<scratch-namespace>`; no shared objects                                             |
| Data              | PVCs in `kustomize/data`, outside Tilt; survive `tilt down`; `--recreate` destroys ([staging guide:54](./local-k8s-setup-and-deploy.md#L54), [:153-159](./local-k8s-setup-and-deploy.md#L153)) | VM-local disks / its own PVC set; reset by recreating the VM; no durable data        |
| Host ports        | k3d load balancer maps `80:80` and `443:443` ([setup-local.sh:183-184](../infrastructure/scripts/setup-local.sh#L183))                                                                         | Non-colliding host ports only; choose around 80/443 (see config template)            |
| Registry          | In-cluster pin `10.43.109.94:5000` with a node-side mirror ([setup-local.sh:40-49](../infrastructure/scripts/setup-local.sh#L40))                                                              | `<scratch-registry-ip>` re-derived for the new cluster; **do not reuse the dev pin** |
| DB venue          | Durable Postgres on 5432, bootstrap superuser `csprng`                                                                                                                                         | Disposable `NOSUPERUSER NOBYPASSRLS` venue, never 5432                               |
| Lifecycle         | Reused indefinitely; `--recreate` is the only destructive boundary                                                                                                                             | Recreate/teardown after evidence is committed                                        |

**Diagram-lite:** operator → `k3d-csprng` (durable PVCs, 80/443, 5432) stays untouched while an
agent proof → `<scratch-context>` on one k3s VM (own PVCs, own ports, own registry, non-superuser
DB). Return-to-dev is the operator's unchanged path — re-run `setup-local.sh` or Tilt dev mode;
no scratch state feeds back into it ([staging guide:9](./local-k8s-setup-and-deploy.md#L9)).

### The same split already exists at pod granularity: `pgtest` vs durable Postgres

|              | `pgtest` (sanctioned scratch)                                                                                                                                                                                                     | Durable `postgres`                                                                                                                                                                      |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Storage      | Pod-scoped `emptyDir`; **no PVC**; pod recreate = fresh PGDATA = clean venue ([pgtest.yaml:1-20](../infrastructure/kustomize/infra/pgtest/pgtest.yaml#L1), [:120-125](../infrastructure/kustomize/infra/pgtest/pgtest.yaml#L120)) | PVC-backed; data survives `tilt down` ([house-rules.md:138-139](./house-rules.md#L138))                                                                                                 |
| Port         | **15432**, never 5432 ([house-rules.md:137](./house-rules.md#L137))                                                                                                                                                               | **5432**                                                                                                                                                                                |
| Role         | `csprngtest_app` declared `LOGIN NOSUPERUSER NOBYPASSRLS` by init SQL ([role-init.sql:24-48](../infrastructure/kustomize/infra/pgtest/role-init.sql#L24))                                                                         | Bootstrap superuser `csprng` (OID 10); cannot be demoted ([TKT-196:72-80](tickets/TKT-196-dev-db-non-superuser-role.md#L72), [:368](tickets/TKT-196-dev-db-non-superuser-role.md#L368)) |
| RLS evidence | Real: PostgreSQL evaluates policies only for a non-superuser, non-`BYPASSRLS` role ([role-init.sql:9-14](../infrastructure/kustomize/infra/pgtest/role-init.sql#L9))                                                              | Vacuous: `rolsuper = t` bypasses RLS regardless of `rolbypassrls` ([TKT-196:82-87](tickets/TKT-196-dev-db-non-superuser-role.md#L82))                                                   |

The scratch cluster is **pgtest at cluster granularity**: the same disposable, qualified-venue
idea applied to a whole k3s VM. TKT-196 is still `open`
([TKT-196:5](tickets/TKT-196-dev-db-non-superuser-role.md#L5)): the `csprng_app` role is declared
in the durable percona init SQL but the app-role swap is not complete, so durable 5432 stays a
superuser venue and is unfit for isolation proofs. Never point an isolation suite at it, and
never silently fall back from 15432 to 5432 ([TKT-267:34-35](tickets/TKT-267-per-suite-venue-isolation.md#L34),
[:44](tickets/TKT-267-per-suite-venue-isolation.md#L44)).

## Configuration template — placeholders only

No real value, token, password, or `.env` byte belongs in this guide. Fill these in locally,
outside committed files; all names below are placeholders
([TKT-422:62](tickets/TKT-422-agent-scratch-venue.md#L62),
[house-rules.md:162-163](./house-rules.md#L162)).

```text
# Scratch cluster identity — must differ from k3d-csprng
cluster name:        <scratch-cluster>
kubeconfig context:  <scratch-context>
namespace:           <scratch-namespace>

# VM (one node: k3s server + agent) — size from the local capacity estimate
VM:                  <scratch-vm-ip>          # static LAN IP, not a k3d node IP
VM sizing:           2 vCPU / 8 GiB           # per the prod capacity table
host ports:          <scratch-http-port>/<scratch-https-port>   # choose around, not on, 80/443

# Registry / mirror — re-derive for the new cluster
registry endpoint:   <scratch-registry-ip>:5000
mirror config:       <scratch-mirror-config>  # scratch-specific path, never k3d-registries.yaml

# DB venue — disposable, qualified, never the durable cluster
DB URL (test suites): <scratch-db-url>        # non-superuser role, NOBYPASSRLS, scratch DB only
RLS suite env:       CSPRNG_RLS_TEST_DATABASE_URL=<scratch-db-url>
durable fallback:    forbidden (no 5432, no csprng superuser)

# Evidence root
evidence path:       screenshots/evidence/<ticket-ID>/
```

Rules the placeholder values must respect:

- **Ports.** k3d already occupies `80:80` and `443:443` on the load balancer
  ([setup-local.sh:183-184](../infrastructure/scripts/setup-local.sh#L183)); pick scratch host
  ports that do not collide with those or with the operator's Tilt forwards.
- **Registry.** The dev pin `10.43.109.94:5000` belongs to the k3d cluster and exists because
  its node cannot resolve `*.svc.cluster.local`
  ([setup-local.sh:40-49](../infrastructure/scripts/setup-local.sh#L40),
  [staging guide:87](./local-k8s-setup-and-deploy.md#L87)). Re-derive the ClusterIP in the new
  cluster; do not reuse the dev value or the dev mirror config
  ([prod-deployment.md:159](./prod-deployment.md#L159)).
- **DB venue.** Provision a disposable non-superuser role equivalent to `csprngtest_app` —
  `LOGIN NOSUPERUSER NOBYPASSRLS` — inside the scratch cluster and point isolation suites at
  `<scratch-db-url>` only. Never 5432, never the durable `csprng` superuser, never a silent
  fallback ([role-init.sql:24-48](../infrastructure/kustomize/infra/pgtest/role-init.sql#L24),
  [house-rules.md:129-141](./house-rules.md#L129)).
- **Evidence.** Artifacts land under `screenshots/evidence/<ticket-ID>/`; that path is the narrow
  exception to "never commit binary artifacts"
  ([TKT-419:28](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L28)).
- **Capacity.** The durable k3d node and one scratch VM share an 8C/16T/32 GiB desktop; heavy
  proofs and browser smoke tests should not run at the same time
  ([TKT-422:130](tickets/TKT-422-agent-scratch-venue.md#L130),
  [prod-deployment.md:371-396](./prod-deployment.md#L371)).

## User-run spin-up — config → CLI

> **USER-RUN ONLY.** Every command in this section is for the operator. No agent executed any of
> it while writing this guide, and no agent may execute it without an explicit, per-action
> instruction (hard rule 5). The chain below is the repo's documented target pattern; none of
> these artifacts exists in-tree
> ([prod-deployment.md:72-103](./prod-deployment.md#L72)).

### 1. Packer template → golden image

The operator authors a versioned Packer template from a trusted base (ISO/cloud image), then
builds a golden VM image. Per-node differences (hostname, static IP, k3s role/token) come from
cloud-init at first boot, not from per-node image baking
([prod-deployment.md:95](./prod-deployment.md#L95),
[tech-stacks.md:152](./architecture/tech-stacks.md#L152)).

```bash
# USER-RUN (operator). Placeholder arguments only.
packer build <packer-template>        # produces the versioned golden image
```

### 2. OpenTofu config + libvirt provider → VM

Describe the single VM and its cloud-init user-data in a scratch-specific OpenTofu `.tf`, then
apply it. KVM/QEMU via libvirt is the Linux-host recommendation; the OpenTofu libvirt provider
is provider-driven and must be license-verified before use
([prod-deployment.md:101-103](./prod-deployment.md#L101)).

```bash
# USER-RUN (operator). Placeholder paths only.
tofu init
tofu apply <scratch-config-dir>       # creates the <scratch-vm-ip> VM with cloud-init user-data
```

`tofu apply` creates the VM; it does not touch the durable k3d cluster.

### 3. cloud-init → single-node k3s

The golden image's first boot installs **one** k3s node that acts as both server and agent
(single-node, no HA needed for proofs), sets the hostname and the static `<scratch-vm-ip>`, and
keeps its own local disk/PVC set. This is the upstream k3s bootstrap shape recorded as `verify`
in the prod guide; no bootstrap script exists in-tree
([prod-deployment.md:76](./prod-deployment.md#L76),
[:93](./prod-deployment.md#L93)).

### 4. kubeconfig → separate context

Export the scratch kubeconfig to a **separate** context `<scratch-context>`; never poison the
durable `k3d-csprng` current-context. The durable guide pins its own context and shares its
kubeconfig with the invoking user — scratch must not overwrite that
([staging guide:52](./local-k8s-setup-and-deploy.md#L52),
[prod-deployment.md:34](./prod-deployment.md#L34)). Before any user-run
scratch command, the operator confirms the active context is `<scratch-context>`.

### 5. Kustomize / ArgoCD → add-ons

Install ingress, registry and the scratch DB venue through Kustomize (sole dev deployer) or
ArgoCD GitOps (recommended, cleared) against `<scratch-context>`. Reuse the repo's `base` +
`infra` + overlay composition, but with scratch-specific overlay/patch values; no durable PVC,
cert, or data is shared ([tech-stacks.md:149-150](./architecture/tech-stacks.md#L149),
[prod-deployment.md:159](./prod-deployment.md#L159)).

### 6. License gates — verify, not asserted

| Tool                          | Registry status                                                                 | Anchor                                                                                                        |
| ----------------------------- | ------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| ArgoCD                        | Apache-2.0, **cleared**                                                         | [license-policy.md:175](./architecture/license-policy.md#L175)                                                |
| Kustomize                     | Apache-2.0, **cleared**                                                         | [license-policy.md:176](./architecture/license-policy.md#L176)                                                |
| Packer                        | MPL-2.0, **cleared-with-note** (weak copyleft, used unmodified)                 | [license-policy.md:177](./architecture/license-policy.md#L177)                                                |
| OpenTofu                      | Linux-2-Clause, **cleared** (Terraform BSL is rejected; Ansible needs a waiver) | [license-policy.md:178-179](./architecture/license-policy.md#L178)                                            |
| K3s / k3d                     | Apache-2.0 / MIT, **cleared**                                                   | [license-policy.md:181](./architecture/license-policy.md#L181), [:187](./architecture/license-policy.md#L187) |
| KVM/QEMU via libvirt provider | **No registry row — `verify`**                                                  | [prod-deployment.md:99-103](./prod-deployment.md#L99)                                                         |

No cleared status is asserted for the hypervisor or any OpenTofu provider: each needs a
primary-source license check and a registry row or waiver before adoption
([prod-deployment.md:99-103](./prod-deployment.md#L99),
[tech-stacks.md:152-154](./architecture/tech-stacks.md#L152)). Terraform is explicitly
rejected; do not substitute it.

## Env-override mechanism — scratch-scoped only

A proof changes env vars **only** in `<scratch-context>`, then restarts only the affected
scratch workloads. Two sanctioned mechanisms, both **user-run**:

- A scratch Kustomize overlay patch that sets the proof's env on the named scratch workloads,
  applied by the operator to `<scratch-context>` (Kustomize is the established deployer;
  [tech-stacks.md:150](./architecture/tech-stacks.md#L150)).
- `kubectl set env` against a named scratch Deployment, again by the operator after confirming
  the active context is `<scratch-context>`.

```bash
# USER-RUN (operator), only with <scratch-context> active — agents must not run this.
kubectl --context <scratch-context> -n <scratch-namespace> set env deployment/<scratch-workload> <ENV_NAME>=<placeholder>
kubectl --context <scratch-context> -n <scratch-namespace> rollout restart deployment/<scratch-workload>
```

Env names are real; values are placeholders. Sources include `ENV`/`DEBUG`, `DATABASE_URL`,
`OTEL_EXPORTER_OTLP_ENDPOINT`, `CSPRNG_TENANT_ADMIN_ASSERTION_*` and the booking-payment noop
seam in [apps/core/env.example:7-56](../apps/core/env.example#L7) and the defaults/exports in
[apps/core/scripts/dev.sh:98-151](../apps/core/scripts/dev.sh#L98); the PII read switch is a
strict `== "1"` gate in
[prod-hardening-full-stack.md:116-128](./architecture/prod-hardening-full-stack.md#L116);
the RLS venue var is `CSPRNG_RLS_TEST_DATABASE_URL`
([house-rules.md:133](./house-rules.md#L133),
[staging guide:124](./local-k8s-setup-and-deploy.md#L124)). Common proof knobs:
`CSPRNG_PII_READ_SWITCH`, `DEBUG` posture, `CSPRNG_RLS_TEST_DATABASE_URL`,
`OTEL_EXPORTER_OTLP_ENDPOINT`, and router/test flags.

**Fail-closed rules (every one is binding):**

1. No override is applied unless the operator has confirmed the active context is
   `<scratch-context>`; a mistaken `k3d-csprng` target is a stop condition, not a retry.
2. No scratch workload is pointed at durable data: no 5432, no durable PVC, no `csprng`
   superuser, no durable cert/secret. Isolation suites use `<scratch-db-url>` with a
   `NOSUPERUSER NOBYPASSRLS` role ([TKT-267:34-35](tickets/TKT-267-per-suite-venue-isolation.md#L34)).
3. No production-shaped flag set is silently left serving data. Any PII switch, DEBUG posture,
   OTLP endpoint, tenant-admin assertion, or payment-noop value used for a proof is scratch-only;
   it dies with the VM and is never copied into the durable cluster or production config
   ([prod-hardening-full-stack.md:128](./architecture/prod-hardening-full-stack.md#L128)).
4. No credential is written into a committed file; placeholders only, secret values stay in the
   operator's local environment or secret manager
   ([house-rules.md:162](./house-rules.md#L162),
   [TKT-422:62](tickets/TKT-422-agent-scratch-venue.md#L62)).

## Reset, teardown, and evidence handoff

Scratch state is disposable by design; evidence is the only thing that survives
([TKT-422:25](tickets/TKT-422-agent-scratch-venue.md#L25),
[:66](tickets/TKT-422-agent-scratch-venue.md#L66)). The workflow follows TKT-419's
one-shot protocol:

1. **Preflight before the run (user-run).** Verify the venue endpoints and create/verify the
   preflight IDs (accounts, provider and availability blocks) with explicit-column reads;
   no provisioning is allowed after the first stage begins
   ([TKT-419:70](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L70),
   [:27](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L27)). The harness precedent
   pins pgtest `:15432` only, never 5432, and tears down its proof org even on red
   ([TKT-316p:27-29](tickets/TKT-316p-live-e2e-harness.md#L27),
   [:64](tickets/TKT-316p-live-e2e-harness.md#L64)).
2. **One-shot run (user conducts; agent records).** Navigate through standard paths, execute
   stages S1→S4 in one pass with no mid-run corrections, and capture the artifact set per stage
   under `screenshots/evidence/<ticket-ID>/<stage>/`: `before.png`, `after.png`,
   `before.snapshot.txt`, `after.snapshot.txt`, `network.json`, `console.json`, `messages.txt`,
   `notes.md`, and the video-only WebM `recording.webm`
   ([TKT-419:56-67](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L56),
   [:31](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L31),
   [TKT-416g:52-54](tickets/TKT-416g-remember-me-live-proof-evidence.md#L52)). The run writes its
   one-shot execution marker into its own dated session file
   ([TKT-419:70](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L70),
   [TKT-416g:69](tickets/TKT-416g-remember-me-live-proof-evidence.md#L69)).
3. **Manifest and evidence index.** Generate `screenshots/evidence/<ticket-ID>/manifest.json`
   from the artifact raw bytes (`{path, sha256, size}`), commit artifacts plus manifest by
   explicit pathspec, and add an `## Evidence index` section to each ticket whose ACs the proof
   backs ([TKT-419:62](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L62),
   [:75](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L75),
   [TKT-416g:65](tickets/TKT-416g-remember-me-live-proof-evidence.md#L65)). Full-page PNGs are
   the default; partial captures are named and explained in `notes.md`
   ([TKT-419:64](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L64)).
4. **Reset / teardown (user-run).** For a quick reset, recreate the scratch VM from the same
   golden image (equivalent to pgtest's pod recreate: fresh PGDATA, role re-declared, clean
   venue). For teardown, the operator destroys the scratch VM and its kubeconfig context, then
   re-verifies that `k3d-csprng` is still the durable context and its PVCs are intact. Nothing
   from scratch is copied back. **Agents may not perform either action without explicit
   per-action authorization** (hard rule 5,
   [house-rules.md:185](./house-rules.md#L185)). The venue is discarded only after the evidence
   is committed — until then it is the run's only source of truth
   ([TKT-422:25](tickets/TKT-422-agent-scratch-venue.md#L25),
   [pgtest.yaml:12-17](../infrastructure/kustomize/infra/pgtest/pgtest.yaml#L12)).

## Source notes

Every material claim above maps to a file at HEAD. Path-only anchors are repo-relative;
`file:line` anchors were read directly while writing this guide. TKT-422 is the authority for
the venue model and is target-state/`verify`
([TKT-422:14-16](tickets/TKT-422-agent-scratch-venue.md#L14),
[:128-131](tickets/TKT-422-agent-scratch-venue.md#L128)).

| Note | Claim                                                                                                                                          | Source                                                                                                                                                                                                                                                                                                     |
| ---- | ---------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| N1   | Target-state guide; no live venue created; no agent permissions granted                                                                        | [TKT-422:14-16](tickets/TKT-422-agent-scratch-venue.md#L14), [:128](tickets/TKT-422-agent-scratch-venue.md#L128)                                                                                                                                                                                           |
| N2   | Hard rule 5: no agent may run/stop services or provision without explicit per-action instruction; no sudo                                      | [house-rules.md:185](./house-rules.md#L185), [:181](./house-rules.md#L181); [dos-and-donts.md:79](./dos-and-donts.md#L79); [staging guide:11](./local-k8s-setup-and-deploy.md#L11)                                                                                                                         |
| N3   | Durable cluster `csprng`, context `k3d-csprng`, namespace `csprng`, ports 80/443, registry                                                     | [setup-local.sh:51-52](../infrastructure/scripts/setup-local.sh#L51), [:53](../infrastructure/scripts/setup-local.sh#L53), [:179-185](../infrastructure/scripts/setup-local.sh#L179)                                                                                                                       |
| N4   | PVCs outside Tilt survive `tilt down`; `--recreate` is the destructive boundary                                                                | [staging guide:9](./local-k8s-setup-and-deploy.md#L9), [:54](./local-k8s-setup-and-deploy.md#L54), [:153-161](./local-k8s-setup-and-deploy.md#L153); [setup-local.sh:187-189](../infrastructure/scripts/setup-local.sh#L187)                                                                               |
| N5   | Dev registry pin `10.43.109.94:5000`, create-time-only mirror, do not reuse for a new cluster                                                  | [setup-local.sh:40-49](../infrastructure/scripts/setup-local.sh#L40); [staging guide:79](./local-k8s-setup-and-deploy.md#L79), [:87](./local-k8s-setup-and-deploy.md#L87); [prod-deployment.md:159](./prod-deployment.md#L159)                                                                             |
| N6   | pgtest is disposable: emptyDir, no PVC, pod recreate = clean venue                                                                             | [pgtest.yaml:1-20](../infrastructure/kustomize/infra/pgtest/pgtest.yaml#L1), [:120-125](../infrastructure/kustomize/infra/pgtest/pgtest.yaml#L120); [house-rules.md:138-139](./house-rules.md#L138)                                                                                                        |
| N7   | Port split 15432 scratch vs 5432 durable; name trap checked by port                                                                            | [house-rules.md:129-141](./house-rules.md#L129); [staging guide:124](./local-k8s-setup-and-deploy.md#L124)                                                                                                                                                                                                 |
| N8   | Qualified role `csprngtest_app` is `LOGIN NOSUPERUSER NOBYPASSRLS`; superusers bypass RLS                                                      | [role-init.sql:24-48](../infrastructure/kustomize/infra/pgtest/role-init.sql#L24), [:9-14](../infrastructure/kustomize/infra/pgtest/role-init.sql#L9)                                                                                                                                                      |
| N9   | Durable `csprng` is OID-10 bootstrap superuser; demotion refused; `csprng_app` declared but TKT-196 open                                       | [TKT-196:5](tickets/TKT-196-dev-db-non-superuser-role.md#L5), [:72-80](tickets/TKT-196-dev-db-non-superuser-role.md#L72), [:82-87](tickets/TKT-196-dev-db-non-superuser-role.md#L82), [:368](tickets/TKT-196-dev-db-non-superuser-role.md#L368); [ADR-052:40](./adr/ADR-052-live-session-ownership.md#L40) |
| N10  | Isolation suites: scratch 15432 only, never 5432; role flags untouchable; STOP LINE                                                            | [TKT-267:34-35](tickets/TKT-267-per-suite-venue-isolation.md#L34), [:41-44](tickets/TKT-267-per-suite-venue-isolation.md#L41)                                                                                                                                                                              |
| N11  | One-shot harness precedent: pgtest only, proof org torn down on red                                                                            | [TKT-316p:27-29](tickets/TKT-316p-live-e2e-harness.md#L27), [:64](tickets/TKT-316p-live-e2e-harness.md#L64), [:83](tickets/TKT-316p-live-e2e-harness.md#L83)                                                                                                                                               |
| N12  | Evidence convention `screenshots/evidence/<ticket-ID>/`; one-shot protocol, manifest, preflight, evidence index                                | [TKT-419:16](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L16), [:26-31](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L26), [:56-75](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L56)                                                                           |
| N13  | Next run must be one-shot (no mid-run corrections)                                                                                             | [TKT-418:109](tickets/TKT-418-live-proof-run-findings.md#L109); [TKT-419:27](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L27)                                                                                                                                                               |
| N14  | Stage artifact shape and one-shot execution marker for a child proof                                                                           | [TKT-416g:52-54](tickets/TKT-416g-remember-me-live-proof-evidence.md#L52), [:65-69](tickets/TKT-416g-remember-me-live-proof-evidence.md#L65)                                                                                                                                                               |
| N15  | Binary evidence is a narrow, path-scoped supersession of the no-binaries rule                                                                  | [TKT-419:28](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L28), [:31](tickets/TKT-419-structured-one-shot-live-proof-evidence.md#L31)                                                                                                                                                        |
| N16  | Config→CLI chain: Packer build → OpenTofu apply → cloud-init k3s join → kubeconfig → GitOps add-ons; all target/`verify`                       | [prod-deployment.md:72](./prod-deployment.md#L72), [:76](./prod-deployment.md#L76), [:93-95](./prod-deployment.md#L93)                                                                                                                                                                                     |
| N17  | Golden image from a trusted base; cloud-init carries hostname/IP/role/token                                                                    | [prod-deployment.md:95](./prod-deployment.md#L95)                                                                                                                                                                                                                                                          |
| N18  | Linux-host recommendation KVM/QEMU via libvirt; provider is separate, `verify`                                                                 | [prod-deployment.md:99-103](./prod-deployment.md#L99)                                                                                                                                                                                                                                                      |
| N19  | VM sizing 2 vCPU / 8 GiB; single-node option when HA is not needed                                                                             | [prod-deployment.md:348](./prod-deployment.md#L348), [:392-393](./prod-deployment.md#L392)                                                                                                                                                                                                                 |
| N20  | Packer cleared-with-note; OpenTofu cleared; Terraform rejected; Ansible waiver-needed; ArgoCD/Kustomize/K3s/k3d cleared                        | [license-policy.md:175-181](./architecture/license-policy.md#L175), [:187](./architecture/license-policy.md#L187); [license-policy.md:178-180](./architecture/license-policy.md#L178)                                                                                                                      |
| N21  | GitOps ArgoCD recommended; Kustomize sole dev deployer; Packer recommended; OpenTofu recommended                                               | [tech-stacks.md:149-154](./architecture/tech-stacks.md#L149)                                                                                                                                                                                                                                               |
| N22  | Env names and POSTURE: `DEBUG`, `DATABASE_URL`, OTLP endpoint, tenant-admin assertion, booking noop; PII switch strict `== "1"`; RLS venue var | [apps/core/env.example:7-56](../apps/core/env.example#L7); [apps/core/scripts/dev.sh:98-151](../apps/core/scripts/dev.sh#L98); [prod-hardening-full-stack.md:116-128](./architecture/prod-hardening-full-stack.md#L116); [house-rules.md:133](./house-rules.md#L133)                                       |
| N23  | Durable context pin vs separate kubeconfig                                                                                                     | [staging guide:52](./local-k8s-setup-and-deploy.md#L52); [prod-deployment.md:34](./prod-deployment.md#L34)                                                                                                                                                                                                 |
| N24  | Capacity budget 8C/16T/32 GiB; both venues coexist with care                                                                                   | [TKT-422:130](tickets/TKT-422-agent-scratch-venue.md#L130); [prod-deployment.md:371-396](./prod-deployment.md#L371)                                                                                                                                                                                        |
| N25  | No secrets in committed files; placeholders only                                                                                               | [house-rules.md:162-163](./house-rules.md#L162); [TKT-422:62](tickets/TKT-422-agent-scratch-venue.md#L62)                                                                                                                                                                                                  |
| N26  | Durable/staging guide and TKT-386 own the durable venue; this ticket owns only the scratch guide                                               | [staging guide:3-5](./local-k8s-setup-and-deploy.md#L3); [TKT-386:20](tickets/TKT-386-staging-mode-tilt-setup-local.md#L20); [TKT-422:52-56](tickets/TKT-422-agent-scratch-venue.md#L52)                                                                                                                   |
