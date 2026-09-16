'use client';
import { Lock } from 'lucide-react';
import {
  AuthCard,
  authInputClass,
  authLabelClass,
  authPrimaryBtnClass,
} from '../AuthCard';

export default function AuthResetPasswordPage() {
  return (
    <AuthCard
      icon={<Lock className="h-8 w-8 text-white" />}
      title="Reset Password"
      subtitle="Set a new secure password"
    >
      <form
        aria-label="Reset password form"
        onSubmit={(e) => e.preventDefault()}
      >
        <div className="mb-4">
          <label htmlFor="newPassword" className={authLabelClass}>
            New password
          </label>
          <input
            type="password"
            id="newPassword"
            name="newPassword"
            placeholder="Enter new password"
            autoComplete="new-password"
            aria-required="true"
            className={authInputClass}
          />
        </div>
        <div className="mb-4">
          <label htmlFor="confirmPassword" className={authLabelClass}>
            Confirm password
          </label>
          <input
            type="password"
            id="confirmPassword"
            name="confirmPassword"
            placeholder="Confirm new password"
            autoComplete="new-password"
            aria-required="true"
            className={authInputClass}
          />
        </div>
        <button
          type="submit"
          className={authPrimaryBtnClass}
          aria-label="Reset password with OPAQUE authentication"
        >
          Reset Password
        </button>
      </form>
      <p
        className="mt-4 flex items-center justify-center gap-1.5 text-center text-xs text-slate-500 dark:text-slate-400"
        role="contentinfo"
      >
        🔒 Your password is never sent to our servers
      </p>
    </AuthCard>
  );
}
