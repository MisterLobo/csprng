'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';
import { getCachedToken } from '@/lib/token-store';
import { ProfileForm } from './profile-form';

export default function ProviderProfilePage() {
  const router = useRouter();

  // Wizard amendment (TKT-331i): the profile form is the wizard's final
  // stage. A visit without a minted JWT (no completed ceremony + unified
  // login) is a caller into the wizard, not a profile session — redirect
  // to /provider/join, which resumes at the intake stage.
  useEffect(() => {
    if (!getCachedToken()) {
      router.replace('/provider/join');
    }
  }, [router]);

  // TKT-051o (Plan step 3): one-time provider long-term key provisioning.
  //
  // The provider client generates the keypair and posts the wrapped
  // material via `provisionProviderKeys`
  // (`apps/web/src/lib/crk/provision-provider-keys.ts`), which the
  // post-join ceremony surface invokes once the CRK is available.
  // The one-time check is `isProviderKeyProvisioned` there — skip ONLY on a
  // valid 32 B pubkey; the two-byte `'[]'` default is NOT provisioned.
  //
  // Best-effort and fail-closed BY CONSTRUCTION (mirrors the post-join
  // ceremony gate): this surface holds no CRK handle — the CRK exists only
  // inside the identity ceremony's call frame and is dropped after the
  // birth — and no own-row pubkey source (the gateway pubkey reads need a
  // caller-named provider id, which this request must never carry). So the
  // trigger defers rather than minting a CRK on the side (ticket Risk:
  // CRK availability). A hard refresh wipes the in-memory bearer the same
  // way the post-join gate does; the provisioning then stays deferred,
  // exactly as a deferred store write does. The decision and its reasoning
  // are recorded in the TKT-051o decision log (2026-11-04).
  useEffect(() => {
    if (!getCachedToken()) return;
  }, []);

  return <ProfileForm />;
}
