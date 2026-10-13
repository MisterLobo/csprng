'use client';

import { useState } from 'react';
import { submitEvidence } from '@/lib/provider-journey/api';
import { MOBILE_EDITOR_VIEWPORT_WIDTH } from '@/app/provider/availability/mobile-editor';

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
    <section>
      <h2>Self‑join intake</h2>
      <p>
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
      >
        <label>
          License number
          <br />
          <input type="text" name="license" required />
        </label>
        <label>
          Certification body
          <br />
          <input type="text" name="cert-body" required />
        </label>
        <label>
          Expiry date (YYYY‑MM‑DD)
          <br />
          <input type="date" name="exp-date" required />
        </label>
        <button type="submit" disabled={loading}>
          Submit
        </button>
      </form>

      {errors.length > 0 && <p style={{ color: 'red' }}>{errors.join(', ')}</p>}
    </section>
  );
}
