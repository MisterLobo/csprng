'use client';

/**
 * Tenant-admin dashboard — dummy mockup shell (TKT-316d Slice D).
 *
 * MOCK DATA: every number, name, booking, and activity row on this page is
 * invented sample filler. Nothing here is live data, nothing is fetched, and
 * no control works. Earnings stay anonymized (wireframes earnings-privacy
 * rule); exact figures belong on the payout page, never here.
 *
 * Three-way mock labeling (same as the TKT-314 mockup):
 *   1. visible banner at the top of the page,
 *   2. this HTML comment,
 *   3. the "Mock data" note adjacent to the KPI cards.
 */

// MOCK DATA — single constants object. Nothing on this page reads from a
// backend; every rendered value below derives from this object only.
export const MOCK_DATA = {
  kpis: [
    {
      label: 'Bookings (30d)',
      value: '128',
      delta: '▲ 12% vs prior period',
      tone: 'up',
    },
    {
      label: 'Upcoming this week',
      value: '24',
      delta: '3 pending holds',
      tone: 'flat',
    },
    {
      label: 'Earnings (anonymized)',
      value: '•••',
      delta: 'Anonymized on dashboards; exact on ',
      tone: 'flat',
      anonymized: true,
    },
    {
      label: 'Utilization',
      value: '76%',
      delta: '▼ 4% vs prior period',
      tone: 'down',
    },
  ],
  bookingsByDay: [
    { day: 'Mon', bookings: 18 },
    { day: 'Tue', bookings: 24 },
    { day: 'Wed', bookings: 32 },
    { day: 'Thu', bookings: 21 },
    { day: 'Fri', bookings: 34 },
    { day: 'Sat', bookings: 26 },
    { day: 'Sun', bookings: 29 },
  ],
  weeklyTrend: [12, 18, 15, 22, 28, 31, 27, 35],
  statusMix: [
    { label: 'Confirmed', value: 60, color: '#667eea' },
    { label: 'Held', value: 25, color: '#764ba2' },
    { label: 'Pending', value: 15, color: '#f59e0b' },
  ],
  statusMixTotal: 128,
  upcomingBookings: [
    {
      client: 'Mock Client A',
      service: 'Initial consult',
      when: 'Mon 10:00',
      status: 'Confirmed',
    },
    {
      client: 'Mock Client B',
      service: 'Follow-up',
      when: 'Mon 14:30',
      status: 'Confirmed',
    },
    {
      client: 'Mock Client C',
      service: 'Assessment',
      when: 'Tue 09:00',
      status: 'Pending',
    },
    {
      client: 'Mock Client D',
      service: 'Review session',
      when: 'Wed 11:00',
      status: 'Held',
    },
    {
      client: 'Mock Client E',
      service: 'Initial consult',
      when: 'Thu 16:00',
      status: 'Cancelled',
    },
  ],
  activity: [
    { text: 'Booking confirmed — Mock Client A', when: '2h ago' },
    { text: 'Hold placed — Mock Client D', when: '5h ago' },
    { text: 'Team invite accepted (mock)', when: 'Yesterday' },
    { text: 'Payout statement ready (mock)', when: 'Yesterday' },
    { text: 'Calendar sync completed (mock)', when: '2d ago' },
  ],
  health: [
    { name: 'Booking engine', status: 'operational', severity: 'ok' },
    { name: 'Calendar sync', status: 'operational', severity: 'ok' },
    { name: 'Payment webhooks', status: 'degraded (mock)', severity: 'warn' },
  ],
  progress: [
    { label: 'Onboarding checklist', display: '6 / 7 steps', width: 86 },
    { label: 'Weekly slot utilization', display: '76%', width: 76 },
    { label: 'Profile completeness', display: '92%', width: 92 },
  ],
  nav: [
    'Dashboard',
    'Bookings',
    'Calendar',
    'Team',
    'Billing',
    'Branding',
    'Settings',
    'System health',
  ],
} as const;

/** Smooth area-chart path (Catmull-Rom → cubic Bézier) derived from values. */
export function buildAreaPath(values: readonly number[]): string {
  const max = Math.max(...values, 1);
  const step = 320 / (values.length - 1);
  const pts = values.map((v, i) => [i * step, 118 - (v / max) * 92] as const);
  let line = `M${pts[0][0].toFixed(1)},${pts[0][1].toFixed(1)}`;
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[i - 1] ?? pts[i];
    const p1 = pts[i];
    const p2 = pts[i + 1];
    const p3 = pts[i + 2] ?? p2;
    const c1x = p1[0] + (p2[0] - p0[0]) / 6;
    const c1y = p1[1] + (p2[1] - p0[1]) / 6;
    const c2x = p2[0] - (p3[0] - p1[0]) / 6;
    const c2y = p2[1] - (p3[1] - p1[1]) / 6;
    line += ` C${c1x.toFixed(1)},${c1y.toFixed(1)} ${c2x.toFixed(1)},${c2y.toFixed(1)} ${p2[0].toFixed(1)},${p2[1].toFixed(1)}`;
  }
  return `${line} L320,140 L0,140 Z`;
}

/** Donut segment offsets (circumference units) derived from statusMix. */
export function buildDonutSegments(
  mix: readonly { value: number; color: string }[],
): Array<{ color: string; dash: string; offset: number }> {
  const circumference = 2 * Math.PI * 60;
  let acc = 0;
  return mix.map(({ value, color }) => {
    const length = (value / 100) * circumference;
    const segment = {
      color,
      dash: `${length.toFixed(1)} ${(circumference - length).toFixed(1)}`,
      offset: -acc,
    };
    acc += length;
    return segment;
  });
}

const CHIP_CLASS: Record<string, string> = {
  Confirmed:
    'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300',
  Pending:
    'bg-amber-50 text-amber-800 dark:bg-amber-500/10 dark:text-amber-200',
  Held: 'bg-violet-100 text-violet-800 dark:bg-violet-500/15 dark:text-violet-200',
  Cancelled: 'bg-rose-50 text-rose-700 dark:bg-rose-500/10 dark:text-rose-300',
};

const CARD =
  'rounded-card border border-slate-200 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-slate-900';
const MOCK_TAG =
  'ml-2 rounded-full bg-amber-100 px-2 py-0.5 align-middle text-[10px] font-bold uppercase tracking-wide text-amber-800 dark:bg-amber-900/60 dark:text-amber-200';
const CARD_TITLE =
  'mb-3 flex items-center text-sm font-semibold text-slate-900 dark:text-slate-100';
const MOCK_NOTE = 'mt-2 text-[11px] text-slate-500 dark:text-slate-400';

export default function TenantOnboardDashboardPage() {
  const maxBookings = Math.max(
    ...MOCK_DATA.bookingsByDay.map((d) => d.bookings),
  );
  const barWidth = 28;
  const barGap = 14;
  const donutSegments = buildDonutSegments(MOCK_DATA.statusMix);

  return (
    <div className="flex min-h-screen bg-slate-100 text-slate-800 dark:bg-slate-950 dark:text-slate-100">
      {/* MOCK DATA — invented sample filler throughout; nothing is fetched. */}
      {/* Sidebar chrome — inert navigation (dummy dashboard) */}
      <aside
        aria-label="Tenant admin navigation (mock)"
        className="flex w-56 shrink-0 flex-col gap-6 bg-slate-900 p-6 text-slate-200 dark:bg-slate-950 max-md:hidden"
      >
        <div className="flex items-center gap-2 text-[15px] font-bold text-white">
          <span
            aria-hidden
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg bg-gradient-to-br from-[#667eea] to-[#764ba2] text-sm"
          >
            C
          </span>
          CSPRNG Tenant
        </div>
        <nav aria-label="Dashboard sections (mock)">
          <ul className="m-0 list-none space-y-1 p-0 text-sm">
            {MOCK_DATA.nav.map((item) => (
              <li key={item}>
                <span
                  className={
                    item === 'Dashboard'
                      ? 'block rounded-md bg-gradient-to-br from-[#667eea] to-[#764ba2] px-3 py-2 font-medium text-white'
                      : 'block rounded-md px-3 py-2 font-medium text-slate-300'
                  }
                >
                  {item}
                </span>
              </li>
            ))}
          </ul>
        </nav>
        <div className="mt-auto border-t border-slate-700 pt-4 text-[13px]">
          <div>Mock Tenant Admin</div>
          <span className="mt-1 inline-block rounded bg-emerald-100 px-2 py-1 text-[11px] font-medium text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-200">
            b2.org_admin
          </span>
        </div>
      </aside>

      <div className="min-w-0 flex-1">
        {/* Topbar chrome — inert controls (dummy dashboard) */}
        <header className="flex items-center gap-3 border-b border-slate-200 bg-white px-4 py-3 dark:border-slate-800 dark:bg-slate-900 sm:px-7">
          <input
            type="search"
            placeholder="Search bookings, clients… (mock)"
            aria-label="Search bookings, clients (mock)"
            readOnly
            disabled
            className="w-full max-w-sm flex-1 rounded-input border border-slate-300 bg-slate-50 px-3 py-2 text-sm text-slate-600 disabled:cursor-not-allowed disabled:opacity-70 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300"
          />
          <span className="rounded-full bg-amber-100 px-3 py-1 text-[11px] font-semibold uppercase tracking-wide text-amber-800 dark:bg-amber-900/60 dark:text-amber-200">
            Mock data
          </span>
          <span className="flex-1" />
          <button
            type="button"
            className="rounded-input border border-slate-300 px-4 py-2 text-sm font-semibold text-slate-600 disabled:cursor-not-allowed disabled:opacity-60 dark:border-slate-700 dark:text-slate-300"
            disabled
            aria-disabled
          >
            Export
          </button>
          <button
            type="button"
            className="rounded-input bg-gradient-to-br from-[#667eea] to-[#764ba2] px-4 py-2 text-sm font-semibold text-white disabled:cursor-not-allowed disabled:opacity-60"
            disabled
            aria-disabled
          >
            New booking
          </button>
        </header>

        <main className="mx-auto max-w-6xl p-4 sm:p-8">
          <div className="mb-6 rounded-input border border-amber-300 border-l-4 border-l-amber-500 bg-orange-50 px-4 py-3 text-[13px] text-amber-900 dark:border-amber-800 dark:bg-amber-950/60 dark:text-amber-200">
            Dummy dashboard — no functionality · Mock data. Every control is
            inert, nothing is fetched, and all values are invented mock data
            (see the <code>MOCK DATA</code> note in the page source).
          </div>

          <div className="mb-6">
            <h1 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-slate-100">
              Tenant Admin — Dashboard (dummy mockup)
            </h1>
            <p className="mt-1 text-[15px] text-slate-500 dark:text-slate-400">
              Tenant-admin dashboard preview: bookings summary, anonymized
              earnings, and read-only system health. STUB — no real metrics are
              shown; sample values below are invented mock data.
            </p>
            <div className="mt-3 flex flex-wrap gap-2 text-xs font-semibold">
              <span className="rounded-full bg-indigo-50 px-3 py-1 text-[#764ba2] dark:bg-violet-500/10 dark:text-violet-200">
                B2 Organization Admin
              </span>
              <span className="rounded-full bg-emerald-50 px-3 py-1 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300">
                Tenant Admin / Ops
              </span>
              <span className="rounded-full bg-slate-100 px-3 py-1 text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                Dashboard · Stub
              </span>
              <span className="rounded-full bg-amber-100 px-3 py-1 text-amber-800 dark:bg-amber-900/60 dark:text-amber-200">
                Mock data
              </span>
            </div>
          </div>

          {/* KPI cards — invented sample values, labeled mock */}
          <section
            aria-label="Key metrics (mock)"
            className="grid grid-cols-2 gap-4 md:grid-cols-4"
          >
            {MOCK_DATA.kpis.map((kpi) => (
              <div key={kpi.label} className={CARD}>
                <div className="text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400">
                  {kpi.label}
                </div>
                <div className="mt-1 text-3xl font-bold text-slate-900 dark:text-slate-100">
                  {kpi.value}
                </div>
                <div
                  className={
                    kpi.tone === 'up'
                      ? 'mt-1 text-[13px] text-emerald-700 dark:text-emerald-400'
                      : kpi.tone === 'down'
                        ? 'mt-1 text-[13px] text-rose-700 dark:text-rose-400'
                        : 'mt-1 text-[13px] text-slate-500 dark:text-slate-400'
                  }
                >
                  {kpi.delta}
                  {'anonymized' in kpi && kpi.anonymized ? (
                    <a
                      href="#"
                      className="font-medium text-[#764ba2] underline-offset-2 hover:underline dark:text-violet-300"
                    >
                      See payout page
                    </a>
                  ) : null}
                </div>
              </div>
            ))}
          </section>
          <p className={MOCK_NOTE}>
            Mock data — dummy dashboard, no functionality. KPI values above are
            invented samples; the earnings amount is deliberately not shown
            (anonymized per wireframes).
          </p>

          {/* Charts — pure inline SVG derived from MOCK_DATA, no library */}
          <div className="mt-6 grid gap-6 lg:grid-cols-2">
            <div className={CARD}>
              <h2 className={CARD_TITLE}>
                Bookings by day
                <span className={MOCK_TAG}>MOCK DATA</span>
              </h2>
              <svg
                viewBox="0 0 320 140"
                width="100%"
                height="140"
                role="img"
                aria-label="Mock bar chart: bookings by day"
              >
                {MOCK_DATA.bookingsByDay.map((d, i) => {
                  const height = Math.round((d.bookings / maxBookings) * 110);
                  return (
                    <rect
                      key={d.day}
                      x={10 + i * (barWidth + barGap)}
                      y={130 - height}
                      width={barWidth}
                      height={height}
                      rx={3}
                      fill={d.bookings === maxBookings ? '#764ba2' : '#667eea'}
                    />
                  );
                })}
                <line
                  x1="0"
                  y1="130"
                  x2="320"
                  y2="130"
                  stroke="#e5e7eb"
                  strokeWidth="1"
                />
              </svg>
              <p className={MOCK_NOTE}>
                Mon–Sun, weighted by invented sample volume. Mock data.
              </p>
            </div>

            <div className={CARD}>
              <h2 className={CARD_TITLE}>
                Weekly trend
                <span className={MOCK_TAG}>MOCK DATA</span>
              </h2>
              <svg
                viewBox="0 0 320 140"
                width="100%"
                height="140"
                role="img"
                aria-label="Mock area chart: weekly trend"
              >
                <path
                  d={buildAreaPath(MOCK_DATA.weeklyTrend)}
                  fill="#eef2ff"
                  stroke="#667eea"
                  strokeWidth="2"
                />
                <line
                  x1="0"
                  y1="130"
                  x2="320"
                  y2="130"
                  stroke="#e5e7eb"
                  strokeWidth="1"
                />
              </svg>
              <p className={MOCK_NOTE}>
                Last 8 weeks, invented sample shape. Mock data.
              </p>
            </div>

            <div className={CARD}>
              <h2 className={CARD_TITLE}>
                Booking status mix
                <span className={MOCK_TAG}>MOCK DATA</span>
              </h2>
              <svg
                viewBox="0 0 160 160"
                width="160"
                height="160"
                role="img"
                aria-label="Mock donut chart: booking status mix"
              >
                <circle
                  cx="80"
                  cy="80"
                  r="60"
                  fill="none"
                  stroke="#e5e7eb"
                  strokeWidth="22"
                />
                {donutSegments.map((seg, i) => (
                  <circle
                    key={MOCK_DATA.statusMix[i].label}
                    cx="80"
                    cy="80"
                    r="60"
                    fill="none"
                    stroke={seg.color}
                    strokeWidth="22"
                    strokeDasharray={seg.dash}
                    strokeDashoffset={seg.offset}
                    transform="rotate(-90 80 80)"
                  />
                ))}
                <text
                  x="80"
                  y="76"
                  textAnchor="middle"
                  fontSize="15"
                  fontWeight="700"
                  fill="#111827"
                >
                  {MOCK_DATA.statusMixTotal}
                </text>
                <text
                  x="80"
                  y="94"
                  textAnchor="middle"
                  fontSize="10"
                  fill="#6b7280"
                >
                  mock total
                </text>
              </svg>
              <p className={MOCK_NOTE}>
                {MOCK_DATA.statusMix
                  .map((s) => `${s.label} ${s.value}%`)
                  .join(' · ')}{' '}
                (mock). Mock data.
              </p>
            </div>

            <div className={CARD}>
              <h2 className={CARD_TITLE}>
                System health (read-only)
                <span className={MOCK_TAG}>MOCK DATA</span>
              </h2>
              <div className="space-y-2 text-sm text-slate-600 dark:text-slate-300">
                {MOCK_DATA.health.map((row) => (
                  <p key={row.name} className="flex items-center gap-2">
                    <span
                      aria-hidden
                      className={`inline-block h-2.5 w-2.5 rounded-full ${
                        row.severity === 'ok'
                          ? 'bg-emerald-500'
                          : 'bg-amber-500'
                      }`}
                    />
                    {row.name} — {row.status}
                  </p>
                ))}
              </div>
              <p className={MOCK_NOTE}>
                Read-only status view; it accesses no tenant data (wireframes
                system-health row). Status shown is mock.
              </p>
            </div>
          </div>

          {/* Tables / lists */}
          <div className="mt-6 grid gap-6 lg:grid-cols-2">
            <div className={CARD}>
              <h2 className={CARD_TITLE}>
                Upcoming bookings
                <span className={MOCK_TAG}>MOCK DATA</span>
              </h2>
              <table className="w-full text-[13px]">
                <thead>
                  <tr className="border-b border-slate-200 text-left text-[11px] uppercase tracking-wide text-slate-500 dark:border-slate-800">
                    <th className="py-2 pr-2">Client</th>
                    <th className="py-2 pr-2">Service</th>
                    <th className="py-2 pr-2">When</th>
                    <th className="py-2">Status</th>
                  </tr>
                </thead>
                <tbody>
                  {MOCK_DATA.upcomingBookings.map((b) => (
                    <tr
                      key={`${b.client}-${b.when}`}
                      className="border-b border-slate-100 last:border-b-0 dark:border-slate-800"
                    >
                      <td className="py-2 pr-2 text-slate-700 dark:text-slate-200">
                        {b.client}
                      </td>
                      <td className="py-2 pr-2 text-slate-700 dark:text-slate-200">
                        {b.service}
                      </td>
                      <td className="py-2 pr-2 text-slate-700 dark:text-slate-200">
                        {b.when}
                      </td>
                      <td className="py-2">
                        <span
                          className={`inline-block rounded-full px-2 py-0.5 text-[11px] font-bold ${CHIP_CLASS[b.status] ?? CHIP_CLASS.Pending}`}
                        >
                          {b.status}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <p className={MOCK_NOTE}>
                Invented sample rows. Mock data — dummy dashboard, no
                functionality.
              </p>
            </div>

            <div className={CARD}>
              <h2 className={CARD_TITLE}>
                Recent activity
                <span className={MOCK_TAG}>MOCK DATA</span>
              </h2>
              <ul className="m-0 list-none p-0 text-[13px]">
                {MOCK_DATA.activity.map((item) => (
                  <li
                    key={`${item.text}-${item.when}`}
                    className="flex items-baseline justify-between gap-3 border-b border-slate-100 py-2 last:border-b-0 dark:border-slate-800"
                  >
                    <span className="text-slate-600 dark:text-slate-300">
                      {item.text}
                    </span>
                    <span className="whitespace-nowrap text-slate-400 dark:text-slate-500">
                      {item.when}
                    </span>
                  </li>
                ))}
              </ul>
              <p className={MOCK_NOTE}>Invented sample rows. Mock data.</p>
            </div>
          </div>

          {/* Onboarding progress — invented sample percentages, static widths */}
          <div className={`${CARD} mt-6`}>
            <h2 className={CARD_TITLE}>
              Setup &amp; utilization
              <span className={MOCK_TAG}>MOCK DATA</span>
            </h2>
            {MOCK_DATA.progress.map((row, i) => (
              <div
                key={row.label}
                className={i === MOCK_DATA.progress.length - 1 ? '' : 'mb-4'}
              >
                <div className="mb-1.5 flex items-baseline justify-between text-[13px] text-slate-700 dark:text-slate-200">
                  <span>{row.label}</span>
                  <span>{row.display}</span>
                </div>
                <div
                  className="h-2 overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800"
                  role="progressbar"
                  aria-label={`${row.label} (mock)`}
                  aria-valuenow={row.width}
                  aria-valuemin={0}
                  aria-valuemax={100}
                >
                  <div
                    className="h-full rounded-full bg-gradient-to-br from-[#667eea] to-[#764ba2]"
                    style={{ width: `${row.width}%` }}
                  />
                </div>
              </div>
            ))}
            <p className={MOCK_NOTE}>
              Percentages are invented sample values. Mock data.
            </p>
          </div>

          <div className="mt-6 rounded-input border-l-4 border-l-[#667eea] bg-indigo-50 p-4 dark:bg-violet-500/10">
            <div className="text-[13px] font-semibold text-[#764ba2] dark:text-violet-200">
              Tenant-session perimeter
            </div>
            <p className="text-[13px] text-indigo-900 dark:text-violet-100/80">
              Operated by <code>b2.org_admin</code> on the tenant origin with
              the tenant session cookie (same gating as <code>/settings</code>{' '}
              and <code>/provisioning</code>). The bootstrap credential is
              B1/founder-only and is never used here.
            </p>
          </div>

          <div className="mt-12 flex items-center justify-between border-t border-slate-200 pt-5 text-xs text-slate-400 dark:border-slate-800 dark:text-slate-500">
            <span>UI Mockup · Design-only · Not a production route</span>
            <span>Refs: TKT-316d · TKT-314</span>
          </div>
        </main>
      </div>
    </div>
  );
}
