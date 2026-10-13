'use client';

import { useState } from 'react';
import { submitEvidence } from '@/lib/provider-journey/api';

export default function SelfJoinPage() {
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
      // route to profile on success (implementation-detail: navigate)
      // window.location.href = "/provider/profile";
    } catch (e: any) {
      setErrors(e.response?.data?.errors ?? ['Unknown error']);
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
        onSubmit={(e) => {
          e.preventDefault();
          const license = (
            e.target.elements.namedItem('license') as HTMLInputElement
          ).value.trim();
          const certBody = (
            e.target.elements.namedItem('cert-body') as HTMLInputElement
          ).value.trim();
          const expDate = (
            e.target.elements.namedItem('exp-date') as HTMLInputElement
          ).value.trim();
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
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
          <label className="block text-sm font-medium">
            Certification body
            <input
              type="text"
              name="cert-body"
              required
              className="mt-1 block w-full rounded border px-3 py-2"
            />
          </label>
          <label className="block text-sm font-medium">
            Expiry date (YYYY‑MM‑DD)
            <input
              type="date"
              name="exp-date"
              required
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
            Submit
          </button>
        </div>
      </form>

      {errors.length > 0 && (
        <p className="text-sm text-red-600">{errors.join(', ')}</p>
      )}
    </section>
  );
}
