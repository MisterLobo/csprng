'use client';
import styles from './dashboard.module.css';
import WorkspaceSwitcher from '../../components/WorkspaceSwitcher';

/**
 * Protected route stub — /dashboard (TKT-070 Phase 4).
 *
 * Middleware (`src/middleware.ts`) checks for `csprng_auth_token` cookie
 * (stub/mock; real validation deferred to Gateway + Core wiring).
 * WorkspaceSwitcher integrated for multi-tenant context.
 */
export default function DashboardPage() {
  return (
    <div className={styles.container} role="main">
      <div className={styles.card}>
        <div className={styles.header}>
          <h1>Dashboard</h1>
          <p>Protected workspace — WASM OPAQUE auth (stub)</p>
        </div>

        <div className={styles.body}>
          <div
            className={styles.protectedBanner}
            aria-label="Protected route status"
            role="region"
          >
            <span aria-hidden="true">🔒</span>
            <div>
              <strong>Protected Route Active</strong>
              <br />
              <span>
                Middleware verified mock session cookie (`csprng_auth_token`).
                Full JWT validation via Gateway `/api/v1/auth/validate` deferred
                (Phase 3 wiring).
              </span>
            </div>
          </div>

          <h2 className={styles.sectionTitle}>Tenant Workspace</h2>
          <div className={styles.infoGrid} aria-label="Workspace information">
            <div className={styles.infoCard} aria-label="Tenant identity">
              <h3>Tenant ID</h3>
              <p>Derived from subdomain or cookie claim (stub)</p>
            </div>
            <div className={styles.infoCard} aria-label="User role">
              <h3>Role</h3>
              <p>Member / Admin — derived from JWT claims (stub)</p>
            </div>
            <div className={styles.infoCard} aria-label="Session source">
              <h3>Auth Source</h3>
              <p>WASM OPAQUE → Gateway proxy → Core JWT (deferred)</p>
            </div>
          </div>

          <div className={styles.actionRow} aria-label="Dashboard actions">
            <a
              href="/"
              className={`${styles.btn} ${styles.btnPrimary}`}
              aria-label="Back to homepage"
            >
              Back to Home
            </a>
            <a
              href="/auth/login"
              className={`${styles.btn} ${styles.btnSecondary}`}
              aria-label="Sign out (stub)"
            >
              Sign Out (stub)
            </a>
          </div>

          <div
            className={styles.workspaceSwitch}
            aria-label="Workspace switcher"
          >
            <p style={{ fontSize: 12, color: '#888', marginBottom: 8 }}>
              Switch workspace (multi-tenant)
            </p>
            <WorkspaceSwitcher />
          </div>

          <p className={styles.hint} role="contentinfo">
            Full protected-route wiring requires Phase 3 Gateway auth contracts
            + Phase 1/2 Core JWT + Signal OPAQUE. No backend fetch used here.
          </p>
        </div>
      </div>
    </div>
  );
}
