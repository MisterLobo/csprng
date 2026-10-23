'use client';

import { useState, useEffect } from 'react';
import { useRouter } from 'next/navigation';
import {
  issueOtp,
  verifyOtp,
  writeProvisionalSession,
  type ProvisionalSession,
} from '@/lib/provisional/api';

const STORAGE_KEY = 'csprng_provisional_session';

export default function ProvisionalPage() {
  const router = useRouter();
  const [email, setEmail] = useState('');
  const [challengeId, setChallengeId] = useState<string | null>(null);
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [expiresIn, setExpiresIn] = useState<number | null>(null);

  // Zero-residue: clear on expiry (24h) timer; here OTP code 600s.
  useEffect(() => {
    if (!challengeId || !expiresIn) return;
    const t = window.setTimeout(() => {
      setChallengeId(null);
      setCode('');
      setError('Code expired. Please request a new one.');
    }, expiresIn * 1000);
    return () => window.clearTimeout(t);
  }, [challengeId, expiresIn]);

  async function handleIssue(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    setLoading(true);
    try {
      const res = await issueOtp(email);
      setChallengeId(res.challenge_id);
      setExpiresIn(res.expires_in);
    } catch (err) {
      setError('Could not send code. Please try again.');
    } finally {
      setLoading(false);
    }
  }

  async function handleVerify(e: React.FormEvent) {
    e.preventDefault();
    if (!challengeId) return;
    setError(null);
    setLoading(true);
    try {
      const res = await verifyOtp(challengeId, code);
      const session: ProvisionalSession = {
        token: res.session_token,
        expiresAt: new Date(res.expires_at).getTime(),
      };
      writeProvisionalSession(session);
      // zero-residue timer for session (24h)
      window.setTimeout(
        () => {
          if (typeof window !== 'undefined') {
            window.sessionStorage.removeItem(STORAGE_KEY);
            window.dispatchEvent(new Event('provisional:session:expired'));
          }
        },
        Math.max(0, session.expiresAt - Date.now()),
      );
      router.push('/booking?provisional=1');
    } catch (err) {
      setError('Invalid or expired code. Please try again.');
    } finally {
      setLoading(false);
    }
  }

  // unmount cleanup not removing active session; only expiry.

  return (
    <main className="mx-auto px-4 py-8 max-w-md">
      <h1 className="text-2xl font-bold mb-2">Provisional guest</h1>
      <p className="text-sm text-gray-600 mb-6">
        Enter your email to receive a code. No account created.
      </p>
      {!challengeId ? (
        <form onSubmit={handleIssue} className="space-y-3">
          <label className="block text-sm">
            <span className="block text-xs text-gray-500">Email</span>
            <input
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="border rounded px-2 py-1 w-full"
              aria-label="Email"
              required
            />
          </label>
          <button
            type="submit"
            disabled={loading}
            className="px-4 py-2 bg-blue-700 text-white rounded text-sm disabled:opacity-50"
          >
            Send code
          </button>
          {error && (
            <p className="text-red-600 text-sm" role="alert">
              {error}
            </p>
          )}
        </form>
      ) : (
        <form onSubmit={handleVerify} className="space-y-3">
          <label className="block text-sm">
            <span className="block text-xs text-gray-500">Code</span>
            <input
              type="text"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              className="border rounded px-2 py-1 w-full"
              aria-label="OTP code"
              required
            />
          </label>
          <button
            type="submit"
            disabled={loading}
            className="px-4 py-2 bg-blue-700 text-white rounded text-sm disabled:opacity-50"
          >
            Verify
          </button>
          {error && (
            <p className="text-red-600 text-sm" role="alert">
              {error}
            </p>
          )}
        </form>
      )}
    </main>
  );
}
