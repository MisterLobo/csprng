'use client';
import { KeyRound } from 'lucide-react';
import {
  AuthCard,
  AuthFooterLink,
  authInputClass,
  authLabelClass,
  authPrimaryBtnClass,
} from '../AuthCard';

export default function AuthForgotPasswordPage() {
  return (
    <AuthCard
      icon={<KeyRound className="h-8 w-8 text-white" />}
      title="Forgot Password"
      subtitle="We'll help you recover access"
    >
      <p className="mb-6 rounded-xl border border-sky-200/60 bg-sky-50/80 px-4 py-3 text-sm text-sky-700 dark:border-sky-500/30 dark:bg-sky-950/50 dark:text-sky-300">
        If an account exists for the provided email, instructions will be sent.
      </p>
      <form
        aria-label="Forgot password form"
        onSubmit={(e) => e.preventDefault()}
      >
        <div className="mb-4">
          <label htmlFor="email" className={authLabelClass}>
            Email
          </label>
          <input
            type="email"
            id="email"
            name="email"
            placeholder="alex@example.com"
            autoComplete="email"
            aria-required="true"
            className={authInputClass}
          />
        </div>
        <button
          type="submit"
          className={authPrimaryBtnClass}
          aria-label="Send recovery instructions"
        >
          Send Instructions
        </button>
      </form>
      <AuthFooterLink href="/auth/login" linkText="Back to sign in" />
    </AuthCard>
  );
}
