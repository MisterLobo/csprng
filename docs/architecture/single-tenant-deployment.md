# Single-Tenant Self-Hosted Deployment

> **Ownership**: G (Go backend) + DevOps — owns service placement, infrastructure, and operations.
> **Crossrefs**: `operations.md` (self-hosted topology), `tenancy-data.md` (logical partitioning), `tech-stacks.md` (deployment targets), `license-policy.md` (OSS compliance).

---

## 1. Overview

Single-tenant self-hosted deployment allows Customers to operate their own infrastructure instance on-premises or in a private cloud. The platform supports both **multi-tenant SaaS** and **single-tenant self-hosted** deployment models.

### When to Use Single-Tenant

| Scenario                                                | Recommended Model         |
| ------------------------------------------------------- | ------------------------- |
| Customer wants maximum data control                     | Single-tenant self-hosted |
| Customer has strict on-prem requirements                | Single-tenant self-hosted |
| Customer wants customization beyond platform guardrails | Single-tenant self-hosted |
| Standard B2B2C marketplace with shared infra            | Multi-tenant SaaS         |

### Core Principles

1. **Same codebase** — single-tenant uses identical runtime images as multi-tenant
2. **Logical isolation** — `tenant_id` partitioning is enforced at every layer
3. **Self-contained** — no external dependencies on platform services (except optional cloud integrations)
4. **Customer-managed** — Customer owns operations, monitoring, and backups

---

## 2. Architecture

### 2.1 Single-Tenant vs Multi-Tenant

| Aspect         | Multi-Tenant SaaS     | Single-Tenant Self-Hosted |
| -------------- | --------------------- | ------------------------- |
| Infrastructure | Shared platform infra | Dedicated customer infra  |
| Data isolation | Logical (`tenant_id`) | Logical (`tenant_id`)     |
| Deployment     | Platform-managed      | Customer-managed          |
| Upgrades       | Platform-controlled   | Customer-controlled       |
| Scaling        | Platform-managed      | Customer-managed          |
| Networking     | Platform-provided     | Customer-provided         |
| Storage        | Platform-managed TDE  | Customer-managed TDE      |

### 2.2 Self-Hosted Topology

```text
┌─────────────────────────────────────────────────────────────┐
│                    Customer Network (on-prem/private cloud)  │
│                                                             │
│  ┌─────────────┐    ┌─────────────┐    ┌─────────────┐    │
│  │   clients   │───▶│  gateway    │───▶│  G services │    │
│  └─────────────┘    └─────────────┘    └─────────────┘    │
│                                              │              │
│  ┌─────────────┐    ┌─────────────┐        │              │
│  │  R signaling│◀───│  MediaSoup  │◀───────┤              │
│  │  (coturn)   │    │  + coturn    │        │              │
│  └─────────────┘    └─────────────┘        │              │
│                                              │              │
│  ┌─────────────┐    ┌─────────────┐        ▼              │
│  │    Keycloak │◀───│ NATS (mTLS) │◀───────┘              │
│  └─────────────┘    └─────────────┘                       │
│                                                             │
│  ┌─────────────┐    ┌─────────────┐    ┌─────────────┐    │
│  │  Postgres   │    │  OpenBao     │    │  OTel       │    │
│  │  (TDE)      │    │  Transit     │    │  collector   │    │
│  └─────────────┘    └─────────────┘    └─────────────┘    │
│                                                             │
└─────────────────────────────────────────────────────────────┘
```

### 2.3 Component Placement

| Component          | Single-Tenant Deployment | Notes                          |
| ------------------ | ------------------------ | ------------------------------ |
| Gateway (N)        | Customer-hosted          | Handles API traffic            |
| G services         | Customer-hosted          | Domain logic, payments         |
| R signaling        | Customer-hosted          | Real-time control plane        |
| MediaSoup + coturn | Customer-hosted          | Media relay, no recording      |
| Postgres (TDE)     | Customer-hosted          | Tenant data, encrypted volumes |
| OpenBao Transit    | Customer-hosted          | KEK wrap/unwrap                |
| Keycloak           | Customer-hosted          | Identity provider              |
| NATS (mTLS)        | Customer-hosted          | Service-to-service messaging   |
| OTel collector     | Customer-hosted          | Observability                  |

---

## 3. Infrastructure Requirements

### 3.1 Compute

| Resource | Minimum | Recommended | Notes             |
| -------- | ------- | ----------- | ----------------- |
| CPU      | 8 cores | 16+ cores   | Per service node  |
| Memory   | 32 GB   | 64+ GB      | Per service node  |
| Nodes    | 3       | 5+          | High availability |

### 3.2 Storage

| Resource | Minimum    | Recommended | Notes                 |
| -------- | ---------- | ----------- | --------------------- |
| Postgres | 500 GB SSD | 1 TB+ SSD   | TDE-encrypted volumes |
| OpenBao  | 50 GB      | 100 GB      | Secrets storage       |
| Keycloak | 20 GB      | 50 GB       | Identity data         |

### 3.3 Networking

| Requirement | Specification                                    |
| ----------- | ------------------------------------------------ |
| Inbound     | 443/tcp (HTTPS), 3478/udp (STUN)                 |
| Outbound    | 443/tcp (license check, updates), 443/udp (TURN) |
| Internal    | mTLS between services                            |

### 3.4 Supported Environments

| Environment                     | Supported | Notes                |
| ------------------------------- | --------- | -------------------- |
| On-prem (VMWare, Hyper-V)       | ✅        | Standard x86_64      |
| Private cloud (AWS, Azure, GCP) | ✅        | Customer-managed VPC |
| Kubernetes (k3s, EKS, AKS, GKE) | ✅        | Helm charts provided |
| Bare metal                      | ✅        | Debian/Ubuntu LTS    |

---

## 4. Deployment Options

### 4.1 Kubernetes (Recommended)

> Scope: customer-managed install path — local dev uses the Kustomize overlays (`infrastructure/kustomize/overlays/dev`) via Tilt/`setup-local.sh`, never Helm; see `docs/developer-setup.md`.

Helm charts for all components:

```bash
helm install csprng ./charts/csprng \
  --set tenant.id="customer-tenant" \
  --set global.tls.secretName="customer-tls" \
  --set postgres.storage.size="1Ti" \
  --set openbao.enabled=true
```

### 4.2 Docker Compose (Development / Small Scale)

```bash
docker-compose up -d
```

### 4.3 Manual (Bare Metal / VM)

Ansible playbooks for bare-metal deployment.

---

## 5. Data Isolation

Single-tenant deployment uses **schema-per-tenant isolation** — the same pattern as multi-tenant:

| Layer    | Isolation Mechanism                          |
| -------- | -------------------------------------------- |
| API      | tenant schema set from verified session      |
| Database | `search_path = tenant_{tid}` per transaction |
| Cache    | tenant-scoped key namespaces                 |
| Queue    | tenant-scoped topic partitions               |
| Logs     | `kid` in OTel baggage                        |

### Key Difference from Multi-Tenant

In multi-tenant, one Postgres cluster serves many tenants — each tenant has its own schema (`tenant_{tid}`). In single-tenant, one Postgres cluster serves one tenant — the schema is still `tenant_{tid}` but only one exists. The **code path is identical**. Shared tables (platform config, audit, Keycloak data) live in the `public` schema.

### Schema Layout

```
Postgres (one instance, all tenants share)
├── public                  # shared platform tables
│   ├── platform_config
│   ├── audit_log
│   └── keycloak_data
├── tenant_t9f3k           # one per tenant
│   ├── bookings
│   ├── sessions
│   ├── providers
│   ├── consumers
│   └── ...
└── ind_alice123           # one per independent provider
    └── ...
```

---

## 6. Operations

### 6.1 Monitoring

| Component   | Metrics                               | Alerts              |
| ----------- | ------------------------------------- | ------------------- |
| Gateway     | Request rate, latency, errors         | 5xx threshold       |
| G services  | Booking success rate, payment latency | Failure threshold   |
| R signaling | Connection count, media quality       | Connection loss     |
| Postgres    | Query latency, replication lag        | Replication failure |
| OpenBao     | Key operations, seal status           | Unseal required     |

### 6.2 Backups

| Data     | Frequency | Retention          | Method                |
| -------- | --------- | ------------------ | --------------------- |
| Postgres | Hourly    | 30 days            | pg_dump + TDE volumes |
| OpenBao  | Daily     | 90 days            | Vault snapshots       |
| Keycloak | Daily     | 30 days            | Export                |
| Config   | On-change | Life of deployment | GitOps                |

### 6.3 Disaster Recovery

| RTO     | RPO    | Strategy                    |
| ------- | ------ | --------------------------- |
| 4 hours | 1 hour | Warm standby in separate AZ |

### 6.4 Upgrades

| Method       | Description                         |
| ------------ | ----------------------------------- |
| Helm upgrade | Rolling update via Helm             |
| Blue-green   | Parallel deployment, switch traffic |
| Manual       | Ansible playbook execution          |

---

## 7. Migration Path

### From Multi-Tenant to Single-Tenant

1. **Data export** — Customer requests data export from platform
2. **Infra provisioning** — Customer provisions infrastructure per requirements
3. **Data import** — Customer imports data into single-tenant deployment
4. **Validation** — Customer validates data integrity
5. **DNS cutover** — Customer switches DNS to single-tenant endpoints
6. **Decommission** — Platform marks tenant data for deletion per retention policy

---

## 8. Customer Responsibilities

| Responsibility | Description                                         |
| -------------- | --------------------------------------------------- |
| Infrastructure | Provision and maintain compute, storage, networking |
| Operations     | Monitor, backup, disaster recovery                  |
| Security       | Network security, access control, compliance        |
| Upgrades       | Apply platform updates on schedule                  |
| Support        | Tier-1 support for end users                        |

---

## 9. Open Items

> The following items are deferred to future ADRs or tickets:

| #   | Item                                    | Owner    | Blocking | Notes                         |
| --- | --------------------------------------- | -------- | -------- | ----------------------------- |
| 1   | Helm chart SLA/compatibility matrix     | DevOps   | No       | k3s, EKS, AKS, GKE versions   |
| 2   | Upgrade rollback procedures             | DevOps   | No       | Automated rollback on failure |
| 3   | Customer-managed Keycloak themes        | G        | No       | Custom branding               |
| 4   | BYOK (bring your own key) for TDE       | G        | No       | Customer-provided KEK         |
| 5   | Network egress control                  | DevOps   | No       | Allowlist for outbound calls  |
| 6   | Compliance certifications (SOC2, HIPAA) | Security | No       | Customer-dependent            |

---

## 10. Summary

Single-tenant self-hosted deployment enables Customers with strict data-control requirements to operate their own infrastructure:

1. **Same codebase** — identical runtime images as multi-tenant
2. **Logical isolation** — `tenant_id` enforced at every layer
3. **Customer-managed** — Customer owns infra, ops, and upgrades
4. **Supported environments** — Kubernetes, Docker, bare metal, on-prem or private cloud
5. **Clear responsibilities** — Platform provides images + docs; Customer manages operations

---

_Last updated: 2026-09-05_
