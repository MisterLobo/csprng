'use client';

import { useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  JourneyApiError,
  fetchIntakeRequirements,
  submitIntakeEvidence,
  type IntakeResponse,
} from '@/lib/provider-journey/api';

export default function SelfJoinPage() {
  const router = useRouter();
  const [intake, setIntake] = useState<IntakeResponse | null>(null);
  const [values, setValues] = useState<Record<string, string>>({});
  const [email, setEmail] = useState('');
  const [loading, setLoading] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const res = await fetchIntakeRequirements();
        if (!cancelled) setIntake(res);
      } catch (e) {
        if (!cancelled) {
          setErrors([
            e instanceof JourneyApiError ? e.message : 'Unknown error',
          ]);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const requirements = intake?.requirements ?? [];
  const missing = intake?.missing ?? [];

  const handleSubmit = async (
    email: string,
    evidence: Record<string, string>,
  ) => {
    setLoading(true);
    setErrors([]);
    try {
      const res = await submitIntakeEvidence({ email, evidence });
      if (res.missing && res.missing.length > 0) {
        setIntake(res);
        setErrors(
          res.missing.map((key) => `Missing required evidence: ${key}`),
        );
        return;
      }
      // Auto-release (user ruling, TKT-331 parent): the minted
      // redemption token rides the same response; consume it in
      // this session at the link page (?token=). Absent on the
      // general path, which keeps the profile route.
      if (res.redemption_token) {
        router.push(
          `/auth/provider-invite-accept?token=${encodeURIComponent(res.redemption_token)}`,
        );
        return;
      }
      router.push('/provider/profile');
    } catch (e) {
      setErrors([e instanceof JourneyApiError ? e.message : 'Unknown error']);
    } finally {
      setLoading(false);
    }
  };

  return (
    <section className="space-y-4 max-w-md mx-auto p-4">
      <h2 className="text-xl font-semibold">Self‑join intake</h2>
      <p className="text-sm text-muted-foreground">
        No invite token is required. Provide the evidence requested by the
        platform. After submission you will be routed to the provider profile
        page.
      </p>

      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          const evidence: Record<string, string> = {};
          for (const req of requirements) {
            const val = (values[req.key] ?? '').trim();
            if (!val) {
              setErrors(['All fields are required.']);
              return;
            }
            evidence[req.key] = val;
          }
          handleSubmit(email, evidence);
        }}
        className="space-y-4"
      >
        {intake && intake.attached ? (
          <div className="space-y-2">
            <label
              htmlFor="evidence-email"
              className="block text-sm font-medium"
            >
              Email
              <input
                id="evidence-email"
                type="email"
                name="email"
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                className="mt-1 block w-full rounded border px-3 py-2"
              />
            </label>
          </div>
        ) : null}

        {intake && requirements.length > 0 ? (
          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Evidence requested</legend>
            {requirements.map((req) => (
              <div key={req.key} className="space-y-2">
                <label
                  htmlFor={`evidence-${req.key}`}
                  className="block text-sm font-medium"
                >
                  {req.label}
                  <input
                    id={`evidence-${req.key}`}
                    type={req.expires ? 'date' : 'text'}
                    name={req.key}
                    required
                    value={values[req.key] ?? ''}
                    onChange={(e) =>
                      setValues((prev) => ({
                        ...prev,
                        [req.key]: e.target.value,
                      }))
                    }
                    className="mt-1 block w-full rounded border px-3 py-2"
                  />
                </label>
              </div>
            ))}
          </fieldset>
        ) : null}

        {intake && requirements.length === 0 && intake.attached ? (
          <p className="text-sm text-muted-foreground">
            No documents are required. You can confirm your details without
            additional evidence.
          </p>
        ) : null}

        {intake && requirements.length === 0 && !intake.attached ? (
          <p className="text-sm text-muted-foreground">
            The marketplace&rsquo;s requirements are asked once the provider
            joins a marketplace. You can continue now; we will ask for any
            required evidence at attach, not now.
          </p>
        ) : null}

        <div>
          <button
            type="submit"
            disabled={loading}
            className="rounded border px-4 py-2 hover:bg-primary/10 focus-visible:outline focus-visible:ring-2 focus-visible:ring-primary"
          >
            {loading ? 'Submitting' : 'Submit'}
          </button>
        </div>
      </form>

      {loading ? (
        <p
          role="status"
          aria-live="polite"
          className="text-sm text-muted-foreground"
        >
          Submitting evidence
        </p>
      ) : null}

      {missing.length > 0 ? (
        <div role="alert" className="text-sm text-red-600">
          {missing.join(', ')}
        </div>
      ) : null}

      {errors.length > 0 ? (
        <div role="alert" className="text-sm text-red-600">
          {errors.join(', ')}
        </div>
      ) : null}
    </section>
  );
}
