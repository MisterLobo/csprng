'use client';

import { useState, useEffect, useCallback } from 'react';
import { useRouter } from 'next/navigation';
import { authApi } from '@/lib/auth/api';
import { getCachedToken, setCachedToken } from '@/lib/token-store';
import WorkspaceSwitcher from '../../components/WorkspaceSwitcher';

export default function DashboardPage() {
  const router = useRouter();
  const [username, setUsername] = useState<string | null>(null);
  const [roles, setRoles] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [authenticated, setAuthenticated] = useState(false);

  const checkAuth = useCallback(async () => {
    setLoading(true);
    try {
      const token = getCachedToken();
      if (token) {
        const result = await authApi.authValidate(token);

        setUsername(result.subject);
        setRoles(result.roles);
        setAuthenticated(true);
        return;
      }

      // Memory cache is empty (e.g. hard refresh wipes the TKT-070
      // in-memory token, and JS cannot read the HttpOnly cookie). Rehydrate
      // server-side via GET /api/auth/session, which reads the cookie and
      // returns session state WITHOUT exposing the token (TKT-115).
      const res = await fetch('/api/auth/session', { method: 'GET' });
      if (!res.ok) {
        setAuthenticated(false);
        setError('Session expired or invalid. Please sign in again.');
        return;
      }
      const session = (await res.json()) as {
        authenticated?: unknown;
        subject?: unknown;
        roles?: unknown;
      };
      if (session?.authenticated !== true) {
        setAuthenticated(false);
        setError('Session expired or invalid. Please sign in again.');
        return;
      }
      setUsername(typeof session.subject === 'string' ? session.subject : null);
      setRoles(
        Array.isArray(session.roles)
          ? session.roles.filter((r): r is string => typeof r === 'string')
          : [],
      );
      setAuthenticated(true);
    } catch {
      setAuthenticated(false);
      setError('Session expired or invalid. Please sign in again.');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    checkAuth();
  }, [checkAuth]);

  const handleSignOut = useCallback(async () => {
    try {
      await authApi.authLogout();
    } catch {
      // Best-effort logout
    } finally {
      setCachedToken(null);
      // HttpOnly session cookie can only be cleared server-side (TKT-112).
      try {
        await fetch('/api/auth/session', { method: 'DELETE' });
      } catch {
        // Best-effort logout
      }
      router.push('/auth/login');
    }
  }, [router]);

  if (loading) {
    return (
      <div className="container" role="main">
        <div className="card">
          <div className="header">
            <h1>Dashboard</h1>
            <p>Loading…</p>
          </div>
          <div className="body">
            <p>Verifying authentication…</p>
          </div>
        </div>
      </div>
    );
  }

  if (!authenticated || error) {
    return (
      <div className="container" role="main">
        <div className="card">
          <div className="header">
            <h1>Dashboard</h1>
            <p>Authentication required</p>
          </div>
          <div className="body">
            <div
              className="errorMessage visible"
              role="alert"
              aria-live="polite"
              style={{
                background: '#fef2f2',
                borderColor: '#fecaca',
                color: '#dc2626',
                padding: '12px 16px',
                borderRadius: '8px',
                marginBottom: '16px',
                display: 'block',
              }}
            >
              {error || 'You are not authenticated. Please sign in.'}
            </div>
            <button
              type="button"
              onClick={() => router.push('/auth/login')}
              className="btn btnPrimary"
              style={{ width: '100%', textAlign: 'center' }}
            >
              Sign In
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="container" role="main">
      <div className="card">
        <div className="header">
          <h1>Dashboard</h1>
          <p>Protected workspace — authenticated via OPAQUE PAKE</p>
        </div>

        <div className="body">
          <div
            className="protectedBanner"
            aria-label="Protected route status"
            role="region"
          >
            <span aria-hidden="true">🔒</span>
            <div>
              <strong>Protected Route Active</strong>
              <br />
              <span>
                JWT validated via Gateway `/api/v1/auth/validate`. Signed in as{' '}
                {username}.
              </span>
            </div>
          </div>

          <h2 className="sectionTitle">Tenant Workspace</h2>
          <div className="infoGrid" aria-label="Workspace information">
            <div className="infoCard" aria-label="User identity">
              <h3>Username</h3>
              <p>{username}</p>
            </div>
            <div className="infoCard" aria-label="User roles">
              <h3>Roles</h3>
              <p>{roles.join(', ') || 'No roles assigned'}</p>
            </div>
            <div className="infoCard" aria-label="Auth source">
              <h3>Auth Source</h3>
              <p>WASM OPAQUE → Gateway proxy → Core JWT</p>
            </div>
          </div>

          <div className="actionRow" aria-label="Dashboard actions">
            <a
              href="/"
              className={`btn btnPrimary`}
              aria-label="Back to homepage"
              style={{ textDecoration: 'none' }}
            >
              Back to Home
            </a>
            <button
              type="button"
              onClick={handleSignOut}
              className={`btn btnSecondary`}
              aria-label="Sign out"
              style={{
                background: '#fff',
                color: '#667eea',
                border: '1px solid #667eea',
                cursor: 'pointer',
              }}
            >
              Sign Out
            </button>
          </div>

          <div className="workspaceSwitch" aria-label="Workspace switcher">
            <p style={{ fontSize: 12, color: '#888', marginBottom: 8 }}>
              Switch workspace (multi-tenant)
            </p>
            <WorkspaceSwitcher />
          </div>
        </div>
      </div>
    </div>
  );
}
