# Ticket: Add pgAdmin 4 to dev infrastructure

- **Type:** feature
- **Tags:** devops
- **Status:** done
- **Responsible agent:** devops-lead
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

pgAdmin 4 is available as a web-based PostgreSQL management UI in the dev environment, accessible via Tilt port-forward or clusterIP service, with credentials stored in a secret and TLS connectivity to the postgres cluster.

## Background / context

Dev team needs a GUI for inspecting the dev PostgreSQL cluster. pgAdmin 4 (dpage/pgadmin4:8.12) was selected as the standard web-based management UI. The manifest was scaffolded under `infrastructure/kustomize/infra/pgadmin/deployment.yaml` and applied to the cluster, but the pod is in CrashLoopBackOff due to permission issues (fsGroup) and the readiness probe on `/misc/info` returns 503 when pgAdmin is not fully initialized.

## Scope

- In scope:
  - Fix readiness probe (pgadmin returns 503 on /misc/info when not fully initialized; use /api/version or /login)
  - Verify pod becomes Ready
  - Commit the pgadmin deployment.yaml
- Out of scope / non-goals:
  - Production deployment of pgAdmin (out of scope for now)
  - Integration with existing identity provider (dev credentials are acceptable for local dev)

## Plan

1. Update the readiness probe path from `/misc/info` to `/api/version` (returns 200 when pgAdmin is ready)
2. Verify pod transitions to Ready state
3. Commit `infrastructure/kustomize/infra/pgadmin/deployment.yaml`

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                             | Reasoning                                                                                                                                | Alternatives rejected (and why)                                                |
| ---------- | ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| 2026-09-06 | Use dpage/pgadmin4:8.12 image                        | Standard official pgAdmin 4 image, widely used, easy to configure via environment variables                                              | Built-from-source pgAdmin would be higher maintenance                          |
| 2026-09-06 | Store credentials in pgadmin-secret                  | Follows existing secret-based credential pattern used elsewhere in infra; avoids hardcoding in the manifest                              | Hardcoding credentials in deployment.yaml was rejected                         |
| 2026-09-06 | Mount postgres-tls secret at /tls                    | Consistent with how other services connect to postgres via TLS; TLS required for connectivity                                            | Plaintext connection rejected by postgres TLS policy                           |
| 2026-09-06 | Pre-configure server list via servers.json ConfigMap | pgAdmin needs a servers.json on startup to show servers in the UI; ConfigMap is the k8s-native way to inject static config               | Runtime registration via API requires authenticated session first              |
| 2026-09-06 | Liveness probe uses `/` not `/misc/info`             | `/misc/info` returns 404 during initialization, killing the container before startup probe could succeed; `/` returns 302 which is valid | /misc/info was tried first but caused premature liveness failures              |
| 2026-09-06 | Added pgadmin to Tiltfile with port-forward 5050     | pgadmin is a dev infra service, needs to be accessible in both fullstack and infra-only modes; `5050:80` avoids port 80 conflict         | Using ClusterIP directly requires cluster DNS; port-forward is standard dev UX |

## Acceptance criteria

- [x] Pod is in Ready state (1/1 Running, no CrashLoopBackOff)
- [x] Server list pre-populated with csprng Postgres (servers.json ConfigMap)
- [x] pgadmin deployment.yaml committed to repo
- [x] Tiltfile updated with pgadmin port-forward

## Verification

```
kubectl get pods -n csprng -l app=pgadmin
NAME                       READY   STATUS    RESTARTS   AGE
pgadmin-6c749ff746-q6sw6   1/1     Running   0          78s

kubectl exec -n csprng -c pgadmin deploy/pgadmin -- cat /var/lib/pgadmin/servers.json
{"Servers":{"1":{"Name":"csprng Postgres","Group":"Servers","Host":"postgres.csprng.svc.cluster.local","Port":5432,"MaintenanceDB":"postgres","Username":"csprng","SSLMode":"require","SSLCert":"/tls/postgres.crt","SSLKey":"/tls/postgres.key","SSLRootCert":"/tls/ca.crt"}}}

kubectl get secret pgadmin-secret -n csprng -o jsonpath='{.data.PGADMIN_DEFAULT_EMAIL}' | base64 -d
pgadmin@csprng.dev
```

Credentials: `pgadmin@csprng.dev` / `csprng-dev-pgadmin` — URL: `http://localhost:5050`

## Risks / open questions

- TLS verification (`SSLMode: require`) — cert CommonName `postgres.csprng.svc` matches the DNS name; works in cluster
- If server shows as "connected" but queries fail, check that postgres pod is reachable from pgadmin pod via DNS
