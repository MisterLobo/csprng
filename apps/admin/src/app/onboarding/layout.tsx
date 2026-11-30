import type { Metadata } from 'next';

export const metadata: Metadata = {
  title: 'Set up your organization | Csprng',
  description:
    'Tenant onboarding: configure your organization, invite your team, and choose a plan.',
};

export default function OnboardingLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return children;
}
