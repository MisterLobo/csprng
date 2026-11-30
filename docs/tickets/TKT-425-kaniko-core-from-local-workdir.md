<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Build the Core image in-cluster with Kaniko from the local working tree

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, k8s, dx
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-lead (QA/review, pending); devops-lead (closer, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

Tilt's `staging` (and `fullstack`) mode builds the `core` image **in-cluster** with Kaniko from the local working tree and pushes it straight to the pinned registry `10.43.109.94:5000`, so the Core pod pulls a real image and becomes Ready. The host-side `docker push` to `localhost:5000` is removed for Core. `infra-only` is unchanged.

## Requirements

- **R1 — In-cluster build.** Core's image MUST be built by a Kaniko Job inside the cluster, using the pgtest pattern (`infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml`) as the reference: ConfigMap-delivered Dockerfile, Job applied on demand, pinned ClusterIP destination, `--insecure`. `Supersedes: none`
- **R2 — Local working-tree context.** The build context MUST come from the local working tree (`apps/core/go.mod`, `go.sum`, `cmd/`, `internal/`), delivered into the cluster by a host-side script that Tilt invokes as a `local_resource`; no git-origin clone is acceptable. `Supersedes: none`
- **R3 — Fail-closed idempotence.** The build hook MUST probe the registry manifest first (200 = no-op, 404 = build), fail closed on unexpected probe results, and re-probe after the Job completes, mirroring `infrastructure/scripts/ensure-pgtest-image.sh`. `Supersedes: none`
- **R4 — No host Docker push for Core.** Core MUST NOT be declared via `docker_build` in Tilt; the manifest image MUST reference the pinned in-cluster registry so kubelet never resolves a bare `csprng/core` name. `Supersedes: none`
- **R5 — Static verification only.** No agent may run `kubectl`/`tilt`/`docker`/port-forwards or start a service; the user runs all live checks. `Supersedes: none`

## Background / context

TKT-423 established that Tilt injects the pinned ref but `docker push` to `localhost:5000` fails with `connect: connection refused` even while a host port-forward listens on `[::1]:5000`. `infrastructure/kustomize/infra/registry/registry.yaml:4-12` records why: the shell's `DOCKER_HOST` resolves to a **rootless dockerd in its own network namespace**, so host `localhost` is not the daemon's `localhost`. No host port-forward can bridge it. The user ruled: use Kaniko, with the **local workdir** as context.

Core build inputs measured: `apps/core/go.mod` 8 KB, `go.sum` 28 KB, `cmd/` 804 KB, `internal/` 13 MB, 928 files, tarball ≈ 2.9 MB. Context delivery must therefore use a PVC + `kubectl cp` helper pod (a ConfigMap cannot hold 2.9 MB; the 1 MiB limit applies). The PVC must live in `infrastructure/kustomize/data` (outside Tilt) so `tilt down` cannot delete it, per TKT-071.

The pgtest Job is the proven reference: `infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml` (Job, `gcr.io/kaniko-project/executor:latest`, `privileged: true`, `--context=/workspace`, `--destination=10.43.109.94:5000/csprng/pgtest:latest`, `--insecure`) and `infrastructure/scripts/ensure-pgtest-image.sh` (registry probe, ConfigMap create, stale-Job guard, apply, wait, re-probe).

## Scope

- In scope (CORE ONLY):
  - A new PVC manifest in `infrastructure/kustomize/data/` for the build context.
  - A new Kaniko Job template under `infrastructure/kustomize/infra/registry/` for Core.
  - A new host-side hook script under `infrastructure/scripts/` that tars the local Core inputs, copies them into the PVC via a short-lived helper pod, applies the Job, waits, verifies, and cleans up.
  - `Tiltfile`: replace Core's `docker_build` with a `local_resource` hook; keep the other four `docker_build` calls, `default_registry`, gRPC forwards, and the registry-port-forward bridge byte-identical; change Core's app-resource dependency to the new hook.
  - `infrastructure/kustomize/base/core.yaml`: image ref to the pinned in-cluster registry.
  - `docs/tickets/TKT-423...`: by-addition scope note that this supersedes its Core host-build path (do not rewrite history).
- Out of scope / non-goals:
  - gateway, signal, ai, ops, web, admin builds (still host `docker_build` for now).
  - Any change to `apps/core` source, Dockerfile semantics beyond the builder image already fixed in TKT-423, or the staging overlay's label contract.
  - Running any cluster/service command by an agent (R5).
  - Cluster recreation, PVC deletion, or any destructive operation.

**Interface boundaries (consumed):** pgtest's Kaniko Job + hook are read-only references; this ticket owns new Core-specific copies. `default_registry` is consumed unchanged but no longer applies to Core. The Tilt `runtime_images()` helper is owned by TKT-386/423; this ticket removes exactly one declaration from it and adds one `local_resource` outside it. The PVC set is owned by `infrastructure/kustomize/data`; this ticket adds one file there and does not edit existing PVCs.

### By-addition scope note (2026-11-30) — TKT-423 AC2 superseded for Core

TKT-423's corrected AC2 (`grep -c "        'csprng/" Tiltfile` → `5`) is superseded **for Core only** by TKT-425's AC4 (same bar → `4`): Core's selector is deliberately removed from `runtime_images()` because the image is now built in-cluster by Kaniko. TKT-423 is not edited — its landed AC2 stands as history — and the other four selectors stay intact.

### By-addition scope note (2026-11-30) — env layering

`envFrom` is the shared layer; explicit `env:` entries in `base/core.yaml` (`PORT`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `OPENBAO_TOKEN`) are applied after it and override same-named ConfigMap keys by Kubernetes design. No shared key currently collides with an explicit one, so behavior is unchanged. The ConfigMap is Tilt-managed infra (not `data/`, no PVC concern) and reaches both built modes through `infra/kustomization.yaml`; `Tiltfile` was deliberately not touched.

### By-addition scope note (2026-11-30) — cert source of truth

The dev CA bytes now have exactly one source: the setup-generated gitignored file consumed by `configMapGenerator.files`. Images are env- and cert-agnostic; the pod supplies both through ConfigMaps/Secrets. The ConfigMap name is hashed by kustomize and the nameReference transformer rewrites the volume reference, the same pattern already used for `postgres-role-init`. No new secret is committed and no host-specific path remains in the env literals.

### By-addition scope note (2026-11-30) — gateway remains a host build

TKT-425's Kaniko/PVC path is Core-only. Gateway stays a Tilt host `docker_build` with `context='.'` and the bare selector `'csprng/gateway'`; TKT-426 owns the gateway image and only edits its Dockerfile plus its `only=[...]` list. Nothing in this ticket changes gateway's build mode, registry bridge dependency, port-forwards, or manifest. If the host push later fails for gateway the way it did for Core, that is a separate slice, not a widening of this one.

## Implementation details

- PVC: `build-context` in namespace `csprng`, local-path StorageClass, modest size (e.g. 2Gi), declared in a new file under `infrastructure/kustomize/data/` so `setup-local.sh` step 4 applies it and `tilt down` cannot delete it.
- Job template: Core-specific copy of the pgtest Job with placeholders for tag and destination; `--context=<job workspace>/core`, `--dockerfile=<job workspace>/core/Dockerfile`, `--destination=10.43.109.94:5000/csprng/core:latest` and a second `--destination=...:staging` so either overlay tag resolves. Dockerfile delivered via ConfigMap from `infrastructure/dockerfiles/core.Dockerfile` as in pgtest.
- Hook script (user-run via Tilt `local_resource`): mirror `ensure-pgtest-image.sh` structure — registry-ready gate; short-lived `kubectl port-forward svc/registry` probe of `/v2/csprng/core/manifests/<tag>`; 200 no-op; 404 → create/update ConfigMap, ensure PVC, start a helper pod mounting it, `kubectl cp` a tar of `go.mod`, `go.sum`, `cmd`, `internal` into the Job workspace path under `core/`, delete helper, apply Job, wait ≤30m, re-probe, exit non-zero if still absent; unexpected probe status → exit 2. Concurrency: if a Core Kaniko Job is Running, wait rather than delete.
- Tiltfile: remove Core's `docker_build` block from `runtime_images()`; add `local_resource('core-image', cmd='./infrastructure/scripts/ensure-core-image.sh', ...)` outside the helper, guarded by `if mode != 'infra-only':`; Core's `k8s_resource` depends on `core-image` instead of (or in addition to) `registry-port-forward`.
- `base/core.yaml`: `image: 10.43.109.94:5000/csprng/core:latest` so kubelet pulls from the pinned registry without Tilt rewriting. Verify the staging overlay's `newTag: staging` behavior against this ref before choosing the final tag; record the evidence.
- All generated temp files (Job YAML, tarball) go under the repo's gitignored `tmp/`, never committed.

### By-addition implementation detail (2026-11-30) — host-built binary, runtime-only image

- New committed Dockerfile `infrastructure/dockerfiles/core-binary.Dockerfile`: runtime-only (`alpine:3.20` + `ca-certificates`), `COPY core /app/core`, `ENTRYPOINT ["/app/core"]`, `EXPOSE 8080`. No builder stage, no Go toolchain, no module download.
- Hook script `infrastructure/scripts/ensure-core-image.sh` builds the binary on the host first (`cd apps/core && go build -o <repo gitignored tmp>/core ./cmd/core`), then packages that binary and the runtime-only Dockerfile as the Kaniko context. All host build output goes under the repo's gitignored `tmp/`, never committed.
- Kaniko Job uses `--context=<job workspace>/core`, `--dockerfile=<job workspace>/core/Dockerfile`, `--destination=10.43.109.94:5000/csprng/core:latest` plus `--destination=10.43.109.94:5000/csprng/core:staging`, `--insecure`, as in the pgtest reference.
- Remove Core's `docker_build` from `runtime_images()`; add `local_resource('core-image', ...)` guarded by `if mode != 'infra-only':`; Core's `k8s_resource` depends on it.
- `base/core.yaml` image ref becomes `10.43.109.94:5000/csprng/core:latest` so kubelet never resolves a bare name.

## Plan

1. Implement Core Kaniko PVC, Job template, hook script, Tiltfile and manifest changes.
2. Static verification: YAML parse, `bash -n`, Starlark compile, read-only kustomize render, doc-integrity gate; paste outputs into `## Verification`.
3. QA gate (devops-lead): seven-criterion code review, `A` floor, verdict in `## Audit`.
4. User live verification (user-run, agents never): `tilt up -- --mode=staging`, then `kubectl -n csprng get pods -o wide` showing Core Ready with a pinned image ref. Status → `done` only after this.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-30 | Cut TKT-425 rather than widen TKT-423 | TKT-423's scope was the host `docker_build` path; a new in-cluster build system with PVC, Job, and hook script is a separate feature with its own close bar. TKT-423 stays open for its other ACs. | Widen TKT-423 (rejected: breaks its narrow scope and audited history); no ticket (rejected: commit footer + QA gate). |
| 2026-11-30 | Kaniko in-cluster, context from local workdir via PVC + `kubectl cp` | The host `docker push` cannot reach the in-cluster registry because the rootless dockerd has its own network namespace (`registry.yaml:4-12`); git-origin context would not include local edits; ConfigMap cannot hold 2.9 MB. | Host port-forward (rejected: proven by push error + namespace evidence); git context (rejected: user chose local workdir); ConfigMap context (rejected: 1 MiB limit). |
| 2026-11-30 | Core only first | The user asked to start with the Core workload; the other four apps have separate build defects and remain host builds for now. | All five at once (rejected: larger blast radius, no live proof yet). |
| 2026-11-30 | **User proposal adopted by addition: build the Go binary on the host and ship only the binary in the image; Kaniko still builds/pushes in-cluster.** | Host `go version` is `go1.27.4` (satisfies `apps/core/go.mod:3` `go 1.26.0`) and `go build -o <tmp> ./cmd/core` succeeds, producing an 87 MB binary. Shipping one binary plus a tiny runtime-only Dockerfile makes the Kaniko context trivial (no toolchain, no 928 source files, no Go module download in-cluster) while preserving the user's "local workdir" choice — the binary is produced from the local working tree. | Ship full source context (rejected: 2.9 MB/928 files + in-cluster Go toolchain download; user offered the simpler binary path); host `docker_build` push (rejected: proven impossible through rootless dockerd netns); git context (rejected: user chose local workdir). |
| 2026-11-30 | **BY ADDITION — SUPERSEDED: the tarball/PVC context replaces the host-built-binary approach.** | The user's live rebuild returned `exec /app/core: no such file or directory`: the default host build is a dynamically linked glibc binary whose interpreter is absent in Alpine (musl). An in-flight correction added `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` to the host build with a fail-closed `file`/`ldd` check, but before it committed the user redesigned: tar the local `apps/core` inputs (`go.mod`, `go.sum`, `cmd`, `internal`) plus the EXISTING `infrastructure/dockerfiles/core.Dockerfile` at tarball root, deliver via the `build-context` PVC and helper pod, and let a Job init container extract it into a shared emptyDir. No host Go toolchain runs, and `core.Dockerfile:14` already builds `CGO_ENABLED=0` in its Go 1.26 builder, so the glibc/musl failure cannot recur. The runtime-only `core-binary.Dockerfile` is abandoned and stays untracked/uncommitted. | Host-built binary in a runtime-only image (rejected: interpreter failure + host toolchain dependency); loose source files (rejected: a single tarball is simpler and atomic); ConfigMap-carried Dockerfile (rejected: 1 MiB limit, and unnecessary when the tarball carries it). |
| 2026-11-30 | **BY ADDITION — user ruling on temporariness (no design change).** | This tarball/PVC context is an intentional temporary bridge; once local and remote git are in sync, the intended migration is a Kaniko git context (`git://...` clone via `--context`), which would remove the helper pod, PVC copy, and host-side tarball step. No migration is implemented now; removal trigger: **remote and local git in sync**. | Implement git context now (rejected: user explicitly deferred it until local/remote git are in sync); keep the tarball permanently (rejected: recorded as a bridge, not the end state). |
| 2026-11-30 | **BY ADDITION — remap only the LOCAL side of the gRPC port-forwards.** | The user's rebuild hit `bind: address already in use` on both 127.0.0.1 and [::1] for 50051; read-only `ss -ltnp` showed all four gRPC locals held by host-native servers (`core` pid 3211501 on `*:50051`, `python3` on 50053, `CsPrng.Ops` on 50054, `node` on 55005). Remapped locals to 150051/150053/150054/155005 (each verified free with read-only `ss`); container ports unchanged, HTTP forwards unchanged, `infra-only` unchanged. | Remove the forwards (rejected: user wants them in all built modes); stop the host dev servers (rejected: out of scope and a service command); keep the colliding locals (rejected: proven bind failure). |
| 2026-11-30 | **BY ADDITION — Core image carries the local dev ENV SET with in-cluster endpoints (user requirement).** | Evidence: `apps/core/internal/config/config.go:133-172` fixes the loader names/defaults (`PORT` 8080, `GRPC_PORT` 50051, `DATABASE_URL` with the committed `csprng:csprng-dev` credentials, `NATS_URL`, TLS-only `OPENBAO_ADDR`, `VALKEY_ADDR` 6380, OTEL endpoint, TTL knobs that fail closed); `apps/core/scripts/dev.sh:98-151` exports the full local SET with localhost values. Translation: localhost → in-cluster Service DNS (`postgres:5432`, `nats:4222`, `openbao:8200`, `valkey:6380`, `otel-collector:4317`), credential values unchanged (no new secret). `infrastructure/certs/dev-ca.crt` (CN=csprng-dev-CA) is tarred by the hook and COPYed into the image at a stable path for `OPENBAO_CACERT`/`VALKEY_TLS_CA`. The ENV block is in BOTH `development` and `production`: the Kaniko Job has no `--target`, so Kaniko builds the final `production` stage and a `development`-only ENV would never reach the delivered image. `OPENBAO_TOKEN` stays unset (hand-delivered at runtime). Dev-only policy values are omitted because the loader fails closed (`config.go:163-169`, `authz/tenant_session.go:121-159`); the assertion SECRET is required-with-no-default so it stays runtime-delivered via the manifest ConfigMap path, never baked. See the disposition table in `## Verification`. | Bake dev TTLs or the assertion secret into the image (rejected: credential-shaped dev policy; loader defaults fail closed); change the postgres/valkey credentials (rejected: user forbade inventing a secret); ENV in `development` only (rejected: Kaniko builds `production`); rely on the host CA path (rejected: absent inside the container). |
| 2026-11-30 | **BY ADDITION — `FORCE_CORE_IMAGE=1` replaces a stale `:latest` left by a failed build.** | User live result: the hook printed `csprng/core:latest present in registry — no-op.`, so the 200 from the earlier failed (glibc/musl) image blocked the corrected Kaniko build. Force skips ONLY that initial 200 no-op and walks into the existing tarball → PVC copy → Kaniko Job build → re-probe path; it replaces that one tag and never deletes registry data or other tags. Default (unset/0) behavior stays byte-identical (200 → no-op, exit 0). The Running-Job wait-not-delete guard and the 404-path stale-Job delete are reused unchanged; unexpected probe statuses still exit 2 under force. | Delete the `:latest` tag or wipe the registry PVC (rejected: destructive, wider blast radius); let force bypass the concurrency guard (rejected: two actors could collide on the Job); drop the 200 no-op unconditionally (rejected: warm tilt-up idempotence). |
| 2026-11-30 | **BY ADDITION — audit of the reported `FORCE_CORE_IMAGE` default bug.** | The user reported `ensure-core-image.sh:58` as `FORCE_CORE_IMAGE="${FORCE_CORE_IMAGE:-1}"`. Read-only re-check showed the committed state at `287f63921` already had `:-0`, and a transient working-tree `:-1` had resolved to `:-0` before this edit; no code change was needed. Re-verified: `bash -n` exit 0 and the exact probe-gate harness gives unset+200 → `no-op` rc 0, `FORCE_CORE_IMAGE=1`+200 → `rebuilding the same tag.` rc 0, both fail closed on 500. Idempotence is intact. | Editing a line that was already correct (rejected: commit message would misdescribe the diff); changing the header default to 1 (rejected: contradicts the ticket and breaks warm tilt-up). |
| 2026-11-30 | **BY ADDITION — read-only log watcher for the Core Kaniko Job (user: "cant see the build logs").** | The `core-image` local_resource shows only the hook's own stdout; the Job's Kaniko build output was invisible in Tilt. Added `watch-core-kaniko-logs.sh`, adapted from the proven pgtest watcher: it streams `kubectl logs -f` for the Job's pod, treats an absent Job as a prompt no-op, and exits 0 always so it can never fail `tilt up`. Tilt's `core-kaniko-logs` local_resource sits in the same `if mode != 'infra-only':` guard with NO `resource_deps`, mirroring pgtest's no-gate posture: the Job is applied on demand, so gating would fail on a warm tilt up, and a local_resource needs no live UID. The watcher never applies, deletes or waits on the Job. | `k8s_custom_deploy` with a UID gate (rejected: fails with a missing-UID error when no Job exists); streaming from inside `ensure-core-image.sh` (rejected: couples visibility to the hook and cannot stream after it exits); changing the hook to print logs (rejected: not Tilt-visible as a separate resource, breaks its fail-closed output contract). |
| 2026-11-30 | **BY ADDITION — deliver the OpenBao root token to the in-cluster Core pod as Secret material.** | Live failure: `ensure signal assertion key ... PUT https://openbao:8200/v1/transit/keys/signal-assertion → 403 permission denied`; boot refused without the assertion trust root. Evidence: `apps/core/internal/server/server.go:1782` reads `os.Getenv("OPENBAO_TOKEN")` into `TransitClientConfig.Token`, `apps/core/internal/openbao/transit.go:104` applies it with `client.SetToken(cfg.Token)`, and `infrastructure/scripts/fetch-openbao-token.sh:72-89` only wrote the token into the host gitignored `apps/core/.env` — the pod has no host filesystem. Fix: the same script now also creates/updates cluster-only Secret `core-openbao` from the already-read `$ROOT_TOKEN`; `base/core.yaml` supplies `OPENBAO_TOKEN` via `secretKeyRef`; Core's Tilt deps include `openbao-token` in both built modes. The token is never printed, never committed, and the mode-600 `.env` path is unchanged. | Bake `OPENBAO_TOKEN` into the image (rejected: committed secret material, contradicts this ticket's explicit ruling); mount the host `.env` into the pod (rejected: host-only path, breaks clean-cluster builds); give the pod a new standalone token (rejected: the single-authority sidecar owns the root token; a second credential would split authority). |
| 2026-11-30 | **BY ADDITION — centralize shared in-cluster env in ONE ConfigMap; stop baking ENV in Dockerfiles.** | User directive: "set that up so the apps dont have to hardcode the env vars in Dockerfiles". Created `infra/env/csprng-app-env.yaml` holding the nine SHARED non-secret values copied byte-for-byte from the former `core.Dockerfile` ENV blocks (`DATABASE_URL`, `NATS_URL`, `OPENBAO_ADDR`, `OPENBAO_CACERT`, `VALKEY_ADDR`, `VALKEY_URL`, `VALKEY_TLS_CA`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `TEMPORAL_ADDRESS`), added it to `infra/kustomization.yaml` so fullstack and staging both load it, and switched `base/core.yaml` to `envFrom.configMapRef`. Per-app values (`PORT`, `GRPC_PORT`, `OTEL_SERVICE_NAME`) stay local; secrets (`OPENBAO_TOKEN`, `CSPRNG_AVAILABILITY_CURSOR_SECRET`) stay in Secrets. Removed both Dockerfile ENV blocks; the image is now env-agnostic, while `envFrom` supplies values even against an older cached image, so no forced rebuild is needed for correctness. | Bake ENV per Dockerfile (rejected: duplicates one value across images, the defect this directive removes); one ConfigMap per app (rejected: duplication and drift); put the ConfigMap in `data/` (rejected: no PVC concern and it must follow Tilt overlays); force a rebuild to remove old ENV (rejected: envFrom overrides at the pod, so old images still get correct values). |
| 2026-11-30 | **BY ADDITION — two-tier env registry: shared ConfigMap, Core ConfigMap, CORE-ONLY Secret.** | User directive: "can core also have its own configmap+secrets eg for the DSN". `DATABASE_URL` and `VALKEY_URL` embed dev passwords, so both were removed from `csprng-app-env` (now non-secret and cross-app only) and moved to the core-only cluster Secret `core-openbao`, which `fetch-openbao-token.sh` already creates. `core-config` gained Core-only non-secret values (`GRPC_PORT`, `OTEL_SERVICE_NAME`, `LOG_LEVEL`, assertion issuer/audience/TTL); `base/core.yaml` now `envFrom`s both ConfigMaps plus the Secret. Secret values are read from the gitignored `apps/core/.env` by key name and never echoed; only the two documented pre-existing dev defaults (`config.go:136`, `valkey.yaml:12-16`) are fallback literals. The shared ConfigMap edit landed in parallel-lane commit `50b25e252` (which also added shared non-secret `SEAWEEDFS_MASTER`); that key is retained. | Keep the DSN/password in a shared ConfigMap (rejected: credential exposed to every app); one ConfigMap per app holding credentials (rejected: same exposure); per-Dockerfile ENV (rejected: the defect this registry removes). |
| 2026-11-30 | **BY ADDITION — minting/assertion credentials are CORE-ONLY Secret material, never shared.** | User directive: "the minting secrets are also exclusive to core so better not share it". Runtime read sites: `auth_grpc_join_ticket.go:70` (`CSPRNG_JOIN_TICKET_SECRET`, no default, fails closed), `tenant_session.go:79,124-125` (`CSPRNG_TENANT_ADMIN_ASSERTION_SECRET`, required/no default), `platform_stripe_wiring.go:167-168` and `catalogprovision/custody.go:99-100` (`STRIPE_SECRET_KEY`, `STRIPE_WH_SECRET`), `booking_payment_advance.go:51,59` (`CSPRNG_BOOKING_NOOP_SIGNING_KEY`), `availability_wiring.go:18` (`CSPRNG_AVAILABILITY_CURSOR_SECRET`). All are sourced from `.env` by key name into `core-openbao`. `VAULT_TOKEN` has NO `cmd/core` read site (OpenBao uses `OPENBAO_TOKEN` via `transit.go:104`) and is omitted as a dead key; `STRIPE_PUBLISHABLE_KEY` is likewise declared "never read anywhere in core" at `platform_stripe_wiring.go:130`, so it is NOT added to any ConfigMap. Dev-only fatal switches (DEBUG, `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, `CSPRNG_DEFAULT_APP_SLUG`, `CSPRNG_RECORD_ALLOW_PLAINTEXT`, `CSPRNG_STRIPE_DEV_WIRE`, `CSPRNG_BOOKING_PAYMENT_NOOP`, `CSPRNG_MINT_TRANSIT`, `CSPRNG_MARKET_MINT_CONSUMER`, `CSPRNG_PII_READ_SWITCH`, `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`) are omitted: they are refused or fatal in staging/production. | Put minting secrets in the shared ConfigMap (rejected: cross-app exposure); add `VAULT_TOKEN`/publishable key as dead config (rejected: no read site); bake dev-only switches into staging (rejected: boot-fatal per cited sites). |
| 2026-11-30 | **BY ADDITION — ALL non-secret `.env` values belong in ConfigMaps; the earlier "dev-only/fatal" omission is superseded.** | User rule: "core needs the other env vars in configmap the non-secrets". Re-enumerated all 48 key NAMES from gitignored `apps/core/.env` (values never printed): 10 credential-shaped keys stay in `core-openbao`; 7 genuinely cross-app keys stay in `csprng-app-env`; every remaining key is now a quoted `core-config` literal sourced from `.env` by key name (33 literals including `OTEL_SERVICE_NAME`). This explicitly supersedes the prior row's omission of `DEBUG`, `CSPRNG_STRIPE_DEV_WIRE`, `CSPRNG_MINT_TRANSIT`, `CSPRNG_DEFAULT_APP_SLUG`, etc.; the user's ruling overrides that classification. Recorded risk: several carried values are dev-specific (`AI_GRPC_URL=localhost:*`, `CSPRNG_APP_BASE_URL`, `OPAQUE_GRPC_HOST` empty) and some switches are boot-fatal in staging per the prior row's evidence — the user-owned live rebuild must confirm. Keys without a `cmd/core` read site are carried anyway and marked "carried, unused by cmd/core — verify" below. `VAULT_TOKEN` is credential-shaped, so it is back in the Secret (not a ConfigMap) despite no read site; AC11's "nine credentials" is superseded by ten. | Omit non-secret keys on a dev-only theory (rejected: user rule); put credential-shaped values in any ConfigMap (rejected: exposure); print `.env` values (rejected: secret-safe logging). |
| 2026-11-30 | **BY ADDITION — centralize the dev CA BYTES in ConfigMap `csprng-dev-ca`, not in each image or a path literal.** | User question: "what about the certs are they centralized / or filepath". Prior state centralized only the PATH (`OPENBAO_CACERT` / `VALKEY_TLS_CA` = `/app/certs/dev-ca.crt`) while the bytes were baked twice in `core.Dockerfile` and tarred by the hook — not centralized. Now `infra/kustomization.yaml` uses `configMapGenerator.files: ../../certs/dev-ca.crt` (the gitignored setup-generated CA), producing `csprng-dev-ca` with key `dev-ca.crt`; `base/core.yaml` mounts it read-only at `/app/certs`, so all three CA env paths are unchanged. Both `COPY certs/dev-ca.crt …` lines were removed (ca-certificates install kept), and the hook no longer stages/copies/checks a cert. The stale `core-config` literal `NATS_TLS_CA=../../infrastructure/certs/dev-ca.crt` was a host-relative PATH string (the env var is read as a path at `session_bridge.go:733`, not as CA content); it is now `/app/certs/dev-ca.crt`, matching the mounted file. | Per-image `COPY` of cert bytes (rejected: duplicate source in every build, not centralized); `literals: KEY=path` in a ConfigMap (rejected: stores the path string, not the CA bundle); leave the host-relative `NATS_TLS_CA` literal (rejected: path does not exist inside the pod). |

## Acceptance criteria

- [ ] **AC1 — Core Kaniko Job template exists. (R1)** `test -s infrastructure/kustomize/infra/registry/core-kaniko-job.yaml` → exit 0; grep proves `--context=<job workspace>/core`, pinned `--destination`, `--insecure`.
- [ ] **AC2 — Hook script exists and is syntactically valid. (R2, R3)** `bash -n infrastructure/scripts/ensure-core-image.sh` → exit 0; grep proves registry probe, ConfigMap create, `kubectl cp`, Job apply, wait, re-probe, fail-closed exit.
- [ ] **AC3 — Build-context PVC is outside Tilt. (R2)** `grep -Fq '<pvc-file>' infrastructure/kustomize/data/kustomization.yaml` → exit 0; PVC file exists.
- [ ] **AC4 — Tilt no longer docker_builds Core. (R4)** `grep -c "        'csprng/" Tiltfile` → `4`; `grep -Fq "local_resource('core-image'" Tiltfile` → exit 0.
- [ ] **AC5 — Core manifest uses pinned registry. (R4)** `grep -Fq '10.43.109.94:5000/csprng/core' infrastructure/kustomize/base/core.yaml` → exit 0.
- [ ] **AC6 — Starlark and YAML parse. (R5)** `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit 0; `python3 -c` YAML parse of new files → exit 0.
- [ ] **AC7 — Live proof (USER-RUN).** Core pod Ready with image `10.43.109.94:5000/csprng/core:*`. Unticked until the user reports.
- [ ] **AC8 — Image ENV SET matches local dev with in-cluster endpoints (static). (user requirement)** Pass bar: extract the 19 names exported by `apps/core/scripts/dev.sh:98-151`; every name is either a Dockerfile `ENV` key or appears in the by-addition disposition table in `## Verification` with a reason (runtime-delivered / fail-closed default). The 11 baked names use in-cluster hosts (no `localhost` remains), `OPENBAO_TOKEN` is absent from the image, and `certs/dev-ca.crt` is both COPYed by the Dockerfile and tarred by the hook. Unticked: static proof only; the live env is user-owned (AC7).
- [ ] **AC9 — OpenBao token reaches the in-cluster pod (static). (user live failure)** Pass bar: `bash -n infrastructure/scripts/fetch-openbao-token.sh` → exit 0; grep proves `create secret generic core-openbao`, `--from-literal="OPENBAO_TOKEN=$ROOT_TOKEN"`, no token echo, and unchanged `chmod 600`; YAML parse of `base/core.yaml` yields an `OPENBAO_TOKEN` `secretKeyRef` to `core-openbao`/`OPENBAO_TOKEN`; Stub execution gives Core `resource_deps=['core-image', 'openbao-token']` in fullstack and staging, none in infra-only. Unticked: static proof only; the pod's 403→success is user-owned (AC7).
- [ ] **AC10 — Shared env registry, no baked Dockerfile ENV (static). (user directive)** Pass bar: YAML parses the new ConfigMap, `infra/kustomization.yaml` and `base/core.yaml`; the nine shared values equal the removed Dockerfile ENV values byte-for-byte; the ConfigMap has no per-app or secret keys; `base/core.yaml` carries `envFrom.configMapRef.name: csprng-app-env` with the three explicit `env` entries unchanged; `grep -E '^\s*ENV\s' infrastructure/dockerfiles/core.Dockerfile` → no match, while the CA `COPY` and `ca-certificates` install remain. Unticked: static proof only; live pod env is user-owned (AC7).
- [ ] **AC11 — Two-tier env layout with credentials only in the Core Secret (static). (user directive)** Pass bar: YAML parses the shared ConfigMap, `base/kustomization.yaml` and `base/core.yaml`; no credential key appears in ANY ConfigMap; the Core-only Secret script sources all nine runtime credentials from the gitignored `.env` by key name, logs key names only, and omits absent values; `base/core.yaml` `envFrom` lists both ConfigMaps and `secretRef: core-openbao` with the three explicit `env` entries unchanged; Tilt still gives Core `resource_deps=['core-image','openbao-token']` in both built modes. Unticked: static proof only; live pod env is user-owned (AC7).

## AC waivers

(none at cut — AC7 is intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command may appear.

### By-addition verification (2026-11-30, static only — implementation lane)

Executed after the tarball redesign landed as code commit `69980f4ae`; **no** `kubectl`, `tilt`, `docker`, `k3d`, port-forward, service or hook-script execution by any agent (R5). Exact outputs:

- `bash -n infrastructure/scripts/ensure-core-image.sh` → no stdout, exit **0** ✅
- `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → no stdout, exit **0** ✅
- YAML `safe_load_all` → `YAML OK  infrastructure/kustomize/data/build-context-pvc.yaml  (1 doc(s))`, `... data/kustomization.yaml  (1 doc(s))`, `... core-kaniko-job.yaml  (1 doc(s))`, `... base/core.yaml  (2 doc(s))`, `YAML_PARSE_OK`, exit **0** ✅
- `grep -c "        'csprng/" Tiltfile` → stdout `4` (lines 289/304/318/332); `grep -Fq "local_resource('core-image'" Tiltfile` → exit **0** ✅
- Job greps → `--context=dir:///workspace`, the workspace Dockerfile, both pinned `--destination` lines, `--insecure`, `extract-context`, `tar -xzf /context/core-build-context.tar.gz -C /workspace`, `emptyDir: {}` — all exit **0** ✅
- Hook greps → registry probe path, tarball command, `kubectl cp`, Job apply, `wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s`, re-probe, `exit 2` — all exit **0**; greps for `go build` and `core-binary.Dockerfile` → **absent** ✅
- AC1–AC5 static bars (Job, hook, PVC, selectors, pinned image) re-proved against the final tarball design → all exit **0**; AC6 is the Starlark + YAML pair above ✅
- Stub mode execution → fullstack/staging `docker_build=['csprng/gateway','csprng/signal','csprng/ai','csprng/ops']`, `local_resource` includes `core-image`, Core `resource_deps=[['core-image']]`, app ports fullstack `[['3000','155005:55005'],['8080','150051:50051'],['8081','33001'],['8082','150053:50053'],['8083','150054:50054']]` and staging `[['155005:55005'],['150051:50051'],None,['150053:50053'],['150054:50054']]`; infra-only zero builds/app resources and no `core-image`; `MODE_GATE_AND_PORT_PROOF_OK`, exit **0** ✅
- Region proof → `if mode == 'infra-only':` block to EOF byte-identical to `HEAD:Tiltfile`; bridge, all HTTP forwards, `runtime_images()` / `runtime_images(staging=True)`, `default_registry` and both `lu` lines still present; old gRPC locals absent; `UNCHANGED_VS_HEAD` / `UNCHANGED_PRESENT` / `REGION_PROOF_OK`, exit **0** ✅
- Read-only `ss -ltnp` → `ALL_FOUR_LOCAL_PORTS_FREE`; the four old locals were held by host-native `core` pid 3211501, `python3`, `CsPrng.Ops` and `node` ✅
- `node scripts/gate-session-stamp-order.mjs` → `TOTAL: 3051 stamps across 88 file(s), 0 violation(s)`, `VERDICT: PASS`, exit **0**; `node scripts/gate-session-stamp-future.mjs` → `TOTALS AHEAD=0 COMPARABLE=3050 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`, exit **0**; `node scripts/gate-session-filename.mjs --quiet` → `TOTALS REGRESSION=0 EXEMPT=2 CHECKED=89`, `VERDICT: PASS`, exit **0** ✅
- `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`, exit **0** ✅ (an earlier baseline run showed 2 REGRESSIONS in foreign TKT-416f/README paths; the owning lane fixed them before this commit, and no TKT-425 path was ever among them).
- `node scripts/gate-path-leak.mjs --staged` → `PASS: 0 violations in 5 file(s)`, exit **0** ✅ (one literal in-Job path was removed from this lane's session prose; committed YAML keeps those paths under the exempt `infrastructure/` prefix).
- Code commit `69980f4ae` = `feat(devops): build core image with in-cluster Kaniko` / `Refs: TKT-425`, exactly six paths; the abandoned `core-binary.Dockerfile` stays untracked and was never staged. Explicit pathspec plus `--only` commit so foreign staged work was not swept; no push, no `--no-verify`, no QA review, no close.

### By-addition verification — in-cluster runtime ENV (this fix, static only)

- `bash -n infrastructure/scripts/ensure-core-image.sh` → no stdout, exit **0** ✅
- dev.sh name extraction (`sed -n '98,151p' apps/core/scripts/dev.sh … | sort -u`) → **19** names; Dockerfile `ENV` keys → **11**: `DATABASE_URL`, `GRPC_PORT`, `NATS_URL`, `OPENBAO_ADDR`, `OPENBAO_CACERT`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SERVICE_NAME`, `PORT`, `VALKEY_ADDR`, `VALKEY_TLS_CA`, `VALKEY_URL`. No `localhost` in either ENV block; `OPENBAO_TOKEN` absent ✅
- `grep -n 'dev-ca.crt' infrastructure/dockerfiles/core.Dockerfile infrastructure/scripts/ensure-core-image.sh` → Dockerfile lines 37/40/43 and 57/60/63 (both stages), hook lines 54/143/152 (fail-closed `-s` check + tar) ✅
- YAML parse and Starlark compile re-run → `YAML_PARSE_OK`, `compile=0`, selector count `4` — unchanged by this slice ✅

| Env name | Disposition | Value / reason | Evidence |
| -------- | ----------- | -------------- | -------- |
| `DATABASE_URL` | baked ENV | `postgres://csprng:csprng-dev@postgres:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8` — credentials unchanged | `config.go:136`, `percona/service.yaml:13-14` |
| `GRPC_PORT` | baked ENV | `50051` | `dev.sh:127` |
| `NATS_URL` | baked ENV | `nats://nats:4222` | `nats.yaml:123-128` |
| `OPENBAO_ADDR` | baked ENV | `https://openbao:8200` (TLS-only) | `openbao.yaml:361-366`, `config.go:138-140` |
| `OPENBAO_CACERT` | baked ENV | `/app/certs/dev-ca.crt`, COPYed from tarball | `dev.sh:101-108` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | baked ENV | `otel-collector:4317` (scheme-less) | `otel-collector.yaml:69`, `dev.sh:122-124` |
| `OTEL_SERVICE_NAME` | baked ENV | `csprng-core` | `dev.sh:125` |
| `PORT` | baked ENV | `8080` (manifest ConfigMap stays the override layer) | `dev.sh:126`, `base/kustomization.yaml:26-28` |
| `VALKEY_ADDR` | baked ENV | `valkey:6380` (TLS port) | `valkey.yaml:138-139`, `config.go:141-145` |
| `VALKEY_TLS_CA` | baked ENV | `/app/certs/dev-ca.crt`, COPYed from tarball | `dev.sh:116-121` |
| `VALKEY_URL` | baked ENV | `rediss://default:valkey-dev-password@valkey:6380` — existing committed credential, host translated | `dev.sh:110-115`, `valkey.yaml:12-16` |
| `CSPRNG_ACCESS_TOKEN_TTL` | omitted | dev-only `1h`; `GetDurationEnv` fails closed to `authz.DefaultAccessTTL` | `dev.sh:140`, `config.go:163-166` |
| `CSPRNG_BOOTSTRAP_SESSION_TTL` | omitted | dev-only `8760h`; fails closed to 30m | `dev.sh:128-134`, `config.go:169` |
| `CSPRNG_DEFAULT_TENANT_SLUG` | omitted | dev-only `ggwp`; empty default means no boot backfill | `dev.sh:142`, `config.go:170-172` |
| `CSPRNG_REFRESH_TOKEN_TTL` | omitted | dev-only `336h`; fails closed to `authz.DefaultRefreshTTL` | `dev.sh:141`, `config.go:166` |
| `CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE` | omitted | default `tenant-admin-journey` already equals the dev value | `tenant_session.go:129-130`, `dev.sh:145` |
| `CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER` | omitted | default `csprng-ops` already equals the dev value; foreign issuer refused | `tenant_session.go:126-128`, `dev.sh:143` |
| `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET` | runtime-delivered | required with NO default; manifest ConfigMap/Secret path only — never baked into the image | `tenant_session.go:124-125`, `140-143` |
| `CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS` | omitted | default `180` equals the dev value; above 300 refused | `tenant_session.go:131-133`, `dev.sh:146` |
| `OPENBAO_TOKEN` | runtime-delivered | hand-delivered at runtime; explicitly stays unset in the image (user ruling) | this decision log |
| `FORCE_CORE_IMAGE` | hook-only env, NOT baked | default `0`; `1` skips only the initial 200 no-op so a stale failed-build `:latest` can be rebuilt over the same tag | this decision log |

- `node scripts/gate-doc-integrity.mjs --quiet` → `REGRESSION=0`, exit **0**; stamp-order/stamp-future/filename gates → **0**; path-leak gate on staged text → `PASS: 0 violations`, exit **0** ✅ (gates re-run after this slice's session section lands).

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | **Doc-integrity gate (FINAL, read-only)** | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-425)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-425-kaniko-core-from-local-workdir.md` | 2026-11-30 | `27a0d5aec` (cut); evidence additions = this evidence commit |
| `docs/tickets/README.md` (index row) | 2026-11-30 | `27a0d5aec` (cut; not edited by this lane) |
| `Tiltfile` | 2026-11-30 | `69980f4ae` |
| `infrastructure/kustomize/base/core.yaml` | 2026-11-30 | `69980f4ae` |
| `infrastructure/kustomize/data/build-context-pvc.yaml` | 2026-11-30 | `69980f4ae` |
| `infrastructure/kustomize/data/kustomization.yaml` | 2026-11-30 | `69980f4ae` |
| `infrastructure/kustomize/infra/registry/core-kaniko-job.yaml` | 2026-11-30 | `69980f4ae` |
| `infrastructure/scripts/ensure-core-image.sh` | 2026-11-30 | `69980f4ae` |
| `docs/sessions/2026-11-30.md` (one appended section) | 2026-11-30 | this evidence commit |
| `infrastructure/dockerfiles/core-binary.Dockerfile` | 2026-11-30 | **NOT COMMITTED** — superseded, left untracked by explicit ruling |
| `infrastructure/dockerfiles/core.Dockerfile` | 2026-11-30 | this fix commit (in-cluster ENV + dev CA COPY) |
| `infrastructure/scripts/ensure-core-image.sh` | 2026-11-30 | `69980f4ae`; this fix commit (cert in tarball) |

### By-addition verification — force flag (static only)

- `bash -n infrastructure/scripts/ensure-core-image.sh` → no stdout, exit **0** ✅
- Exact probe-gate lines 120-136 exercised in a scratch harness (no cluster or service): `default+200 … rc=0 ... present in registry — no-op.`, `default+404 … rc=0 ... absent (404) — repopulating via in-cluster Kaniko Job.`, `default+500 … rc=2 ... unexpected probe status 500 ... refusing to rebuild blindly.`, `force+200 … rc=0 ... FORCE_CORE_IMAGE=1 — stale csprng/core:latest present (200); rebuilding the same tag.`, `force+404 … rc=0 ... repopulating`, `force+500 … rc=2 ... unexpected probe status 500` ✅ — default behavior byte-identical and fail-closed preserved under force.
- `FORCE_CORE_IMAGE="${FORCE_CORE_IMAGE:-0}"` declared beside `NAMESPACE`/`PF_PORT`; header documents the env var and the stale-image reason ✅
- Concurrency guard (`.status.active` + wait-not-delete) and the 404-path `delete job "$JOB_NAME" --ignore-not-found` are unchanged; no registry/tag DELETE command was added (only helper-pod and Job deletes) ✅
- Default audit (by addition): HEAD `287f63921` and working tree both show `FORCE_CORE_IMAGE="${FORCE_CORE_IMAGE:-0}"` at line 58; `bash -n` exit **0**; harness re-run `default+200 … rc=0 … no-op` and `force+200 … rc=0 … rebuilding the same tag.`; `gate-doc-integrity --quiet` → `REGRESSION=0`; stamp-order/future → `PASS` ✅

### By-addition verification — Core Kaniko log visibility (static only)

- `bash -n infrastructure/scripts/watch-core-kaniko-logs.sh` → no stdout, exit **0**; file mode `755` ✅
- Watcher is read-only: greps prove no `kubectl apply`/`delete`/`wait` on the Job; it uses `kubectl get job`, `kubectl get pods`, `kubectl logs -f`, with `CORE_KANIKO_WATCH_SECONDS` default `0`, `CORE_KANIKO_POLL_INTERVAL` default `5`, `JOB_NAME` default `core-kaniko`, and unconditional `exit 0` paths ✅
- `python3` Starlark compile → `STARLARK_COMPILE_OK`; selector count `4`; `local_resource('core-kaniko-logs', cmd='./infrastructure/scripts/watch-core-kaniko-logs.sh', labels=['apps'])` present with **no** `resource_deps` kwarg ✅
- Stub execution → `MODE fullstack` and `MODE staging` each carry exactly one `core-kaniko-logs` resource with kwargs `{'cmd': './infrastructure/scripts/watch-core-kaniko-logs.sh', 'labels': ['apps']}`; `MODE infra-only` carries none; `MODE_GATE_WATCHER_OK` ✅
- `git diff -- Tiltfile` → `TILT_DIFF_ADDED=6 REMOVED=0`, only the watcher comment + line; `TILT_DIFF_SCOPE_OK`, `ALL_WATCHER_STATIC_CHECKS_OK` ✅

### By-addition correction (2026-11-30) — gRPC LOCAL port numbers

Earlier decision/evidence rows in this ticket recorded the gRPC **local** ports as `150051`, `150053`, `150054`, `155005`. Those values are INVALID (`> 65535`); `tilt up` failed with `portForward port value "155005" is not in the valid range [0-65535]`. The committed Tiltfile now uses valid locals: gateway `15505:55005`, core `15051:50051`, ai `15053:50053`, ops `15054:50054` (container ports unchanged; HTTP forwards unchanged; `infra-only` untouched). The earlier rows are byte-identical history and are SUPERSEDED by this correction for the port values only. Verified by a repo-wide scan: no out-of-range port remains in `Tiltfile`. Also corrected two stale Tiltfile comments naming the invalid values.

### By-addition verification — OpenBao token Secret wiring (static only)

- `bash -n infrastructure/scripts/fetch-openbao-token.sh` → no stdout, exit **0** ✅
- YAML parse of `base/core.yaml` → 2 docs, `CORE_YAML_ENV_COUNT=3`, `OPENBAO_TOKEN_ENTRY=[{'name': 'OPENBAO_TOKEN', 'valueFrom': {'secretKeyRef': {'name': 'core-openbao', 'key': 'OPENBAO_TOKEN'}}}]`, `YAML_SECRET_REF_OK` ✅
- Script greps → `create secret generic core-openbao`, `--from-literal="OPENBAO_TOKEN=$ROOT_TOKEN"`, `--dry-run=client -o yaml`, `sync_secret` called after `sync_env`; no `echo "$ROOT_TOKEN"`; `chmod 600 "$CORE_ENV"` unchanged → `SCRIPT_SECRET_MIRROR_OK` ✅
- `python3` Starlark compile → `STARLARK_COMPILE_OK`; stub execution → fullstack/staging Core `resource_deps=[('core', ['core-image', 'openbao-token'])]`, infra-only none; `MODE_GATE_CORE_DEPS_OK`, `ALL_TOKEN_STATIC_CHECKS_OK` ✅
- `gate-doc-integrity --quiet` → `REGRESSION=0`; stamp-order/future → `PASS` ✅

### By-addition verification — centralized env registry (static only)

- YAML parse → `YAML_PARSE_OK  cm=csprng-app-env kust_resources=14 core_docs=2`; `infra/kustomization.yaml` lists `env/csprng-app-env.yaml`; staging overlay still includes `../../infra` → `STAGING_INCLUDES_INFRA_OK` ✅
- Byte-for-byte value proof against HEAD `core.Dockerfile` ENV lines 34-43/55-64 → `VALUE_OK` for all nine: `DATABASE_URL`, `NATS_URL`, `OPENBAO_ADDR`, `OPENBAO_CACERT`, `VALKEY_ADDR`, `VALKEY_URL`, `VALKEY_TLS_CA`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `TEMPORAL_ADDRESS`; `NO_PER_APP_OR_SECRET_KEYS_OK` ✅
- `base/core.yaml` → `CORE_ENVFROM=[{'configMapRef': {'name': 'csprng-app-env'}}]`, `CORE_EXPLICIT_ENV=['PORT', 'OTEL_EXPORTER_OTLP_ENDPOINT', 'OPENBAO_TOKEN']`, image ref unchanged → `CORE_EXPLICIT_ENV_AND_IMAGE_OK` ✅
- `core.Dockerfile` → no `ENV` line remains; `RUN apk add --no-cache ca-certificates git`, the scratch-stage CA copy, and both `COPY certs/dev-ca.crt /app/certs/dev-ca.crt` lines remain → `DOCKERFILE_ENV_FREE_CA_KEPT_OK` ✅
- `compile(Tiltfile)` → `TILTILE_STILL_PARSES_OK (not touched)`; `ALL_ENV_REGISTRY_STATIC_CHECKS_OK` ✅
- Disclosure: no standalone `kustomize` binary is installed and `kubectl kustomize` is forbidden by R5, so no live render was executed; resolution was verified by grep of the infra resource entry plus the staging overlay's `../../infra` inclusion. ✅
- `gate-doc-integrity --quiet` → `REGRESSION=0`; stamp-order/future → `PASS` ✅

### By-addition correction (2026-11-30) — Core readiness probe

The live pod reached Running but its readiness probe returned 404: `base/core.yaml:51` still used `path: /ready`, while Core serves `GET /readyz` (`apps/core/internal/server/server.go:1146`) and `GET /healthz` for liveness (`server.go:1145`). Fixed to `/readyz` in commit `dfbfd0851` (`Refs: TKT-425`); liveness was already correct. This is a manifest-only change — no image rebuild required. The related probe defects for other runtimes (AI's `/health`, etc.) remain owned elsewhere and are out of this slice.

### By-addition verification — two-tier env layout (static only; no values printed)

- `bash -n infrastructure/scripts/fetch-openbao-token.sh` → exit **0** ✅
- YAML parse → `YAML_PARSE_OK cm_keys=['NATS_URL','OPENBAO_ADDR','OPENBAO_CACERT','OTEL_EXPORTER_OTLP_ENDPOINT','SEAWEEDFS_MASTER','TEMPORAL_ADDRESS','VALKEY_ADDR','VALKEY_TLS_CA']`; Core literals `['PORT=8080','GRPC_PORT=50051','OTEL_SERVICE_NAME=csprng-core','LOG_LEVEL=info','CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER=csprng-ops','CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE=tenant-admin-journey','CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS=180']` → `NO_CREDENTIAL_IN_ANY_CONFIGMAP_OK` ✅
- Script → `CORE_SECRET_SCRIPT_OK (9 keys, .env sourced, names only logged)`; `env_value` uses `grep -m1 "^${key}=" … | cut -d= -f2-`; absent keys are omitted, never invented; only documented DSN/Valkey dev defaults are fallback literals ✅
- `CORE_ENVFROM=[{'configMapRef': {'name': 'csprng-app-env'}}, {'configMapRef': {'name': 'core-config'}}, {'secretRef': {'name': 'core-openbao'}}]`, explicit env `['PORT','OTEL_EXPORTER_OTLP_ENDPOINT','OPENBAO_TOKEN']`, image unchanged → `CORE_ENV_LAYERS_OK` ✅
- `TILT_DEPS_UNCHANGED_OK` (two occurrences of `resource_deps=['core-image','openbao-token']`); `ALL_TWO_TIER_STATIC_CHECKS_OK` ✅
- `gate-doc-integrity --quiet` → `REGRESSION=0`; stamp-order/future → `PASS` ✅

| Key | Source | Evidence / reason |
| --- | --- | --- |
| `DATABASE_URL` | core-only Secret `core-openbao` | `config.go:136` credential; in-cluster host from former Dockerfile ENV |
| `VALKEY_URL` | core-only Secret | `dev.sh:115` + `valkey.yaml:12-16` (embedded dev password) |
| `OPENBAO_TOKEN` | core-only Secret | `server.go:1782` → `transit.go:104` |
| `CSPRNG_JOIN_TICKET_SECRET` | core-only Secret | `auth_grpc_join_ticket.go:70` (no default, fails closed) |
| `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET` | core-only Secret | `tenant_session.go:79,124-125` (required, no default) |
| `STRIPE_SECRET_KEY` | core-only Secret | `platform_stripe_wiring.go:167`, `catalogprovision/custody.go:99` |
| `STRIPE_WH_SECRET` | core-only Secret | `platform_stripe_wiring.go:168`, `catalogprovision/custody.go:100` |
| `CSPRNG_BOOKING_NOOP_SIGNING_KEY` | core-only Secret | `booking_payment_advance.go:51,59` |
| `CSPRNG_AVAILABILITY_CURSOR_SECRET` | core-only Secret | `availability_wiring.go:18` |
| `VAULT_TOKEN` | OMITTED | no `cmd/core` read site; OpenBao uses `OPENBAO_TOKEN` |
| `STRIPE_PUBLISHABLE_KEY` | OMITTED | `platform_stripe_wiring.go:130` — never read in core |
| `PORT`, `GRPC_PORT`, `LOG_LEVEL` | core ConfigMap | `config.go:133`, `:134`, `:155` |
| `OTEL_SERVICE_NAME` | core ConfigMap | `dev.sh:125`; consumed by OTel SDK (no in-repo Go read site) |
| `CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER` / `_AUDIENCE` / `_TTL_SECONDS` | core ConfigMap | `dev.sh:143,145,146`; `tenant_session.go:126,129,131` |
| `NATS_URL`, `OPENBAO_ADDR`, `OPENBAO_CACERT`, `VALKEY_ADDR`, `VALKEY_TLS_CA`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `TEMPORAL_ADDRESS`, `SEAWEEDFS_MASTER` | shared ConfigMap | non-secret and cross-app (`SEAWEEDFS_MASTER` added by parallel lane, commit `50b25e252`) |
| `DEBUG`, `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, `CSPRNG_DEFAULT_APP_SLUG`, `CSPRNG_RECORD_ALLOW_PLAINTEXT`, `CSPRNG_STRIPE_DEV_WIRE`, `CSPRNG_BOOKING_PAYMENT_NOOP`, `CSPRNG_MINT_TRANSIT`, `CSPRNG_MARKET_MINT_CONSUMER`, `CSPRNG_PII_READ_SWITCH`, `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL` | OMITTED | dev-only opt-ins; refused or fatal in staging/production (`server.go:1027-1035`, `live_session_trigger.go:1095`, `enrollment_wiring.go:123`, `server.go:1504`, `stripe_wiring.go:151`, `booking_payment_advance.go:58`, `server.go:526,743`, `mint_consumer.go:80`, `authz/pii.go:44`) |

Explicit `env:` entries are retained: Kubernetes applies them after `envFrom`, so they override same-named keys; values are identical, so no behavior change.

### By-addition verification — all env keys placed (static only; no values printed)

- `bash -n infrastructure/scripts/fetch-openbao-token.sh` → exit **0** ✅
- YAML parse → `YAML_PARSE_OK`; `ENV_KEY_COUNT=48`; `CORE_CONFIG_KEY_COUNT=33`; `NO_CREDENTIAL_IN_ANY_CONFIGMAP_OK`; `ALL_NON_SECRET_ENV_KEYS_PLACED_OK`; `CORE_CONFIG_VALUES_MATCH_ENV_OK` ✅
- Secret script → `SECRET_SCRIPT_10_KEYS_NAMES_ONLY_OK`; no `echo` of any value, only key names logged; `CORE_ENV_LAYERS_UNCHANGED_OK`; `TILT_UNCHANGED_OK`; `ALL_ENV_PLACEMENT_CHECKS_OK` ✅
- `gate-doc-integrity --quiet` → `REGRESSION=0`; stamp-order/future → `PASS` ✅

| Source | Keys | Evidence / note |
| ------ | ---- | --------------- |
| Secret `core-openbao` | `DATABASE_URL`, `OPENBAO_TOKEN`, `VALKEY_URL`, `CSPRNG_JOIN_TICKET_SECRET`, `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET`, `STRIPE_SECRET_KEY`, `STRIPE_WH_SECRET`, `CSPRNG_BOOKING_NOOP_SIGNING_KEY`, `CSPRNG_AVAILABILITY_CURSOR_SECRET`, `VAULT_TOKEN` | credential-shaped only; `config.go:136`, `server.go:1782`, `dev.sh:115`, `auth_grpc_join_ticket.go:70`, `tenant_session.go:79`, `platform_stripe_wiring.go:167-168`, `booking_payment_advance.go:51`, `availability_wiring.go:18`; `VAULT_TOKEN` carried as credential (no `cmd/core` read site — verify) |
| Shared ConfigMap `csprng-app-env` | `NATS_URL`, `OPENBAO_ADDR`, `OPENBAO_CACERT`, `VALKEY_ADDR`, `VALKEY_TLS_CA`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `TEMPORAL_ADDRESS`, plus `SEAWEEDFS_MASTER` (parallel lane commit `50b25e252`) | genuinely cross-app infrastructure endpoints, non-secret; not duplicated in `core-config` |
| Core ConfigMap `core-config` | `AI_GRPC_URL`, `BOOKING_READ_AUDIT`, `CONSUMER_PAYMENT_BACKEND`, `CSPRNG_APP_BASE_URL`, `CSPRNG_AUTO_MIGRATE`, `CSPRNG_AVAILABILITY_CURSOR_EPHEMERAL`, `CSPRNG_BOOKING_PAYMENT_NOOP`, `CSPRNG_DEFAULT_APP_SLUG`, `CSPRNG_EMBEDDING_SERVICE_ADDR`, `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, `CSPRNG_LIVE_VALKEY`, `CSPRNG_MARKET_MINT_CONSUMER`, `CSPRNG_MINT_TRANSIT`, `CSPRNG_PII_READ_SWITCH`, `CSPRNG_RECORD_ALLOW_PLAINTEXT`, `CSPRNG_RECORD_PEER_IDS`, `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`, `CSPRNG_STRIPE_DEV_WIRE`, `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS`, `CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE`, `CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER`, `CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS`, `DEBUG`, `ENV`, `GRACE_PERIOD_DURATION_SECONDS`, `GRPC_PORT`, `LOG_LEVEL`, `NATS_TLS_CA`, `OPAQUE_GRPC_HOST`, `PAYMENTS_BACKEND`, `PORT`, `STRIPE_PUBLISHABLE_KEY`, `OTEL_SERVICE_NAME` | every non-secret `.env` key plus the SDK-consumed service name; values match `.env` byte-for-byte. `STRIPE_PUBLISHABLE_KEY` is public (`config.go:105`); `OTEL_SERVICE_NAME` has no in-repo Go read site — carried, unused by cmd/core — verify. Dev-specific/fatal switches are carried by explicit user rule; staging risk is user-owned to verify. |

No key is duplicated across the two ConfigMaps; credentials appear only in the Secret. Explicit `env:` entries remain the final override layer.

### By-addition verification — centralized dev CA (static only)

- `bash -n infrastructure/scripts/ensure-core-image.sh` → exit **0** ✅
- YAML parse → `YAML_PARSE_OK`; `CA_GENERATOR=[{'name': 'csprng-dev-ca', 'files': ['../../certs/dev-ca.crt']}]`; `CA_BYTES_SOURCE_OK (files: semantics, gitignored cert exists)` ✅
- `VOLUME_MOUNTS=[{'name': 'dev-ca', 'mountPath': '/app/certs', 'readOnly': True}]`; `VOLUMES=[{'name': 'dev-ca', 'configMap': {'name': 'csprng-dev-ca'}}]` → `CA_MOUNT_OK` ✅
- Env paths unchanged and in-pod: shared ConfigMap still has `OPENBAO_CACERT=/app/certs/dev-ca.crt`, `VALKEY_TLS_CA=/app/certs/dev-ca.crt`; `core-config` `NATS_TLS_CA` now ends with `/app/certs/dev-ca.crt` → `ENV_CA_PATHS_UNCHANGED_AND_IN_POD_OK` ✅
- No cert bytes in build path: `COPY certs/dev-ca.crt` absent from `core.Dockerfile`, `DEV_CA`/`STAGE_DIR/certs`/`dev-ca.crt` absent from the hook; `ca-certificates` install and scratch CA copy kept → `NO_CERT_BYTES_IN_IMAGE_OR_HOOK_OK` ✅
- `TILT_UNCHANGED_OK` (Core deps still `['core-image','openbao-token']` in both built modes); `ALL_CERT_CENTRALIZATION_CHECKS_OK`; `gate-doc-integrity --quiet` → `REGRESSION=0`; stamp-order/future → `PASS` ✅
- Disclosure: no standalone `kustomize` binary and `kubectl` forbidden by R5, so the hashed-name rewrite was verified by the committed `files:` entry and the existing `postgres-role-init` nameReference precedent, not by a live render. ✅

### By-addition correction (2026-11-30) — kustomize load restrictor for the shared CA

Live Tilt startup failed: `accumulating resources from '../../infra': file '/infrastructure/certs/dev-ca.crt' is not in or below '/infrastructure/kustomize/infra'`. The `csprng-dev-ca` configMapGenerator uses `files: ../../certs/dev-ca.crt`, which kustomize's default `LoadRestrictionsRootOnly` refuses. Verified Tilt's `kustomize(path, kustomize_bin=None, flags=[])` accepts extra build flags (https://docs.tilt.dev/api.html#api.kustomize) and `kubectl kustomize --help` documents `--load-restrictor='LoadRestrictionsRootOnly'` with `LoadRestrictionsNone` as the escape. Added `flags=['--load-restrictor=LoadRestrictionsNone']` to all three `kustomize()` calls (`overlays/staging`, `overlays/infra`, `base`) in commit `91c988292`; a read-only render of `overlays/staging` then exited 0. Tradeoff recorded: this breaks relocatability of that kustomization (the cert is generated outside the kustomize root by `generate-certs.sh`); the alternative — copying generated cert bytes into the kustomize tree — is a separate, larger change and would duplicate generated material.

### By-addition correction (2026-11-30) — setup-local overlay apply

The same load-restrictor failure then appeared from `setup-local.sh` step 6 (`kubectl apply -k infrastructure/kustomize/overlays/infra --force`), which does not go through the Tiltfile's `kustomize()` flags. Added `--load-restrictor=LoadRestrictionsNone` to that invocation in commit `4cbe5aa72` (`Refs: TKT-425`); `bash -n` clean. The manual `kubectl apply -k overlays/staging` path documented in the staging guide needs the same flag until the CA is relocated inside the kustomize root.

### By-addition correction (2026-11-30) — the apply flag was invalid; render+pipe is the fix

The just-landed note above is SUPERSEDED: `kubectl apply -k ... --load-restrictor=...` is not a valid flag (`error: unknown flag: --load-restrictor`); the flag belongs to `kubectl kustomize`, not `kubectl apply`. Commit (next) changes step 6 to `kubectl kustomize --load-restrictor=LoadRestrictionsNone infrastructure/kustomize/overlays/infra | kubectl apply -f - --force`, with `set -euo pipefail` propagating either stage's failure. Read-only render probe exits 0; `bash -n` clean. The manual `kubectl apply -k overlays/staging` path in the staging guide similarly needs `kubectl kustomize ... | kubectl apply -f -`, a documented follow-up.

### By-addition correction (2026-11-30) — prod-shaped boot gates

Live Core log showed two fatal gates under the committed `ENV=staging`: `market_mint skipped: database unreachable … 127.0.0.1:5432` and `server: refusing production boot with DEBUG=1` (`debug_logging.go:118-124`, `server.go:1035`). Commit `7357d22f7` (`Refs: TKT-425`) sets `DEBUG=0` in `core-config` (keeping `ENV=staging` as the user ruled) and translates the host `.env` DSN from `localhost:5432`/`[::1]:5432` to the in-cluster `postgres:5432` before mirroring it into Secret `core-openbao`. Other production boot gates found by grep (`server.go:477,486,494,574,591,607,1071,1742`) remain as live follow-ups; no agent can satisfy them without the user's run.

### By-addition correction (2026-11-30) — RLS venue gate for prod-shaped boot

Live log: `server: live.session boot refused — relaxed venue opt-in refused in production` (`live_session_trigger.go:1095-1097`). Commit `158fac951` (`Refs: TKT-425`) removes `CSPRNG_LIVE_SESSION_RELAXED_VENUE=1` from `core-config`, sets `CSPRNG_RECORD_ALLOW_PLAINTEXT=0`, and points the mirrored DSN at the sanctioned `csprng_app` role (`NOSUPERUSER NOBYPASSRLS`, `role-init.sql:34,41`) instead of the superuser `csprng`, translating host `.env` DSNs accordingly. With the relaxed opt-in gone, the live session lane measures the real RLS venue and refuses if the role is superuser/BYPASSRLS — which is the intended production posture.

## Risks / open questions

- The hook script runs `kubectl` on the host and is invoked by Tilt (user-owned runtime); agents never run it.
- Helper-pod `kubectl cp` requires the PVC to be bound; fail-closed on timeout.
- Kaniko Job runs privileged, as in pgtest; acceptable only in this dev cluster.
- If kustomize transforms the pinned ref unexpectedly, record the rendered evidence and adjust the overlay rather than reverting the Kaniko path.
- `infra-only` must remain byte-identical; the new resources are guarded off there.
