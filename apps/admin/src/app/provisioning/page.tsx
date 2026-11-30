import { redirect } from 'next/navigation';

/** Canonical provisioning route lives under /provisioning/status (AC5 nesting). */
export default function ProvisioningIndex() {
  redirect('/provisioning/status');
}
