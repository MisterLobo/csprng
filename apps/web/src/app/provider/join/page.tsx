'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { JourneyApiError, submitEvidence } from '@/lib/provider-journey/api';

export default function SelfJoinPage() {
  const router = useRouter();
  const [licenseNumber, setLicenseNumber] = useState('');
  const [certificationBody, setCertificationBody] = useState('');
  const [expiryDate, setExpiryDate] = useState('');
  const [loading, setLoading] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);

  const handleSubmit = async (evidence: {
    licenseNumber: string;
    certificationBody: string;
    expiryDate: string;
  }) => {
    setLoading(true);
    setErrors([]);
    try {
      await submitEvidence(evidence);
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
        platform (license, certification body, expiry date). After submission
        you will be routed to the provider profile page.
      </p>

      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          const license = licenseNumber.trim();
          const certBody = certificationBody.trim();
          const expDate = expiryDate.trim();
          if (!license || !certBody || !expDate) {
            setErrors(['All fields are required.']);
            return;
          }
          handleSubmit({
            licenseNumber: license,
            certificationBody: certBody,
            expiryDate: expDate,
          });
        }}
        className="space-y-4"
      >
        <div className="space-y-2">
          <label className="block text-sm font-medium">
            License number
            <input
              type="text"
              name="license"
              required
              value={licenseNumber}
              onChange={(e) => setLicenseNumber(e.target.value)}
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
          <label className="block text-sm font-medium">
            Certification body
            <input
              type="text"
              name="cert-body"
              required
              value={certificationBody}
              onChange={(e) => setCertificationBody(e.target.value)}
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
          <label className="block text-sm font-medium">
            Expiry date (YYYY‑MM‑DD)
            <input
              type="date"
              name="exp-date"
              required
              value={expiryDate}
              onChange={(e) => setExpiryDate(e.target.value)}
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
        </div>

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

      {errors.length > 0 && (
        <div role="alert" className="text-sm text-red-600">
          {errors.join(', ')}
        </div>
      )}
    </section>
  );
}
