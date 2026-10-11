'use client';

import { useState, useEffect, useCallback } from 'react';
import { useRouter } from 'next/navigation';
import { Lock, Eye, EyeOff, User, ShieldCheck } from 'lucide-react';
import {
  initOpaque,
  startOpaqueLogin,
  finishOpaqueLogin,
} from '@/lib/opaque-client';
import { authApi } from '@/lib/auth/api';
import { setCachedToken, getCachedToken } from '@/lib/token-store';
import { loadCryptoBackend } from '@/lib/crk/wasm-crypto';
import {
  loginUnwrap,
  base64ToBytes,
  classifyServedProviderHalves,
} from '@/lib/crk/ceremony';
import {
  stageEnrollmentExportKey,
  type WrappedBlobHandoff,
} from '@/lib/crk/handoff';
import WorkspaceSwitcher from '../../../components/WorkspaceSwitcher';

/**
 * Same-origin redirect guard (TKT-112): honor `?redirect=` only when it is
 * a plain absolute path on this origin. Anything else (protocol-relative
 * `//evil`, scheme URLs, backslashes) falls back to `/dashboard` so a
 * crafted link cannot turn the post-login navigation into an open redirect.
 */
function safeRedirectTarget(raw: string | null): string {
  if (!raw) return '/dashboard';
  let decoded = raw;
  try {
    decoded = decodeURIComponent(raw);
  } catch {
    return '/dashboard';
  }
  if (
    !decoded.startsWith('/') ||
    decoded.startsWith('//') ||
    decoded.startsWith('/\\') ||
    decoded.includes('://') ||
    decoded.includes('\\')
  ) {
    return '/dashboard';
  }
  return decoded.length > 0 ? decoded : '/dashboard';
}

/** Plant the session cookie server-side (HttpOnly requires Set-Cookie). */
async function establishServerSession(
  token: string,
  maxAge: number,
): Promise<void> {
  const res = await fetch('/api/auth/session', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token, maxAge }),
  });
  if (!res.ok) {
    throw new Error('Session could not be established.');
  }
}

/** Clear the server session cookie (best-effort; logout must not strand). */
async function clearServerSession(): Promise<void> {
  try {
    await fetch('/api/auth/session', { method: 'DELETE' });
  } catch {
    // Best-effort logout
  }
}

type CeremonyState = 'idle' | 'ready' | 'deferred';

export default function AuthLoginPage() {
  const router = useRouter();
  const [sub, setSub] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [success, setSuccess] = useState(false);
  const [opaqueReady, setOpaqueReady] = useState(false);
  const [ceremony, setCeremony] = useState<CeremonyState>('idle');

  useEffect(() => {
    let cancelled = false;
    initOpaque()
      .then(() => {
        if (!cancelled) setOpaqueReady(true);
      })
      .catch(() => {
        /* WASM load failure is handled gracefully below */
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
      setCeremony('idle');
      setLoading(true);

      try {
        if (!opaqueReady) {
          throw new Error('Authentication module is still loading.');
        }
        if (!sub.trim() || !password.trim()) {
          throw new Error('All fields are required.');
        }

        const { clientLoginState, startLoginRequest } =
          startOpaqueLogin(password);

        const loginStartResult = await authApi.authLoginStart(
          sub,
          startLoginRequest,
        );

        const finishResult = finishOpaqueLogin(
          clientLoginState,
          loginStartResult.credential_response,
          password,
        );
        if (!finishResult) {
          throw new Error('Failed to finalize OPAQUE login.');
        }
        const { finishLoginRequest, exportKey: exportKeyB64 } = finishResult;

        const tokenResult = await authApi.authLoginFinish(
          loginStartResult.attempt_id,
          finishLoginRequest,
        );

        stageEnrollmentExportKey(
          base64ToBytes(finishResult.exportKey),
          tokenResult.subject,
        );

        setCachedToken(tokenResult.token);
        await establishServerSession(tokenResult.token, tokenResult.expires_in);

        // TKT-125i: post-login CRK unwrap ceremony (client-only).
        // Runs AFTER OPAQUE login succeeds; the protocol flow above is
        // untouched. Login success never depends on it: any failure
        // degrades to `deferred` and the user still proceeds to dashboard.
        try {
          const backend = await loadCryptoBackend();
          const wrappedKeys = await authApi.fetchWrappedKeys();

          // Map WrappedKeysResponse → LoginUnwrapInput.fetchWrappedBlobs return type.
          // wrappedKekIdentity is NOT in the Gateway response — placeholder
          // causes loginUnwrap to throw, caught below as deferred.
          const fetchWrappedBlobs = async () => {
            const makeBlob = (
              ctB64: string,
              nonceB64: string,
            ): WrappedBlobHandoff => ({
              alg: 'AES-256-GCM' as const,
              version: 1 as const,
              wrapKid: 'placeholder',
              nonceB64,
              ctB64,
            });
            const identityBlobs = {
              wrappedRootKek: makeBlob(
                wrappedKeys.wrapped_rootkek,
                wrappedKeys.wrapped_rootkek_nonce,
              ),
              wrappedKekIdentity: makeBlob('', ''),
              wrappedCrk: makeBlob(
                wrappedKeys.wrapped_crk,
                wrappedKeys.wrapped_crk_nonce,
              ),
            };
            // TKT-257 / TKT-125o: positions 6-8 are the provider row and are
            // served on the provider leg ONLY. The Gateway encodes an absent
            // provider row as `''` — never a fabricated blob — so a consumer
            // caller must NOT hand the ceremony provider material the server
            // did not send.
            //
            // TKT-257 F1: mirror ceremony.ts's three-state classification by
            // calling THE SAME predicate — a single source of truth, so the
            // page cannot drift from the ceremony. Presence is read from the
            // DECODED shape (nonce exactly 12 B, ct at least the 16 B GCM
            // tag); anything else non-empty is malformed. A half-served or
            // malformed provider row is a server anomaly — NOT the consumer
            // leg's absent encoding — so it must throw here and surface as
            // the ceremony's deferral, never be silently dropped into the
            // consumer shape (which would hide the anomaly from a
            // provider-leg caller).
            const providerCt = wrappedKeys.wrapped_privkey;
            const providerNonce = wrappedKeys.wrapped_privkey_nonce;
            const providerLeg = classifyServedProviderHalves(
              providerCt,
              providerNonce,
            );
            if (providerLeg === 'half-served') {
              throw new Error('crk: invalid blob');
            }
            if (
              providerLeg === 'consumer' ||
              providerCt === undefined ||
              providerNonce === undefined
            ) {
              return identityBlobs;
            }
            return {
              ...identityBlobs,
              wrappedProviderPrivkey: makeBlob(providerCt, providerNonce),
            };
          };

          await loginUnwrap(
            backend,
            {
              tenantId: tokenResult.tenant_id,
              sub: tokenResult.subject,
            },
            {
              exportKey: base64ToBytes(exportKeyB64),
              rootKekWrapSalt: base64ToBytes(wrappedKeys.rootkek_wrap_salt),
              // TKT-257 / TKT-125o: the provider salt arrives on the
              // provider leg only; an empty value means "not served", so it
              // is omitted rather than decoded into zero bytes.
              providerKekSalt: wrappedKeys.kek_salt
                ? base64ToBytes(wrappedKeys.kek_salt)
                : undefined,
              fetchWrappedBlobs,
            },
          );
          setCeremony('ready');
        } catch {
          setCeremony('deferred');
        }

        setSuccess(true);
        // Session cookie is now readable by the proxy guard, so navigate
        // (replace: no back-button return to the success banner).
        const redirectTarget =
          typeof window !== 'undefined'
            ? safeRedirectTarget(
                new URLSearchParams(window.location.search).get('redirect'),
              )
            : '/dashboard';
        router.replace(redirectTarget);
      } catch {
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
      // Best-effort logout
    } finally {
      setCachedToken(null);
      await clearServerSession();
      router.push('/auth/login');
    }
  }, [router]);

  const hasToken = getCachedToken() !== null;

  return (
    <main className="min-h-screen bg-gradient-to-br from-violet-50 via-slate-50 to-violet-100 dark:from-violet-950 dark:via-slate-950 dark:to-violet-950 flex items-center justify-center px-4 py-12 sm:px-6 lg:px-8">
      <div className="absolute top-4 right-4 sm:top-6 sm:right-6">
        <WorkspaceSwitcher />
      </div>

      <div className="w-full max-w-md bg-white/80 dark:bg-slate-900/90 backdrop-blur-xl rounded-3xl shadow-2xl shadow-violet-900/10 dark:shadow-slate-950/20 border border-white/20 dark:border-slate-800/60 p-8 sm:p-10 relative overflow-hidden">
        {/* Decorative gradient orb */}
        <div className="absolute -top-20 -right-20 w-48 h-48 rounded-full bg-gradient-to-br from-[#667eea]/20 to-[#764ba2]/10 dark:from-violet-400/20 dark:to-violet-600/10 blur-3xl pointer-events-none" />

        <div className="relative z-10">
          <div className="text-center mb-8">
            <div className="inline-flex items-center justify-center w-16 h-16 rounded-2xl bg-gradient-to-br from-[#667eea] to-[#764ba2] shadow-lg shadow-[#667eea]/20 mb-6">
              <ShieldCheck className="w-8 h-8 text-white" />
            </div>
            <h1 className="text-3xl font-extrabold tracking-tight text-slate-900 mb-2">
              Welcome Back
            </h1>
            <p className="text-slate-500 text-base">
              Sign in to your workspace with OPAQUE authentication
            </p>
          </div>

          {error && (
            <div
              className="mb-6 rounded-xl bg-rose-50/80 border border-rose-200/60 px-4 py-3 text-sm text-rose-600 flex items-start gap-3"
              role="alert"
              aria-live="polite"
            >
              <span className="mt-0.5">
                <Lock className="w-4 h-4 shrink-0" />
              </span>
              <span>
                <span className="font-semibold">Authentication failed.</span>{' '}
                Please check your credentials and try again.
              </span>
            </div>
          )}

          {success && (
            <div
              className="mb-6 rounded-xl bg-emerald-50/80 border border-emerald-200/60 px-4 py-3 text-sm text-emerald-700 flex items-start gap-3"
              role="status"
              aria-live="polite"
            >
              <ShieldCheck className="w-4 h-4 mt-0.5 shrink-0" />
              <span>
                <span className="font-semibold">Sign in successful!</span>{' '}
                Redirecting to your dashboard...
              </span>
            </div>
          )}

          {ceremony === 'deferred' && (
            <div
              className="mb-6 rounded-xl bg-amber-50/80 border border-amber-200/60 px-4 py-3 text-sm text-amber-700 flex items-start gap-3"
              role="status"
              aria-live="polite"
            >
              <Lock className="w-4 h-4 shrink-0 mt-0.5" />
              <span>
                Signed in. Secure key setup is deferred and will complete in a
                later step — you can use the dashboard normally.
              </span>
            </div>
          )}

          <form
            onSubmit={handleLogin}
            aria-label="Sign in form"
            className="space-y-4"
          >
            <div>
              <label
                htmlFor="email"
                className="block text-sm font-medium text-slate-700 mb-1.5"
              >
                Email
              </label>
              <div className="relative">
                <User className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-slate-400" />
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
                  className="w-full pl-10 pr-4 py-3 rounded-xl border border-slate-200 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 border-slate-200 dark:border-slate-600 focus:outline-none focus:ring-2 focus:ring-[#667eea]/20 dark:focus:ring-violet-500/30 focus:border-[#667eea] dark:focus:border-violet-400 transition-all text-sm disabled:opacity-50 disabled:cursor-not-allowed"
                />
              </div>
            </div>

            <div>
              <label
                htmlFor="password"
                className="block text-sm font-medium text-slate-700 mb-1.5"
              >
                Password
              </label>
              <div className="relative">
                <Lock className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-slate-400" />
                <input
                  type={showPassword ? 'text' : 'password'}
                  id="password"
                  name="password"
                  placeholder="Enter your password"
                  autoComplete="current-password"
                  aria-required="true"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  disabled={loading}
                  className="w-full pl-10 pr-10 py-3 rounded-xl border border-slate-200 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 border-slate-200 dark:border-slate-600 focus:outline-none focus:ring-2 focus:ring-[#667eea]/20 dark:focus:ring-violet-500/30 focus:border-[#667eea] dark:focus:border-violet-400 transition-all text-sm disabled:opacity-50 disabled:cursor-not-allowed"
                />
                <button
                  type="button"
                  tabIndex={-1}
                  onClick={() => setShowPassword((v) => !v)}
                  className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 transition-colors"
                  aria-label={showPassword ? 'Hide password' : 'Show password'}
                >
                  {showPassword ? (
                    <EyeOff className="w-4 h-4" />
                  ) : (
                    <Eye className="w-4 h-4" />
                  )}
                </button>
              </div>
            </div>

            <div className="flex items-center justify-between text-sm">
              <label className="flex items-center gap-2 text-slate-600 cursor-pointer select-none">
                <input
                  type="checkbox"
                  id="remember"
                  name="remember"
                  className="w-4 h-4 rounded border-slate-300 text-[#667eea] focus:ring-[#667eea]/20 accent-violet-600"
                />
                <span>Remember me</span>
              </label>
              <a
                href="/auth/forgot-password"
                className="text-[#667eea] hover:text-[#5a3fa8] font-medium hover:underline transition-colors"
              >
                Forgot password?
              </a>
            </div>

            <button
              type="submit"
              disabled={loading || !opaqueReady}
              className="w-full py-3 px-4 rounded-xl bg-gradient-to-r from-[#667eea] to-[#764ba2] text-white font-semibold text-sm shadow-lg shadow-[#667eea]/20 hover:shadow-violet-600/30 hover:brightness-110 active:scale-[0.99] transition-all duration-200 disabled:opacity-50 disabled:cursor-not-allowed disabled:hover:brightness-100"
            >
              {loading ? 'Signing in…' : 'Sign In'}
            </button>
          </form>

          <div className="mt-6 text-center text-xs text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <Lock className="w-3 h-3" />
              Your password never leaves your device — pure OPAQUE PAKE
              authentication
            </span>
          </div>

          <div className="mt-6 pt-6 border-t border-slate-100 text-center text-sm text-slate-500">
            <span>Don't have an account? </span>
            <a
              href="/auth/register"
              className="text-[#667eea] hover:text-[#5a3fa8] font-semibold hover:underline transition-colors"
            >
              Create one
            </a>
          </div>

          {/* Authenticated actions */}
          {hasToken && (
            <div className="mt-6 pt-6 border-t border-slate-100 flex gap-3">
              <a
                href="/dashboard"
                className="flex-1 text-center py-2.5 px-4 rounded-xl bg-gradient-to-r from-[#667eea] to-[#764ba2] text-white font-semibold text-sm shadow-md shadow-violet-600/15 hover:shadow-violet-600/25 transition-all duration-200 hover:brightness-110"
              >
                Go to Dashboard
              </a>
              <button
                type="button"
                onClick={handleLogout}
                className="flex-1 py-2.5 px-4 rounded-xl bg-white text-[#667eea] font-semibold text-sm border border-[#c4b5fd] hover:bg-[#f0f3ff] hover:border-violet-300 transition-all duration-200"
                aria-label="Sign out"
              >
                Sign Out
              </button>
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
