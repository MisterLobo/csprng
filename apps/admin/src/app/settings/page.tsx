import { redirect } from 'next/navigation';

/** Canonical settings route lives under /settings/tenant (AC5 nesting). */
export default function SettingsIndex() {
  redirect('/settings/tenant');
}
