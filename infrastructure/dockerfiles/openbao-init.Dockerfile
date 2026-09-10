# Pre-baked OpenBao init sidecar (TKT-072 LIVE-PROOF fix).
# Base image openbao/openbao:2.6.2 ships no curl, and the sidecar script needs
# curl flags busybox wget cannot express (K8s API + health polling).
# Runtime `apk add curl` is architecturally dead: the sidecar runs as
# uid=100(openbao) non-root (proven live via `id`), so /lib/apk/db is
# unwritable and the install can NEVER succeed regardless of network.
# Baking curl into the image at build time is the fix; runAsUser:0 was
# rejected (widens pod privilege for a package install).
FROM openbao/openbao:2.6.2

# Build-time privilege only: the base image defaults to uid 100, and
# docker-build RUN inherits the base USER — without this the build-time apk
# fails exactly like the runtime one did. Reverted below; runtime identity
# is unchanged.
USER root

# Single layer; --no-cache keeps the layer small and avoids stale indexes.
RUN apk add --no-cache curl

# Preserve the exact runtime identity proven live: uid=100 gid=1000.
# No ENTRYPOINT/CMD changes — the K8s manifest still owns the command.
USER 100:1000
