'use client';

import { useState, useEffect, useCallback } from 'react';
import { useRouter } from 'next/navigation';
import {
  initOpaque,
  startOpaqueLogin,
  finishOpaqueLogin,
} from '@/lib/opaque-client';
import { authApi } from '@/lib/auth/api';
import { setTenantCookie, clearTenantCookie } from '@/lib/cookie-isolation';
import { setCachedToken, getCachedToken } from '@/lib/token-store';
import WorkspaceSwitcher from '../../../components/WorkspaceSwitcher';

const TENANT_DOMAIN = process.env.NEXT_PUBLIC_TENANT_DOMAIN ?? 'slug.brand.com';

export default function AuthLoginPage() {
  const router = useRouter();
  const [sub, setSub] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [success, setSuccess] = useState(false);
  const [opaqueReady, setOpaqueReady] = useState(false);

  // Load the OPAQUE WASM module on mount
  useEffect(() => {
    let cancelled = false;
    initOpaque()
      .then(() => {
        if (!cancelled) setOpaqueReady(true);
      })
      .catch(() => {
        // WASM module failed to load; login form will show a generic error
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const handleLogin = useCallback(
    async (e: React.FormEvent) => {
      e.preventDefault();
      setError('');
      setSuccess(false);
      setLoading(true);

      try {
        if (!opaqueReady) {
          throw new Error('Authentication module is still loading.');
        }

        // Step 1: Start OPAQUE login locally
        const { clientLoginState, startLoginRequest } =
          startOpaqueLogin(password);

        // Step 2: Send credential_request to Gateway
        const loginStartResult = await authApi.authLoginStart(
          sub,
          startLoginRequest,
        );

        // Step 3: Finish OPAQUE login locally with the server response
        const finishResult = finishOpaqueLogin(
          clientLoginState,
          loginStartResult.credential_response,
          password,
        );
        if (!finishResult) {
          throw new Error('Failed to finalize OPAQUE login.');
        }
        const { finishLoginRequest } = finishResult;

        // Step 4: Send credential_finalization to Gateway, receive Core JWT
        const tokenResult = await authApi.authLoginFinish(
          loginStartResult.attempt_id,
          finishLoginRequest,
        );

        // Step 5: Store token in memory and cookie
        setCachedToken(tokenResult.token);
        setTenantCookie('csprng_auth_token', tokenResult.token, {
          maxAge: tokenResult.expires_in,
          secure: true,
          sameSite: 'Lax',
          domain: TENANT_DOMAIN,
        });

        setSuccess(true);
        // Redirect to dashboard after short delay
        setTimeout(() => {
          router.push('/dashboard');
        }, 500);
      } catch {
        // Generic error — never enumerate whether sub exists or password is wrong
        setError(
          'Authentication failed. Please check your credentials and try again.',
        );
        setCachedToken(null);
      } finally {
        setLoading(false);
      }
    },
    [sub, password, opaqueReady, router],
  );

  const handleLogout = useCallback(async () => {
    try {
      await authApi.authLogout();
    } catch {
      // Logout best-effort
    } finally {
      setCachedToken(null);
      clearTenantCookie('csprng_auth_token');
      router.push('/auth/login');
    }
  }, [router]);

  const hasToken = getCachedToken() !== null;

  return (
    <div className="container" role="main">
      <div style={{ position: 'absolute', top: 20, right: 20 }}>
        <WorkspaceSwitcher />
      </div>
      <div className="card">
        <div className="header">
          <h1>Welcome Back</h1>
          <p>Sign in to your account</p>
        </div>

        <div className="formBody">
          {error && (
            <div
              id="error-message"
              className="errorMessage visible"
              role="alert"
              aria-live="polite"
            >
              {error}
            </div>
          )}

          {success && (
            <div
              id="success-message"
              className="errorMessage visible"
              role="status"
              aria-live="polite"
              style={{
                background: '#f0fdf4',
                borderColor: '#86efac',
                color: '#16a34a',
              }}
            >
              Sign in successful! Redirecting…
            </div>
          )}

          <form
            onSubmit={handleLogin}
            aria-label="Email and password sign in form"
          >
            <div className="formGroup">
              <label htmlFor="email">Email</label>
              <input
                type="email"
                id="email"
                name="email"
                placeholder="alex@example.com"
                autoComplete="email"
                aria-required="true"
                value={sub}
                onChange={(e) => setSub(e.target.value)}
                disabled={loading}
              />
            </div>
            <div className="formGroup">
              <label htmlFor="password">Password</label>
              <input
                type="password"
                id="password"
                name="password"
                placeholder="Enter your password"
                autoComplete="current-password"
                aria-required="true"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                disabled={loading}
              />
            </div>
            <div className="formRow">
              <div className="checkboxGroup">
                <input type="checkbox" id="remember" name="remember" />
                <label htmlFor="remember">Remember me</label>
              </div>
              <a href="/auth/forgot-password" className="forgotLink">
                Forgot password?
              </a>
            </div>
            <button
              type="submit"
              className={`btn btnPrimary`}
              aria-label="Sign in with email and password"
              disabled={loading || !opaqueReady}
            >
              {loading ? 'Signing in…' : 'Sign In'}
            </button>
          </form>

          <p className="privacyHint" role="contentinfo">
            🔒 Your password is never sent to our servers
          </p>

          {/* Cookie isolation demo (simplified) */}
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
              Demonstrates subdomain-isolated cookie setting.
            </p>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button
                type="button"
                onClick={() => {
                  clearTenantCookie('csprng_auth_token', '/', TENANT_DOMAIN);
                  setCachedToken(null);
                  alert('Cookie cleared.');
                }}
                aria-label="Clear auth cookie"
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
                Clear Auth Cookie
              </button>
            </div>
          </div>

          <div className="registerPrompt">
            Don&apos;t have an account? <a href="/auth/register">Create one</a>
          </div>

          {/* Logout button — shown when authenticated */}
          {hasToken && (
            <div style={{ marginTop: 16 }}>
              <button
                type="button"
                onClick={handleLogout}
                className="btn btnSecondary"
                aria-label="Sign out"
                style={{
                  width: '100%',
                  background: '#fff',
                  color: '#667eea',
                  border: '1px solid #667eea',
                }}
              >
                Sign Out
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
