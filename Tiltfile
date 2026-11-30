# Tiltfile for local development with k3d + Tilt
# Usage:
#   tilt up -- --mode=fullstack   # watch-build images into k8s (default)
#   tilt up -- --mode=infra-only  # Tilt-managed infra in k8s, apps natively on host
#   tilt up -- --mode=staging     # staging overlay on the same cluster, 5 app resources in UI
#
# Docs: https://docs.tilt.dev/
# Requires: k3d cluster (run: sudo ./infrastructure/scripts/setup-local.sh)

k3d_cluster = 'csprng'
registry = 'localhost:5000'

default_registry(host='localhost:5000', host_from_cluster='10.43.109.94:5000')

# =============================================================================
# Config flag: --mode=fullstack (default), --mode=infra-only or --mode=staging
#   fullstack  = watch-build runtime images into k8s (default)
#   infra-only = Tilt-managed infra in k8s + Tilt-supervised native apps
#   staging    = staging overlay on the same cluster + 5 app resources in UI
# =============================================================================

config.define_string('mode', usage='fullstack, infra-only, or staging')
cfg = config.parse()
mode = cfg.get('mode', 'fullstack')
if mode not in ('fullstack', 'infra-only', 'staging'):
    fail('Invalid --mode=' + mode + ': must be fullstack, infra-only, or staging')

# =============================================================================
# Infra: Kustomize overlay (all components, no Helm in dev — TKT-038)
# Loaded in fullstack and infra-only: fullstack runs apps in-cluster against
# it, infra-only runs apps natively on the host reaching it via the
# port-forwards below. Staging loads overlays/staging INSTEAD (it already
# contains base + infra) — the two overlays are never loaded together.
# =============================================================================

# pgtest image: Percona 18.4 + Apache AGE compiled from source (preserves
# pg_tde (L4), adds AGE for graph testing). NOT built by Tilt: Tilt's
# docker_build pushes to host localhost:5000 while manifests pull
# 10.43.109.94:5000/csprng/pgtest, so Tilt warned "Image not used in any
# Kubernetes config" and skipped it. Rebuild via the in-cluster Kaniko
# path (committed ed8c1b41):
#   infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml
#     (destination 10.43.109.94:5000/csprng/pgtest:latest)
#   ConfigMap: pgtest-dockerfile (from
#   infrastructure/kustomize/infra/pgtest/Dockerfile)
# See that file's header for the full rebuild commands.
#
# AUTO-REPOPULATION (registry is PVC-backed registry-data, durable across
# pod/Tilt/node restarts but NOT k3d/cluster delete, so a fresh cluster
# binds empty, the image is absent, and postgres goes ImagePullBackOff): the
# `pgtest-image` local_resource below (infrastructure/scripts/
# ensure-pgtest-image.sh) runs after the registry Deployment is Ready,
# probes /v2/csprng/pgtest/manifests/latest, and ONLY on 404 creates/
# updates the ConfigMap, recreates the Kaniko Job, and waits for it.
# On 200 it is a no-op — a warm tilt up never rebuilds. The Job stays
# OUT of the kustomize resources on purpose (see that file's header).

# WARNING (TKT-071): Tilt deletes everything it applies on `tilt down`.
# Never add a PVC to this Tilt-managed kustomize set — wiped PVCs come back
# empty on the next `tilt up`. ALL PVCs live in
# infrastructure/kustomize/data/ (applied by setup-local.sh, outside Tilt);
# workloads here keep only `claimName:` references.
if mode == 'staging':
    # Staging overlay already contains base + infra: load it INSTEAD of
    # overlays/infra, never both (allow_duplicates for the shared objects).
    k8s_yaml(kustomize('infrastructure/kustomize/overlays/staging', flags=['--load-restrictor=LoadRestrictionsNone']), allow_duplicates=True)
else:
    k8s_yaml(kustomize('infrastructure/kustomize/overlays/infra', flags=['--load-restrictor=LoadRestrictionsNone']))

# Ordering: postgres -> nats/openbao/valkey (all gate on postgres).
# Port-forwards expose the host endpoints native apps dial by default.
# pod_readiness='ignore' (user directive 2026-10-09): Tilt must not wait for
# this pod. Historically the durable postgres rolled to an image the k3d
# node could not pull (localhost:5005/csprng/pgtest:latest). Fixed:
# manifests now use 10.43.109.94:5000/csprng/pgtest:latest
# (pinned in-cluster registry ClusterIP — kubelet/containerd has no DNS for
# *.svc.cluster.local, so image refs must not depend on it; see
# infrastructure/kustomize/infra/registry/).
# default_registry (above) maps host localhost:5000 to that in-cluster name
# for the gateway/core/signal/ai/ops docker_builds below (registry +
# '/csprng/...'); it is no longer used by pgtest.
# Kaniko (infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml)
# is the in-cluster build path pushing directly to the Service DNS.
# No 5001/5002/5005 refs remain for this image.
# Registry must be Ready before pgtest-image probes it; postgres gates on
# pgtest-image so it is not expected to pull until the image is present.
k8s_resource(workload='registry')

# Host bridge for Tilt image pushes (TKT-423): default_registry pushes to
# localhost:5000, but the registry lives in-cluster (10.43.109.94:5000);
# registry.yaml documents host access only via kubectl port-forward. This
# serve_cmd keeps that forward open; app resources gate on it below.
# infra-only builds no images, so it creates no host bridge.
if mode != 'infra-only':
    local_resource('registry-port-forward', serve_cmd='kubectl -n csprng port-forward svc/registry 5000:5000', labels=['infra'], resource_deps=['registry'])

# Core image (TKT-425): built IN-CLUSTER by Kaniko from a tarball of the
# local working tree (source + the existing Go 1.26 builder Dockerfile),
# pushed straight to the pinned registry. Core has no host docker_build: the
# rootless dockerd cannot reach the in-cluster registry via host localhost.
# The hook probes
# /v2/csprng/core/manifests/latest: 200 = no-op, 404 = build via the Core
# Kaniko Job, anything else = fail closed. Guarded off infra-only, which
# builds no images. Core's app resources gate on this instead of the host
# push bridge; the other four still use registry-port-forward.
if mode != 'infra-only':
    local_resource('core-image', cmd='./infrastructure/scripts/ensure-core-image.sh', labels=['apps'], resource_deps=['registry'])
    # Build-log visibility (TKT-425): the read-only watcher streams
    # `kubectl logs -f` for the core-kaniko Job's pod into the Tilt UI.
    # NO resource_deps by design (as with pgtest-kaniko-logs): the Job is
    # applied on demand by core-image, so gating here would fail on a warm
    # tilt up with no Job. Absent Job = prompt no-op, exit 0 always.
    local_resource('core-kaniko-logs', cmd='./infrastructure/scripts/watch-core-kaniko-logs.sh', labels=['apps'])

# Signal image (TKT-427): same in-cluster Kaniko path as Core, using the
# generic parameterised assets. ensure-app-image.sh packages apps/signal's
# Cargo.toml/build.rs/src/config plus repo-root proto/ (build.rs:7-10 anchors
# ../../proto) into the shared build-context PVC; the rendered
# signal-kaniko Job pushes :latest and :staging to the pinned registry.
# APP_CONTEXT_FILES is an allowlist so gitignored .env / local binaries never
# enter the tarball. Guarded off infra-only, which builds no images.
if mode != 'infra-only':
    local_resource('signal-image', cmd='./infrastructure/scripts/ensure-app-image.sh signal apps/signal', labels=['apps'], resource_deps=['registry'])
    # Read-only build-log watcher: no deps by design (the Job is applied on
    # demand by signal-image; a warm tilt up has no Job to gate on).
    local_resource('signal-kaniko-logs', cmd='JOB_NAME=signal-kaniko ./infrastructure/scripts/watch-app-kaniko-logs.sh', labels=['apps'])
    # Two-tier env: mirror Signal-only credentials from gitignored
    # apps/signal/.env into the cluster-only signal-secrets Secret. Names
    # only are logged; the pod reads non-secret keys from ConfigMaps.
    local_resource('signal-secrets', cmd='./infrastructure/scripts/ensure-signal-secrets.sh', labels=['apps'])

# AI image (TKT-428): same in-cluster Kaniko path as Signal, using the
# generic parameterised assets. ensure-app-image.sh packages the Python
# project's allowlisted inputs (pyproject.toml, uv.lock, src) into the shared
# build-context PVC; the rendered ai-kaniko Job pushes :latest and :staging
# to the pinned registry. Guarded off infra-only, which builds no images.
if mode != 'infra-only':
    local_resource('ai-image', cmd='APP_CONTEXT_FILES="pyproject.toml uv.lock src" ./infrastructure/scripts/ensure-app-image.sh ai apps/ai', labels=['apps'], resource_deps=['registry'])
    # Read-only build-log watcher: no deps by design (the Job is applied on
    # demand by ai-image; a warm tilt up has no Job to gate on).
    local_resource('ai-kaniko-logs', cmd='JOB_NAME=ai-kaniko ./infrastructure/scripts/watch-app-kaniko-logs.sh', labels=['apps'])
    # Two-tier env: mirror AI-only credentials from the gitignored apps/ai/.env
    # into the cluster-only ai-secrets Secret. Names only are logged; the pod
    # reads non-secret keys from csprng-app-env / ai-config ConfigMaps.
    local_resource('ai-secrets', cmd='./infrastructure/scripts/ensure-ai-secrets.sh', labels=['apps'])

# pgtest image repopulation: no-op when csprng/pgtest:latest is already in
# the registry (probe 200); Kaniko rebuild only when absent (404). If a
# manual rebuild Job is already Running, the script waits for it instead
# of deleting it. One-shot at Tilt up / script change, like openbao-token.
local_resource('pgtest-image', cmd='./infrastructure/scripts/ensure-pgtest-image.sh', labels=['infra'], resource_deps=['registry'])

# Kaniko Job log visibility: the Job is applied on demand BY the hook
# above, never by Tilt (it stays out of the kustomize resources on
# purpose — see pgtest-kaniko-job.yaml's header). The former
# k8s_custom_deploy block was removed (TKT-322): its apply_cmd only
# echoed the Job YAML, so on a warm tilt up (no Job exists) Tilt
# could not resolve a live UID and failed with
# 'Build Failed: Resource missing uid: pgtest-kaniko'.
# A local_resource needs no UID and cannot hit that error: the
# watcher script (infrastructure/scripts/watch-pgtest-kaniko-logs.sh)
# is READ-ONLY — it never applies, deletes, or waits on the Job, so
# `tilt down` deletes nothing and a Running build is never touched.
# Job absent -> prints 'pgtest-kaniko Job not present' and exits 0
# (warm tilt up is a clean no-op); Job present -> streams
# `kubectl logs -f` for the Job's pod, shown as this resource's log
# output in the UI.
# NO resource_deps at all (no gate on registry or pgtest-image): the
# watcher starts immediately on `tilt up`, in parallel with pgtest-image.
# It does a single immediate check (script default
# PGTEST_KANIKO_WATCH_SECONDS=0 — the Tiltfile sets no override): Job
# absent (warm tilt up, image present, hook no-ops) -> prints the
# no-op line and exits 0 promptly, so the resource never holds Tilt
# for an hour; Job present at check time -> streams its retained
# logs until the Job completes. Trade-off (TKT-326, explicit user
# ruling): live streaming of a late-appearing Job is sacrificed — a
# short window would not cover the hook's worst-case pre-apply
# latency anyway (120s wait-available + 60s /v2/ poll at
# ensure-pgtest-image.sh), so it would buy no live-stream value.
# Retained logs remain available whenever the Job is present at
# check time. The watcher is read-only and needs no registry gate.
# Nothing gates on this resource, so its exit code never fails
# `tilt up`.
local_resource('pgtest-kaniko-logs', cmd='./infrastructure/scripts/watch-pgtest-kaniko-logs.sh', labels=['infra'])

k8s_resource(
    workload='postgres',
    port_forwards='5432',
    pod_readiness='ignore',
    resource_deps=['pgtest-image'],
)

# Ephemeral RLS venue (throwaway postgres, emptyDir — NOT a PVC, per the
# storage rule above). Restarting it in the Tilt UI is a full reset: the pod
# recreates, initdb re-runs, and pgtest/role-init.sql re-declares
# `csprngtest_app` (NOSUPERUSER NOBYPASSRLS) + the `csprngtest` database.
# That role is what makes it a *venue* rather than just a database:
# PostgreSQL never evaluates an RLS policy for rolsuper/rolbypassrls roles, so
# the suite connecting to the durable cluster's superuser would assert nothing.
#
# Point the RLS suite at it (port 15432, deliberately NOT 5432 — Tilt already
# forwards the durable cluster there, and a silent fallback to 5432 would run
# isolation tests against the wrong database):
#   CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable
#
# No resource_deps: this venue stands alone, and nothing may depend on it —
# a test artifact that other workloads gate on becomes a single point of
# failure for `tilt up`.
k8s_resource(
    workload='pgtest',
    port_forwards='15432',
)

k8s_resource(
    workload='openbao',
    port_forwards='8200',
    resource_deps=['postgres'],
)
# OpenBao init-once (TKT-072): restarts unseal automatically, no manual
# init — init runs iff uninitialized, enables skipped if present.
# Manual token handoff (TKT-072): Tilt `openbao-token` resource waits for the
# key file then ensures mounts + reports state only — never writes .env,
# never prints the token; delivery is manual via openbao-status.sh (setup
# prints a pointer notice). UI never waits on it;
# red state = init failed, see troubleshooting
# (kubectl logs -n csprng -l app=openbao -c openbao-init).
# No resource_deps BY DESIGN (TKT-072): readiness is seal-gated by design
# (sealed → 503 → not Ready), so waiting on the `openbao` workload would
# deadlock dependents (sealed pod → never Ready → resource never runs →
# no key file → sidecar never unseals → never Ready). The script's own
# bounded poll (~10 min) is the gate (exec needs container Running, not Ready).
local_resource('openbao-token', cmd='./infrastructure/scripts/fetch-openbao-token.sh', labels=['infra'])

# TKT-196 ops drift layer: read-only role/owner posture check (SELECT only,
# never prints secrets). resource_deps on postgres is safe here — unlike
# openbao-token there is no seal-gated deadlock (postgres Ready follows pod
# Running). One-shot at Tilt up / script change: red UI on drift, not a poll.
# The app boot check (CheckRLSVenue, TKT-194's lane) remains the primary
# per-boot detector; this is the operator-visible one.
local_resource('postgres-role-status', cmd='./infrastructure/scripts/postgres-role-status.sh', labels=['infra'], resource_deps=['postgres'])

k8s_resource(
    workload='valkey',
    port_forwards=['6379', '6380'],
    resource_deps=['postgres'],
)

k8s_resource(
    workload='nats',
    port_forwards='4222',
    resource_deps=['postgres'],
)

k8s_resource(
    workload='nui',
    port_forwards=['31311'],
    resource_deps=['nats'],
)

k8s_resource(
    workload='pgadmin',
    port_forwards='5050:80',
    resource_deps=['postgres'],
)

# TURN lifecycle proof pod (TKT-207a AC73-AC79) — ephemeral, deployed by proof script
k8s_yaml('scripts/rtc/coturn-proof-pod.yaml')
k8s_resource(
    workload='coturn-proof',
    port_forwards='3479',
)

# Temporal (TKT-043)
k8s_resource(
    workload='temporal',
    port_forwards='7233',
    resource_deps=['postgres'],
)

k8s_resource(
    workload='temporal-web',
    port_forwards=['8088', '8443'],
    resource_deps=['temporal'],
)

# SeaweedFS object storage (TKT-055, ADR-010)
k8s_resource(
    workload='seaweedfs',
    port_forwards=['8333', '9333'],
    resource_deps=['postgres'],
)

# Observability stack — loki -> tempo -> mimir -> grafana (TKT-413)
k8s_resource(
    workload='tempo',
    resource_deps=['loki'],
)

# OTLP intake for both traces and logs (ADR-006a): host 4317 now targets the
# Collector, which forwards traces to tempo and logs to loki.
k8s_resource(
    workload='otel-collector',
    port_forwards='4317',
    resource_deps=['tempo','loki'],
)

k8s_resource(
    workload='mimir',
    resource_deps=['tempo'],
)

k8s_resource(
    workload='grafana',
    port_forwards='3030:3000',
    resource_deps=['mimir'],
)

# =============================================================================
# Runtime images — shared by fullstack and staging (TKT-386).
# default_registry (above) rewrites each registry + '/csprng/...' ref to the
# pinned in-cluster registry for BOTH modes; declaring the builds once avoids
# drift between them.
# =============================================================================

def runtime_images(staging=False):
    # gateway (NestJS) — live sync
    lu = [] if staging else [sync('apps/gateway/src', '/app/src')]
    docker_build(
        'csprng/gateway',
        context='.',
        dockerfile='infrastructure/dockerfiles/gateway.Dockerfile',
        target='production',
        only=[
            'package.json',
            'bun.lock',
            'tsconfig.base.json',
            'apps/admin/package.json',
            'apps/admin-e2e/package.json',
            'apps/gateway/src',
            'apps/gateway/package.json',
            'apps/gateway/tsconfig.json',
            'apps/gateway/tsconfig.app.json',
            'apps/web/package.json',
            'apps/web-e2e/package.json',
        ],
        live_update=lu,
    )

    # signal (Rust) has NO host docker_build (TKT-427): the rootless dockerd
    # cannot push to the in-cluster registry. Its image is built by the
    # in-cluster Kaniko Job via the guarded `signal-image` local_resource
    # above (same two-tier pattern as Core).

    # ai (Python) has NO host docker_build (TKT-428): the rootless dockerd
    # cannot push to the in-cluster registry. Its image is built by the
    # in-cluster Kaniko Job via the guarded `ai-image` local_resource above.

    # ops (.NET) — rebuild image on source change
    docker_build(
        'csprng/ops',
        context='.',
        dockerfile='infrastructure/dockerfiles/ops.Dockerfile',
        target='development',
        only=['apps/ops'],
    )

# =============================================================================
# Mode: fullstack — watch-build runtime images into k8s + observability
# =============================================================================

if mode == 'fullstack':
    runtime_images()

    # Apply runtime app manifests from base/ (gateway, core, signal, ai, ops).
    # infra (postgres, nats, valkey, openbao) is already loaded via overlays/infra.
    # Images are set by docker_build, not kustomize image transforms.
    k8s_yaml(kustomize('infrastructure/kustomize/base', flags=['--load-restrictor=LoadRestrictionsNone']), allow_duplicates=True)

    # Runtime port-forwards
    k8s_resource(
        workload='gateway',
        port_forwards=['3000', '15505:55005'],
        resource_deps=['registry-port-forward'],
    )

    # Core pulls the pinned in-cluster ref built by core-image; it needs no
    # host push bridge (TKT-425). HTTP forward unchanged; gRPC local side
    # remapped to 15051 because host core dev owns 50051.
    k8s_resource(
        workload='core',
        port_forwards=['8080', '15051:50051'],
        resource_deps=['core-image', 'openbao-token'],
    )

    k8s_resource(
        workload='signal',
        port_forwards=['8081', '33001'],
        resource_deps=['registry-port-forward', 'signal-image', 'signal-secrets'],
    )

    k8s_resource(
        workload='ai',
        port_forwards=['8082', '15053:50053'],
        resource_deps=['registry-port-forward', 'ai-image', 'ai-secrets'],
    )

    k8s_resource(
        workload='ops',
        port_forwards=['8083', '15054:50054'],
        resource_deps=['registry-port-forward'],
    )

# =============================================================================
# Mode: staging — staging overlay on the same cluster, five apps in Tilt UI
# =============================================================================

if mode == 'staging':
    # The staging overlay (loaded above) already contains base + infra, so
    # only the runtime image builds and the app resources are added here.
    runtime_images(staging=True)

    # STAGING MODE RESOURCES
    k8s_resource(workload='gateway', port_forwards=['13000:3000', '15505:55005'], resource_deps=['registry-port-forward'])
    # Pulls the pinned in-cluster ref built by core-image (no host push bridge);
    k8s_resource(workload='core', port_forwards=['8080', '15051:50051'], resource_deps=['core-image', 'openbao-token'])
    k8s_resource(workload='signal', port_forwards=['8081:8081', '33001'], resource_deps=['registry-port-forward', 'signal-image', 'signal-secrets'])
    k8s_resource(workload='ai', port_forwards=['8082:8080', '15053:50053'], resource_deps=['registry-port-forward', 'ai-image', 'ai-secrets'])
    k8s_resource(workload='ops', port_forwards=['8083:8080', '15054:50054'], resource_deps=['registry-port-forward'])

# =============================================================================
# Mode: infra-only — Tilt-managed infra in k8s + native apps on host
# (apps run natively via per-app scripts, Tilt-supervised; Tilt builds nothing)
# =============================================================================

if mode == 'infra-only':
    # infra-only: Tilt manages infra in k8s only.
    # Apps run natively on the host via their own per-app scripts
    # (see apps/*/scripts/dev.sh), completely outside Tilt.
    # Tilt watches the infra YAML and shows live status in the UI.
    k8s_yaml('infrastructure/kustomize/base/turn.yaml')
    k8s_resource(
        workload='coturn',
        port_forwards='3478',
    )
    print('infra-only mode: Tilt managing infra in k8s only — ' +
          'apps run on host via apps/*/scripts/dev.sh')
