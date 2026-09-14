'use client';
import styles from './login.module.css';
import WorkspaceSwitcher from '../../../components/WorkspaceSwitcher';
import {
  setTenantCookie,
  clearTenantCookie,
} from '../../../lib/cookie-isolation';

export default function AuthLoginPage() {
  return (
    <div className={styles.container} role="main">
      <div style={{ position: 'absolute', top: 20, right: 20 }}>
        <WorkspaceSwitcher />
      </div>
      <div className={styles.card}>
        <div className={styles.header}>
          <h1>Welcome Back</h1>
          <p>Sign in to your account</p>
        </div>

        <div className={styles.formBody}>
          <div
            className={styles.oauthButtons}
            role="group"
            aria-label="Sign in with OAuth"
          >
            <button
              className={styles.btnOauth}
              aria-label="Continue with Google"
              type="button"
            >
              <svg
                viewBox="0 0 24 24"
                fill="currentColor"
                aria-hidden="true"
                width="18"
                height="18"
              >
                <path d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92c-.26 1.37-1.04 2.53-2.21 3.31v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.09z" />
                <path d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z" />
                <path d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.07H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.93l2.85-2.22.81-.62z" />
                <path d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.07l3.66 2.84c.87-2.6 3.3-4.53 6.16-4.53z" />
              </svg>
              Continue with Google
            </button>
            <button
              className={styles.btnOauth}
              aria-label="Continue with GitHub"
              type="button"
            >
              <svg
                viewBox="0 0 24 24"
                fill="currentColor"
                aria-hidden="true"
                width="18"
                height="18"
              >
                <path d="M12 2C6.477 2 2 6.477 2 12c0 4.42 2.865 8.166 6.839 9.489.5.092.682-.217.682-.482 0-.237-.008-.866-.013-1.7-2.782.604-3.369-1.34-3.369-1.34-.454-1.156-1.11-1.464-1.11-1.464-.908-.62.069-.608.069-.608 1.003.07 1.531 1.03 1.531 1.03.892 1.529 2.341 1.087 2.91.831.092-.646.35-1.086.636-1.336-2.22-.253-4.555-1.11-4.555-4.943 0-1.091.39-1.984 1.029-2.683-.103-.253-.446-1.27.098-2.647 0 0 .84-.269 2.75 1.025A9.578 9.578 0 0112 6.836c.85.004 1.705.114 2.504.336 1.909-1.294 2.747-1.025 2.747-1.025.546 1.377.203 2.394.1 2.647.64.699 1.028 1.592 1.028 2.683 0 3.842-2.339 4.687-4.566 4.935.359.309.678.919.678 1.852 0 1.336-.012 2.415-.012 2.743 0 .267.18.578.688.48C19.138 20.163 22 16.418 22 12c0-5.523-4.477-10-10-10z" />
              </svg>
              Continue with GitHub
            </button>
            <button
              className={styles.btnOauth}
              aria-label="Continue with Microsoft"
              type="button"
            >
              <svg
                viewBox="0 0 24 24"
                fill="currentColor"
                aria-hidden="true"
                width="18"
                height="18"
              >
                <path d="M17 2a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h10m-3 10.5v2.5h3V12.5m-3 6h3v2h-3v-2z" />
              </svg>
              Continue with Microsoft
            </button>
          </div>

          <div
            className={styles.oauthDivider}
            role="separator"
            aria-hidden="true"
          >
            <span>or</span>
          </div>

          <button
            className={styles.btnPasskey}
            aria-label="Sign in with passkey (coming soon)"
            type="button"
          >
            🔐 Sign in with Passkey — Coming Soon
          </button>

          <div
            id="error-message"
            className={styles.errorMessage}
            role="alert"
            aria-live="polite"
          ></div>

          <form
            id="login-form"
            aria-label="Email and password sign in form"
            onSubmit={(e) => {
              e.preventDefault();
              // Stub/demo auth flow: set isolated cookie to demonstrate
              // cookie isolation (no backend fetch — deferred to Phase 3).
              setTenantCookie('csprng_auth_token', 'mock-jwt-stub', {
                maxAge: 3600,
                secure: true,
                sameSite: 'Lax',
                domain: 'slug.brand.com',
              });
              // Show protocol flow state locally
              const formError = document.getElementById('error-message');
              if (formError) {
                formError.textContent =
                  'Stub auth: cookie set (Domain=slug.brand.com). WASM proof computed locally. No backend fetch performed.';
                formError.classList.add('visible');
              }
            }}
          >
            <div className={styles.formGroup}>
              <label htmlFor="email">Email</label>
              <input
                type="email"
                id="email"
                name="email"
                placeholder="alex@example.com"
                autoComplete="email"
                aria-required="true"
              />
            </div>
            <div className={styles.formGroup}>
              <label htmlFor="password">Password</label>
              <input
                type="password"
                id="password"
                name="password"
                placeholder="Enter your password"
                autoComplete="current-password"
                aria-required="true"
              />
            </div>
            <div className={styles.formRow}>
              <div className={styles.checkboxGroup}>
                <input type="checkbox" id="remember" name="remember" />
                <label htmlFor="remember">Remember me</label>
              </div>
              <a href="/auth/forgot-password" className={styles.forgotLink}>
                Forgot password?
              </a>
            </div>
            <button
              type="submit"
              className={`${styles.btn} ${styles.btnPrimary}`}
              aria-label="Sign in with email and password"
            >
              Sign In
            </button>
          </form>

          <p className={styles.privacyHint} role="contentinfo">
            🔒 Your password is never sent to our servers
          </p>

          {/* Cookie isolation demonstration — TKT-070 Phase 4 B */}
          <div
            aria-label="Cookie isolation demonstration"
            style={{
              marginTop: 20,
              padding: 16,
              border: '1px solid #e5e7eb',
              borderRadius: 12,
              background: '#fafafa',
              fontSize: 12,
            }}
            role="region"
          >
            <strong style={{ color: '#667eea', fontSize: 13 }}>
              Cookie Isolation Demo
            </strong>
            <p style={{ margin: '6px 0', color: '#666' }}>
              Demonstrates subdomain-isolated cookie setting (no backend fetch).
            </p>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button
                type="button"
                onClick={() => {
                  // Stub: set cookie with explicit subdomain isolation (Domain=slug.brand.com)
                  setTenantCookie('csprng_auth_token', 'mock-jwt-stub', {
                    maxAge: 3600,
                    secure: true,
                    sameSite: 'Lax',
                    domain: 'slug.brand.com',
                  });
                  alert(
                    'Mock cookie set with Domain=slug.brand.com (subdomain-isolated)',
                  );
                }}
                aria-label="Set isolated mock auth cookie"
                style={{
                  padding: '8px 12px',
                  borderRadius: 6,
                  border: '1px solid #667eea',
                  background: '#fff',
                  color: '#667eea',
                  fontSize: 12,
                  cursor: 'pointer',
                  fontWeight: 500,
                }}
              >
                Set Mock Cookie (isolated)
              </button>
              <button
                type="button"
                onClick={() => {
                  // Stub: clear cookie with same isolated domain
                  clearTenantCookie('csprng_auth_token', '/', 'slug.brand.com');
                  alert('Mock cookie cleared (Domain=slug.brand.com)');
                }}
                aria-label="Clear isolated mock auth cookie"
                style={{
                  padding: '8px 12px',
                  borderRadius: 6,
                  border: '1px solid #ddd',
                  background: '#fff',
                  color: '#666',
                  fontSize: 12,
                  cursor: 'pointer',
                  fontWeight: 500,
                }}
              >
                Clear Mock Cookie
              </button>
            </div>
          </div>

          {/* WASM OPAQUE auth client stub — protocol demonstration only (TKT-070 Phase 4) */}
          <div
            aria-label="WASM OPAQUE protocol demonstration"
            style={{
              marginTop: 20,
              padding: 16,
              border: '1px solid #e5e7eb',
              borderRadius: 12,
              background: '#f8f6ff',
              fontSize: 12,
            }}
            role="region"
          >
            <strong style={{ color: '#764ba2', fontSize: 13 }}>
              WASM OPAQUE Auth Stub
            </strong>
            <p style={{ margin: '6px 0', color: '#555' }}>
              Protocol flow demonstration — no backend fetch used.
            </p>
            <ol
              style={{
                paddingLeft: 16,
                margin: '8px 0',
                color: '#444',
                lineHeight: 1.6,
              }}
            >
              <li>
                Client receives server public parameters (stub — deferred to
                Gateway <code>/api/v1/auth/login</code>).
              </li>
              <li>
                Client computes OPAQUE proof locally via WASM module (stub/mock
                — no real <code>fetch</code> yet).
              </li>
              <li>
                Client sends proof to Gateway proxy (stub — placeholder comment
                only).
              </li>
              <li>
                Server verifies proof and returns Core JWT (stub — deferred to
                Phase 3 gateway contracts + Phase 1/2 Core JWT).
              </li>
            </ol>
            <button
              type="button"
              onClick={() => {
                // Stub/mock demonstration: simulate local WASM computation
                // and show the proof payload that would be sent.
                const proofStub = {
                  protocol: 'OPAQUE',
                  stage: 'proof',
                  payload: 'base64-enc-opaque-proof-stub',
                  computedLocally: true,
                };
                alert(
                  'WASM stub: proof computed locally. Would send: ' +
                    JSON.stringify(proofStub),
                );
              }}
              aria-label="Run WASM OPAQUE protocol stub"
              style={{
                marginTop: 8,
                padding: '8px 12px',
                borderRadius: 6,
                border: '1px solid #764ba2',
                background: '#fff',
                color: '#764ba2',
                fontSize: 12,
                cursor: 'pointer',
                fontWeight: 500,
              }}
            >
              Run WASM Protocol Stub
            </button>
            <p
              style={{
                marginTop: 8,
                fontSize: 10,
                color: '#888',
                fontStyle: 'italic',
              }}
            >
              Note: Real WASM client connects to Gateway only (never Signal/Core
              directly) per TKT-070 scope.
            </p>
          </div>

          <div className={styles.registerPrompt}>
            Don&apos;t have an account? <a href="/auth/register">Create one</a>
          </div>
        </div>
      </div>
    </div>
  );
}
