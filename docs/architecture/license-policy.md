# License policy

Purpose: license-first research is mandatory before adopting any new tool, infra, or runtime; only OSS-friendly licenses or recorded waivers ship. Picks live in [tech-stacks](./tech-stacks.md); topology and mirrors in [operations](./operations.md); this doc owns the rule, the tiers, and the registry.

## Audience

- **research-analyst**: gathers each license from a primary source (LICENSE file or repo), records version + date.
- **research-lead**: reviews findings, owns registry accuracy, runs the quarterly sweep.
- **security**: flags copyleft and network-clause risk on every adoption.
- **backend-lead**: owns per-runtime adoption; no adoption without a registry row.
- **Supervisor**: records waivers, owns the changelog, commits policy changes.

## Rule

No new tool, infra, or runtime is adopted until its license is verified against a primary source and recorded below as GREEN or YELLOW, or as ORANGE with an approved recorded waiver. RED is rejected; archived upstreams are disqualified at any tier. Seed access date: 2026-09-05.

## Tiers

| Tier   | Licenses                                           | Rule                                                          |
| ------ | -------------------------------------------------- | ------------------------------------------------------------- |
| GREEN  | MIT, Apache-2.0, BSD, ISC, PSF, PostgreSQL Licence | Cleared: use freely, keep attributions.                       |
| YELLOW | MPL-2.0 (weak copyleft)                            | Cleared with note: share back modified covered files only.    |
| ORANGE | AGPL (any version)                                 | Waiver + unmodified-use-only; see warning below.              |
| RED    | BSL, SSPL, RSAL, proprietary                       | Rejected; exception needs a waiver ticket plus user approval. |

## White-label network-clause warning

The AGPL tripwire is modifying the covered work and conveying it to users over a network — merely operating an unmodified binary behind our own services is not the trigger. Whether a white-label deployment counts as conveying is for counsel to confirm, not agents; every ORANGE adoption routes through the waiver flow.

## Research process

1. Analyst gathers license, version, date from the primary source; uncertain rows ship tagged `verify`, never asserted.
2. Lead reviews, confirms the tier, writes the registry row with reasoning.
3. Security flags copyleft scope and network-clause exposure before adoption.
4. Supervisor records waivers and changelog entries, owns the commit.

## Waiver flow

```text
request (ticket) -> user/legal approval -> record in ticket/ADR + registry row -> adopt unmodified
```

Engineers document, approvers decide: no engineer-approved waivers. A waiver covers unmodified use only; any fork or patch re-opens it.

## Maintenance

Re-check on each adoption; research team runs a quarterly radar sweep; license-change alerts route to a ticket. Every registry change lands in the changelog below, so staleness is visible. The sweep covers every registry row, not just flagged ones.

## Registry (seed, verified 2026-09-05)

| Component         | License                  | Version / date       | Status            | Notes                                                                        |
| ----------------- | ------------------------ | -------------------- | ----------------- | ---------------------------------------------------------------------------- |
| Postgres          | PostgreSQL Licence       | 18.6 (2026-08-13)    | cleared           | Permissive, BSD-like.                                                        |
| pgvector          | PostgreSQL Licence       | main, 2026-09-05     | cleared           | Same license as Postgres.                                                    |
| NATS server       | Apache-2.0               | v2.14.6 (2026-08-27) | cleared           | Stays Apache per joint statement.                                            |
| LiveKit server    | Apache-2.0               | main, 2026-09-05     | cleared           | Self-hosted binary; server is Apache.                                        |
| Keycloak          | Apache-2.0               | 26.6.1 (2026-04-15)  | cleared           | Apache confirmed, active releases.                                           |
| OpenBao           | MPL-2.0                  | main, 2026-09-05     | cleared-with-note | Vault fork; share back modified covered files; spike pending.                |
| Vault (current)   | BSL 1.1                  | 1.15.0+, 2026-09-05  | rejected          | 4-year conversion to MPL does not clear current versions.                    |
| Temporal server   | MIT                      | main, 2026-09-05     | cleared           | SDKs MIT as well.                                                            |
| Caddy             | Apache-2.0               | v2.11.4 (2026-06-01) | cleared           | —                                                                            |
| Valkey            | BSD-3-Clause             | 9.1.2 (2026-09-01)   | cleared           | Default pick; Redis fork.                                                    |
| Redis 8           | AGPLv3 tri-license       | 8.0 (2025-05-01)     | waiver-needed     | AGPL option confirmed; Valkey default stands.                                |
| SeaweedFS         | Apache-2.0               | main, 2026-09-05     | cleared           | —                                                                            |
| FerretDB          | Apache-2.0               | v2.7.0 (2025-11-10)  | cleared           | —                                                                            |
| Garage            | AGPL-3.0                 | main-v2, 2026-09-05  | waiver-needed     | Waiver path only, unmodified use.                                            |
| MinIO Community   | AGPLv3                   | master, 2026-09-05   | rejected          | Repo archived 2026, read-only; unmaintained at any tier.                     |
| Cal.com           | AGPLv3 (+ EE commercial) | main, 2026-09-05     | waiver-needed     | Open-core; waiver required — pending legal approval (not rejected outright). |
| Grafana           | AGPL-3.0-only            | main, 2026-09-05     | waiver-needed     | Waiver-or-Perses decision open.                                              |
| Loki              | AGPL-3.0-only            | main, 2026-09-05     | waiver-needed     | Same decision as Grafana.                                                    |
| Perses            | Apache-2.0               | v0.54.0 (2026-07-29) | cleared           | Apache alternative to Grafana.                                               |
| Harbor            | Apache-2.0               | main, 2026-09-05     | cleared           | —                                                                            |
| OTel collector    | Apache-2.0               | main, 2026-09-05     | cleared           | —                                                                            |
| Prometheus        | Apache-2.0               | main, 2026-09-05     | cleared           | —                                                                            |
| Sigstore (cosign) | Apache-2.0               | main, 2026-09-05     | cleared           | Signing side of SBOM posture.                                                |
| CycloneDX         | Apache-2.0               | main, 2026-09-05     | cleared           | SBOM standard; schemas Apache.                                               |
| SOPS              | MPL-2.0                  | main, 2026-09-05     | cleared-with-note | Weak copyleft; used unmodified.                                              |
| age               | BSD-3-Clause             | main, 2026-09-05     | cleared           | —                                                                            |
| libsodium         | ISC                      | master, 2026-09-05   | cleared           | —                                                                            |
| Tokio             | MIT                      | master, 2026-09-05   | cleared           | —                                                                            |
| Axum              | MIT                      | main, 2026-09-05     | cleared           | —                                                                            |
| FastAPI           | MIT                      | master, 2026-09-05   | cleared           | —                                                                            |
| Pydantic          | MIT                      | main, 2026-09-05     | cleared           | —                                                                            |
| vLLM              | Apache-2.0               | main, 2026-09-05     | cleared           | —                                                                            |
| pgx               | MIT                      | master, 2026-09-05   | cleared           | —                                                                            |
| NestJS            | MIT                      | master, 2026-09-05   | cleared           | —                                                                            |
| Next.js           | MIT                      | canary, 2026-09-05   | cleared           | Primary source is MIT.                                                       |
| React             | MIT                      | main, 2026-09-05     | cleared           | —                                                                            |
| Playwright        | Apache-2.0               | main, 2026-09-05     | cleared           | Test tooling.                                                                |
| Go                | BSD-3-Clause style       | master, 2026-09-05   | cleared           | Runtime.                                                                     |
| Rust              | MIT / Apache-2.0 dual    | main, 2026-09-05     | cleared           | Runtime.                                                                     |
| Python            | PSF License v2           | main, 2026-09-05     | cleared           | Runtime; GPL-compatible permissive.                                          |
| Node.js           | MIT (core)               | main, 2026-09-05     | cleared           | Runtime; bundle carries third-party notices.                                 |
| .NET              | MIT                      | main, 2026-09-05     | cleared           | Runtime; source under MIT.                                                   |
| coturn            | BSD-3-Clause             | 4.17.2 (2026-08-08)  | cleared           | TURN server.                                                                 |
| Buf CLI           | Apache-2.0               | main, 2026-09-05     | cleared           | Contract tooling.                                                            |
| Renovate          | AGPL-3.0-only            | main, 2026-09-05     | waiver-needed     | Dev-time use unmodified; waiver still required.                              |
| osv-scanner       | Apache-2.0               | main, 2026-09-05     | cleared           | Scanner.                                                                     |
| cargo-audit       | Apache-2.0 OR MIT        | main, 2026-09-05     | cleared           | Scanner; dual-licensed.                                                      |

## Changelog

- 2026-09-05: created with seeded registry (research slice, TKT-010); Renovate confirmed AGPL-3.0-only and routed to the waiver flow.

## Disclaimer

Engineering policy, not legal advice. Counsel confirms waiver and white-label decisions; agents record, approvers decide.

## Sources

Primary sources for every registry row, all accessed 2026-09-05, in registry order:

- Postgres — [PostgreSQL Licence](https://www.postgresql.org/about/licence)
- pgvector — [PostgreSQL Licence](https://github.com/pgvector/pgvector/blob/master/LICENSE)
- NATS server — [Apache-2.0](https://github.com/nats-io/nats-server/blob/main/LICENSE)
- LiveKit server — [Apache-2.0](https://github.com/livekit/livekit/blob/master/LICENSE)
- Keycloak — [Apache-2.0](https://github.com/keycloak/keycloak/blob/main/LICENSE.txt)
- OpenBao — [MPL-2.0](https://github.com/openbao/openbao/blob/main/LICENSE)
- Vault (current) — [BSL 1.1](https://github.com/hashicorp/vault/blob/main/LICENSE)
- Temporal server — [MIT](https://github.com/temporalio/temporal/blob/main/LICENSE)
- Caddy — [Apache-2.0](https://github.com/caddyserver/caddy/blob/master/LICENSE)
- Valkey — [BSD-3-Clause](https://github.com/valkey-io/valkey/blob/unstable/COPYING)
- Redis 8 — [AGPLv3 tri-license](https://redis.io/legal/licenses/)
- SeaweedFS — [Apache-2.0](https://github.com/seaweedfs/seaweedfs/blob/master/LICENSE)
- FerretDB — [Apache-2.0](https://github.com/FerretDB/FerretDB/blob/main/LICENSE)
- Garage — [AGPL-3.0](https://github.com/deuxfleurs-org/garage/blob/main-v2/LICENSE)
- MinIO Community — [AGPLv3](https://github.com/minio/minio/blob/master/LICENSE)
- Cal.com — [AGPLv3](https://github.com/calcom/cal.com/blob/main/LICENSE)
- Grafana — [AGPL-3.0-only](https://github.com/grafana/grafana/blob/main/LICENSE)
- Loki — [AGPL-3.0-only](https://github.com/grafana/loki/blob/main/LICENSE)
- Perses — [Apache-2.0](https://github.com/perses/perses/blob/main/LICENSE)
- Harbor — [Apache-2.0](https://github.com/goharbor/harbor/blob/main/LICENSE)
- OTel collector — [Apache-2.0](https://github.com/open-telemetry/opentelemetry-collector/blob/main/LICENSE)
- Prometheus — [Apache-2.0](https://github.com/prometheus/prometheus/blob/main/LICENSE)
- Sigstore (cosign) — [Apache-2.0](https://github.com/sigstore/cosign/blob/main/LICENSE)
- CycloneDX — [Apache-2.0](https://github.com/CycloneDX/specification/blob/master/LICENSE)
- SOPS — [MPL-2.0](https://github.com/getsops/sops/blob/main/LICENSE)
- age — [BSD-3-Clause](https://github.com/FiloSottile/age/blob/main/LICENSE)
- libsodium — [ISC](https://github.com/jedisct1/libsodium/blob/master/LICENSE)
- Tokio — [MIT](https://github.com/tokio-rs/tokio/blob/master/LICENSE)
- Axum — [MIT](https://github.com/tokio-rs/axum/blob/main/LICENSE)
- FastAPI — [MIT](https://github.com/fastapi/fastapi/blob/master/LICENSE)
- Pydantic — [MIT](https://github.com/pydantic/pydantic/blob/main/LICENSE)
- vLLM — [Apache-2.0](https://github.com/vllm-project/vllm/blob/main/LICENSE)
- pgx — [MIT](https://github.com/jackc/pgx/blob/master/LICENSE)
- NestJS — [MIT](https://github.com/nestjs/nest/blob/master/LICENSE)
- Next.js — [MIT](https://github.com/vercel/next.js/blob/canary/license.md)
- React — [MIT](https://github.com/react/react/blob/main/LICENSE)
- Playwright — [Apache-2.0](https://github.com/microsoft/playwright/blob/main/LICENSE)
- Go — [BSD-3-Clause](https://github.com/golang/go/blob/master/LICENSE)
- Rust — [MIT / Apache-2.0](https://rust-lang.org/policies/licenses/)
- Python — [PSF License v2](https://github.com/python/cpython/blob/main/LICENSE)
- Node.js — [MIT](https://github.com/nodejs/node/blob/main/LICENSE)
- .NET — [MIT](https://github.com/dotnet/runtime/blob/main/LICENSE.TXT)
- coturn — [BSD-3-Clause](https://github.com/coturn/coturn/blob/master/LICENSE)
- Buf CLI — [Apache-2.0](https://github.com/bufbuild/buf/blob/main/LICENSE)
- Renovate — [AGPL-3.0-only](https://github.com/renovatebot/renovate/blob/main/license)
- osv-scanner — [Apache-2.0](https://github.com/google/osv-scanner/blob/main/LICENSE)
- cargo-audit — [Apache-2.0 OR MIT](https://github.com/rustsec/rustsec/blob/main/cargo-audit/LICENSE-APACHE)
