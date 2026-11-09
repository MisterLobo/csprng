'use client';

import { Suspense } from 'react';
import { ProviderJoinWizard } from './provider-join-wizard';

export default function SelfJoinPage() {
  return (
    <Suspense fallback={<div role="status">Loading</div>}>
      <ProviderJoinWizard />
    </Suspense>
  );
}
