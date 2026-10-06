'use client';

import { useState, useEffect, useCallback } from 'react';
import { useRouter } from 'next/navigation';
import { ShieldCheck, User, Lock } from 'lucide-react';
import {
  initOpaque,
  startOpaqueRegistration,
  finishOpaqueRegistration,
  extractEnrollmentExportKey,
} from '@/lib/opaque-client';
import { authApi } from '@/lib/auth/api';
import { loadCryptoBackend } from '@/lib/crk/wasm-crypto';
import { base64ToBytes, runPostEnrollmentCeremony } from '@/lib/crk/ceremony';

type CeremonyState = 'idle' | 'ready' | 'deferred';

export default function AuthRegisterPage() {
  const router = useRouter();
  const [fullName, setFullName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [success, setSuccess] = useState(false);
  const [opaqueReady, setOpaqueReady] = useState(false);
  const [ceremony, setCeremony] = useState<CeremonyState>('idle');

  useEffect(() => {
    initOpaque()
      .then(() => setOpaqueReady(true))
      .catch(() => {
        // OPAQUE init failure is non-fatal; the register button stays disabled.
      });
  }, []);

  const handleRegister = useCallback(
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
        if (!email.trim() || !password.trim() || !fullName.trim()) {
          throw new Error('All fields are required.');
        }

        const { clientRegistrationState, registrationRequest } =
          startOpaqueRegistration(password);

        const startResult = await authApi.authEnrollStart(
          email.trim(),
          registrationRequest,
        );

        console.log(startResult);

        const finishResult = finishOpaqueRegistration(
          clientRegistrationState,
          startResult.registration_response,
          password,
        );
        if (!finishResult) {
          throw new Error('Failed to complete registration.');
        }

        await authApi.authEnrollFinish(
          email.trim(),
          finishResult.registrationRecord,
        );

        // TKT-125 Phase 1: post-enrollment CRK ceremony hook (client-only).
        // Runs AFTER OPAQUE enrollment succeeds; the protocol flow above is
        // untouched. Registration success never depends on it: the tenant
        // context comes from TKT-141 and the export→rootKEK step awaits the
        // TKT-070/ADR-017 pin, so any failure degrades to `deferred` and the
        // user still proceeds to login. No fetch is wired (no endpoint).
        try {
          const exportKeyB64 = extractEnrollmentExportKey(finishResult);
          const backend = await loadCryptoBackend();
          // OPAQUE payloads are base64 (standard or URL-safe alphabet).
          const exportKey = base64ToBytes(
            exportKeyB64.replace(/-/g, '+').replace(/_/g, '/'),
          );
          // Tenant context is server-assigned (TKT-141 substrate missing):
          // empty values route to the deferred path via context validation.
          // rootKEK derivation is still UNPINNED (TKT-070 / ADR-017), so
          // the caller passes a placeholder; the ceremony will throw and
          // the catch below defers to login.
          await runPostEnrollmentCeremony(
            backend,
            exportKey,
            new Uint8Array(32),
            { tenantId: '', sub: '' },
            new Uint8Array(32),
          );
          setCeremony('ready');
        } catch {
          setCeremony('deferred');
        }

        setSuccess(true);
        router.replace('/auth/login');
      } catch (err) {
        console.error('error:', err);
        setError(
          'Registration failed. Please try again or contact support if the problem persists.',
        );
      } finally {
        setLoading(false);
      }
    },
    [email, password, fullName, opaqueReady, router],
  );

  return (
    <main className="min-h-screen bg-gradient-to-br from-violet-50 via-slate-50 to-violet-100 dark:from-violet-950 dark:via-slate-950 dark:to-violet-950 flex items-center justify-center px-4 py-12 sm:px-6 lg:px-8">
      <div className="w-full max-w-md bg-white/80 dark:bg-slate-900/90 backdrop-blur-xl rounded-3xl shadow-2xl shadow-violet-900/10 dark:shadow-slate-950/20 border border-white/20 dark:border-slate-800/60 p-8 sm:p-10 relative overflow-hidden">
        <div className="absolute -top-20 -right-20 w-48 h-48 rounded-full bg-gradient-to-br from-[#667eea]/20 to-[#764ba2]/10 dark:from-violet-400/20 dark:to-violet-600/10 blur-3xl pointer-events-none" />

        <div className="relative z-10">
          <div className="text-center mb-8">
            <div className="inline-flex items-center justify-center w-16 h-16 rounded-2xl bg-gradient-to-br from-[#667eea] to-[#764ba2] shadow-lg shadow-[#667eea]/20 mb-6">
              <ShieldCheck className="w-8 h-8 text-white" />
            </div>
            <h1 className="text-3xl font-extrabold tracking-tight text-slate-900 dark:text-slate-100 mb-2">
              Create Account
            </h1>
            <p className="text-slate-500 dark:text-slate-400 text-base">
              Join the platform with privacy-first authentication
            </p>
          </div>

          {error && (
            <div
              className="mb-6 rounded-xl bg-rose-50/80 border border-rose-200/60 px-4 py-3 text-sm text-rose-600 flex items-start gap-3"
              role="alert"
              aria-live="polite"
            >
              <Lock className="w-4 h-4 shrink-0 mt-0.5" />
              <span>{error}</span>
            </div>
          )}

          {success && (
            <div
              className="mb-6 rounded-xl bg-emerald-50/80 border border-emerald-200/60 px-4 py-3 text-sm text-emerald-700 flex items-start gap-3"
              role="status"
              aria-live="polite"
            >
              <ShieldCheck className="w-4 h-4 shrink-0 mt-0.5" />
              <span>Registration successful! Redirecting to login…</span>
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
                Account created. Secure key setup is deferred and will complete
                in a later step — you can sign in normally.
              </span>
            </div>
          )}

          <form onSubmit={handleRegister} className="space-y-4">
            <div>
              <label
                htmlFor="fullName"
                className="block text-sm font-medium text-slate-700 dark:text-slate-300 mb-1.5"
              >
                Full name
              </label>
              <div className="relative">
                <User className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-slate-400 dark:text-slate-500" />
                <input
                  type="text"
                  id="fullName"
                  name="fullName"
                  placeholder="Alex Rivera"
                  autoComplete="name"
                  aria-required="true"
                  value={fullName}
                  onChange={(e) => setFullName(e.target.value)}
                  disabled={loading}
                  className="w-full pl-10 pr-4 py-3 rounded-xl border border-slate-200 dark:border-slate-600 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 focus:outline-none focus:ring-2 focus:ring-[#667eea]/20 dark:focus:ring-violet-500/30 focus:border-[#667eea] dark:focus:border-violet-400 transition-all text-sm disabled:opacity-50 disabled:cursor-not-allowed"
                />
              </div>
            </div>

            <div>
              <label
                htmlFor="email"
                className="block text-sm font-medium text-slate-700 dark:text-slate-300 mb-1.5"
              >
                Email
              </label>
              <div className="relative">
                <User className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-slate-400 dark:text-slate-500" />
                <input
                  type="email"
                  id="email"
                  name="email"
                  placeholder="alex@example.com"
                  autoComplete="email"
                  aria-required="true"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  disabled={loading}
                  className="w-full pl-10 pr-4 py-3 rounded-xl border border-slate-200 dark:border-slate-600 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 focus:outline-none focus:ring-2 focus:ring-[#667eea]/20 dark:focus:ring-violet-500/30 focus:border-[#667eea] dark:focus:border-violet-400 transition-all text-sm disabled:opacity-50 disabled:cursor-not-allowed"
                />
              </div>
            </div>

            <div>
              <label
                htmlFor="password"
                className="block text-sm font-medium text-slate-700 dark:text-slate-300 mb-1.5"
              >
                Password
              </label>
              <div className="relative">
                <Lock className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-slate-400 dark:text-slate-500" />
                <input
                  type="password"
                  id="password"
                  name="password"
                  placeholder="Create a password"
                  autoComplete="new-password"
                  aria-required="true"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  disabled={loading}
                  className="w-full pl-10 pr-4 py-3 rounded-xl border border-slate-200 dark:border-slate-600 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 focus:outline-none focus:ring-2 focus:ring-[#667eea]/20 dark:focus:ring-violet-500/30 focus:border-[#667eea] dark:focus:border-violet-400 transition-all text-sm disabled:opacity-50 disabled:cursor-not-allowed"
                />
              </div>
            </div>

            <label className="flex items-start gap-2 text-slate-600 dark:text-slate-400 cursor-pointer select-none">
              <input
                type="checkbox"
                id="terms"
                name="terms"
                className="w-4 h-4 rounded border-slate-300 dark:border-slate-600 text-[#667eea] focus:ring-[#667eea]/20 accent-violet-600 mt-0.5"
              />
              <span className="text-sm">I agree to the Terms of Service</span>
            </label>

            <button
              type="submit"
              disabled={loading || !opaqueReady}
              className="w-full py-3 px-4 rounded-xl bg-gradient-to-r from-[#667eea] to-[#764ba2] text-white font-semibold text-sm shadow-lg shadow-[#667eea]/20 hover:shadow-violet-600/30 hover:brightness-110 active:scale-[0.99] transition-all duration-200 disabled:opacity-50 disabled:cursor-not-allowed disabled:hover:brightness-100"
            >
              {loading ? 'Creating Account…' : 'Create Account'}
            </button>
          </form>

          <div className="mt-6 text-center text-xs text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <Lock className="w-3 h-3" />
              Your password never leaves your device — pure OPAQUE PAKE
              authentication
            </span>
          </div>

          <div className="mt-6 pt-6 border-t border-slate-100 dark:border-slate-800 text-center text-sm text-slate-500 dark:text-slate-400">
            <span>Already have an account? </span>
            <a
              href="/auth/login"
              className="text-[#667eea] hover:text-[#5a3fa8] font-semibold hover:underline transition-colors"
            >
              Sign in
            </a>
          </div>
        </div>
      </div>
    </main>
  );
}
