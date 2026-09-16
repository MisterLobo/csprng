/* Root landing page: Discovery / Search Pipeline (Phase 1)
   Layout follows docs/design/discovery/index.html mockup.
   References: TKT-106a (client pipeline), ADR-018 D2. */

import { PipelineDemo } from './page-pipeline-demo';

export default function Index() {
  return (
    <div className="min-h-screen bg-[#fafafa] text-[#111827] dark:bg-slate-950 dark:text-slate-100 transition-colors duration-300">
      {/* Header */}
      <header
        className="sticky top-0 z-50 flex items-center justify-between border-b border-[#f3f4f6] bg-white/90 px-6 py-4 backdrop-blur-md dark:border-slate-800 dark:bg-slate-950/90"
        role="banner"
      >
        <a
          href="#"
          className="text-xl font-bold tracking-tight text-[#111827] dark:text-white"
        >
          csprng
          <span className="bg-gradient-to-r from-[#6366f1] to-[#8b5cf6] bg-clip-text text-transparent">
            .
          </span>
        </a>
        <nav aria-label="Main navigation">
          <a
            href="#"
            className="rounded-lg px-3 py-2 text-sm font-medium text-[#4b5563] transition hover:bg-[#f3f4f6] hover:text-[#111827] dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            Sign in
          </a>
        </nav>
      </header>

      <main>
        {/* Composer / Hero */}
        <section className="mx-auto max-w-[680px] px-4 pt-16 pb-4">
          <h1 className="text-center text-3xl font-bold leading-tight tracking-tight sm:text-[2.5rem] md:text-[3rem]">
            Find the right provider
          </h1>
          <p className="mt-3 text-center text-base text-[#4b5563] dark:text-slate-400 md:text-lg">
            Describe what you need in plain language. Your search is private and
            secure.
          </p>
        </section>

        {/* Search Card */}
        <section
          className="mx-auto max-w-[680px] px-4 pb-16"
          aria-label="Search"
        >
          <div className="rounded-[1.5rem] border border-[#f3f4f6] bg-white p-6 shadow-[0_20px_25px_-5px_rgba(0,0,0,0.08),0_8px_10px_-6px_rgba(0,0,0,0.04)] dark:border-slate-800 dark:bg-slate-900">
            <PipelineDemo />

            {/* Privacy feedback tags (design mockup) */}
            <div className="mt-4 flex flex-wrap items-center gap-2 rounded-xl bg-[#ecfdf5] px-3 py-2 text-xs text-[#059669] dark:bg-[#059669]/10 dark:text-emerald-300">
              <span className="w-full text-[10px] font-semibold uppercase tracking-wide">
                We kept private:
              </span>
              <span className="inline-flex items-center gap-1 rounded-full bg-white/70 px-2 py-0.5 text-[11px] font-medium ring-1 ring-[#059669]/20 dark:bg-slate-800/50 dark:ring-[#059669]/30">
                ✓ John (name)
              </span>
              <span className="inline-flex items-center gap-1 rounded-full bg-white/70 px-2 py-0.5 text-[11px] font-medium ring-1 ring-[#059669]/20 dark:bg-slate-800/50 dark:ring-[#059669]/30">
                ✓ john@email.com (contact)
              </span>
            </div>

            {/* Trust badge (design mockup) */}
            <div className="mt-4 inline-flex items-center gap-2 rounded-full bg-gradient-to-r from-[#eef2ff] to-[#e0e7ff] px-3 py-1.5 text-xs font-semibold text-[#6366f1] ring-1 ring-[#6366f1]/20 dark:from-[#6366f1]/20 dark:to-[#6366f1]/10 dark:text-indigo-300 dark:ring-[#6366f1]/20">
              <svg
                width="14"
                height="14"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="2.5"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
              </svg>
              Content checked for policy compliance
            </div>
          </div>

          {/* Privacy Note */}
          <div className="mt-4 text-center text-xs text-[#9ca3af] dark:text-slate-500">
            <p>
              <strong className="text-[#059669] dark:text-emerald-400">
                Your personal details stay private.
              </strong>{' '}
              Names and contact info are never shared in searches.
            </p>
          </div>
        </section>

        {/* Trust Section */}
        <section
          className="border-y border-[#f3f4f6] bg-gradient-to-b from-[#fafafa] to-[#f3f4f6] px-4 py-14 dark:border-slate-800 dark:from-slate-950 dark:to-slate-900"
          aria-label="Privacy protection"
        >
          <div className="mx-auto max-w-[680px]">
            <h2 className="text-center text-sm font-semibold uppercase tracking-[0.05em] text-[#4b5563] dark:text-slate-400">
              Your search is protected
            </h2>
            <div className="mt-8 flex flex-wrap items-center justify-center gap-4 md:gap-6">
              <div className="flex flex-col items-center gap-2 text-center">
                <div className="flex h-12 w-12 items-center justify-center rounded-xl bg-white text-xl shadow-md ring-1 ring-[#f3f4f6] dark:bg-slate-800 dark:ring-slate-700">
                  ✍️
                </div>
                <span className="text-xs font-medium text-[#9ca3af] dark:text-slate-400">
                  Your words
                </span>
              </div>
              <span className="hidden text-xl text-[#9ca3af] opacity-50 md:block">
                →
              </span>
              <div className="flex flex-col items-center gap-2 text-center">
                <div className="flex h-12 w-12 items-center justify-center rounded-xl bg-white text-xl shadow-md ring-1 ring-[#f3f4f6] dark:bg-slate-800 dark:ring-slate-700">
                  🛡️
                </div>
                <span className="text-xs font-medium text-[#9ca3af] dark:text-slate-400">
                  Protected
                </span>
              </div>
              <span className="hidden text-xl text-[#9ca3af] opacity-50 md:block">
                →
              </span>
              <div className="flex flex-col items-center gap-2 text-center">
                <div className="flex h-12 w-12 items-center justify-center rounded-xl bg-white text-xl shadow-md ring-1 ring-[#f3f4f6] dark:bg-slate-800 dark:ring-slate-700">
                  ☁️
                </div>
                <span className="text-xs font-medium text-[#9ca3af] dark:text-slate-400">
                  Private search
                </span>
              </div>
            </div>
          </div>
        </section>

        {/* Example Searches */}
        <section
          className="mx-auto max-w-[680px] px-4 py-14"
          aria-label="Example searches"
        >
          <h3 className="text-sm font-semibold text-[#4b5563] dark:text-slate-300">
            Example searches
          </h3>
          <div className="mt-4 space-y-3">
            {[
              {
                icon: '📚',
                label: 'Math tutor for Friday exams, Latin, 6PM EST',
              },
              {
                icon: '👶',
                label: 'English tutor for my 6yo kid available Saturday',
              },
              {
                icon: '💪',
                label:
                  'Certified personal trainer, mornings, experience with knee injury',
              },
            ].map((example) => (
              <a
                key={example.label}
                href="#"
                className="flex items-center gap-3 rounded-xl border border-[#e5e7eb] bg-white px-4 py-4 text-sm text-[#4b5563] shadow-sm transition hover:-translate-y-[2px] hover:border-[#6366f1] hover:shadow-lg hover:text-[#111827] dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:border-[#6366f1] dark:hover:text-white"
              >
                <span className="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-[#eef2ff] text-base dark:bg-[#6366f1]/20">
                  {example.icon}
                </span>
                <span>
                  <em className="font-medium text-[#6366f1] not-italic">
                    Search:
                  </em>{' '}
                  &ldquo;{example.label}&rdquo;
                </span>
              </a>
            ))}
          </div>
        </section>
      </main>

      {/* Footer */}
      <footer className="border-t border-[#f3f4f6] bg-white px-6 py-6 text-center text-xs text-[#9ca3af] dark:border-slate-800 dark:bg-slate-950 dark:text-slate-500">
        <p className="inline-flex items-center gap-1">
          <svg
            width="12"
            height="12"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.5"
            strokeLinecap="round"
            strokeLinejoin="round"
            className="text-[#059669]"
          >
            <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
            <path d="M7 11V7a5 5 0 0 1 10 0v4" />
          </svg>
          Your privacy is protected. No personal information leaves this device.
        </p>
      </footer>
    </div>
  );
}
