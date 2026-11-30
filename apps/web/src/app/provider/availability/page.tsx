'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';
import { getCachedToken } from '@/lib/token-store';
import { AvailabilityForm } from './availability-form';

export default function ProviderAvailabilityPage() {
  const router = useRouter();

  // Wizard amendment (TKT-331i): the availability form is the wizard's
  // final stage. A visit without a minted JWT (no completed ceremony +
  // unified login) is a caller into the wizard, not an availability
  // session — redirect to /provider/join, which resumes at the intake
  // stage. Mirrors the profile route's handling.
  useEffect(() => {
    if (!getCachedToken()) {
      router.replace('/provider/join');
    }
  }, [router]);

  return <AvailabilityForm />;
}
