'use client';

/**
 * S1 session list (TKT-207h Slice B, 2026-10-16).
 *
 * Mock source: `docs/design/session/index.html` (not imported — conformed to
 * verbatim where feasible). Filter tabs, session cards, recent-contact chips,
 * New Session affordance, dashed empty state, skeleton loading, and an
 * inline error card with Retry.
 *
 * Data stance: the session list has no backend owner in the 207 family, so
 * rows are local stub data behind a small async loader (backend-TBD). No
 * environment lookup and no production key module are touched here.
 */

import { useEffect, useState } from 'react';
import { ClientOnly } from '@/components/ClientOnly';
import Link from 'next/link';

type SessionStatus = 'live' | 'scheduled' | 'recent';
type Filter = 'All' | 'Active Now' | 'Scheduled' | 'Recent';

interface SessionItem {
  id: string;
  name: string;
  initials: string;
  gradient: string;
  workflow: string;
  step: string;
  status: SessionStatus;
  time: string;
}

interface Contact {
  name: string;
  initials: string;
  chip: string;
  ink: string;
}

/** Stub rows (backend-TBD): mirrors the mock's two live + two scheduled. */
const STUB_SESSIONS: SessionItem[] = [
  {
    id: 'alice-chen-1-1',
    name: 'Alice Chen',
    initials: 'AC',
    gradient: 'linear-gradient(135deg, #9333ea, #ec4899)',
    workflow: 'booking_confirmation',
    step: 'Step 3: Payment',
    status: 'live',
    time: '12:34',
  },
  {
    id: 'john-davis-1-1',
    name: 'John Davis',
    initials: 'JD',
    gradient: 'linear-gradient(135deg, #059669, #10b981)',
    workflow: 'user_onboarding',
    step: 'Step 1: Verification',
    status: 'live',
    time: '08:22',
  },
  {
    id: 'maria-kim-1-1',
    name: 'Maria Kim',
    initials: 'MK',
    gradient: 'linear-gradient(135deg, #6366f1, #8b5cf6)',
    workflow: 'contract_review',
    step: 'Not started',
    status: 'scheduled',
    time: 'Today, 3:00 PM',
  },
  {
    id: 'priya-patel-1-1',
    name: 'Priya Patel',
    initials: 'PT',
    gradient: 'linear-gradient(135deg, #f59e0b, #ef4444)',
    workflow: 'payment_processing',
    step: 'Not started',
    status: 'scheduled',
    time: 'Tomorrow, 10:00 AM',
  },
  {
    id: 'david-lee-1-1',
    name: 'David Lee',
    initials: 'DL',
    gradient: 'linear-gradient(135deg, #475569, #94a3b8)',
    workflow: 'support_followup',
    step: 'Ended',
    status: 'recent',
    time: 'Yesterday',
  },
];

const STUB_CONTACTS: Contact[] = [
  { name: 'Alex Lee', initials: 'AL', chip: '#dbeafe', ink: '#2563eb' },
  { name: 'Tom Wilson', initials: 'TW', chip: '#fef3c7', ink: '#d97706' },
  { name: 'Lisa Park', initials: 'LP', chip: '#fce7f3', ink: '#db2777' },
  { name: 'David Lee', initials: 'DL', chip: '#d1fae5', ink: '#059669' },
  { name: 'Emily Jones', initials: 'EJ', chip: '#fee2e2', ink: '#dc2626' },
];

const FILTERS: Filter[] = ['All', 'Active Now', 'Scheduled', 'Recent'];

function matchesFilter(item: SessionItem, filter: Filter): boolean {
  if (filter === 'All') return true;
  if (filter === 'Active Now') return item.status === 'live';
  if (filter === 'Scheduled') return item.status === 'scheduled';
  return item.status === 'recent';
}

/** Async loader seam: stub data today, API rows when a backend lands. */
async function loadSessions(): Promise<SessionItem[]> {
  await new Promise((resolve) => setTimeout(resolve, 0));
  return STUB_SESSIONS;
}

export default function SessionListPage() {
  const [filter, setFilter] = useState<Filter>('All');
  const [sessions, setSessions] = useState<SessionItem[] | null>(null);
  const [loadError, setLoadError] = useState(false);
  const [loading, setLoading] = useState(true);
  const [notice, setNotice] = useState('');

  const fetchSessions = async () => {
    setLoading(true);
    setLoadError(false);
    try {
      setSessions(await loadSessions());
    } catch {
      setLoadError(true);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void fetchSessions();
  }, []);

  const visible = (sessions ?? []).filter((item) =>
    matchesFilter(item, filter),
  );

  return (
    <ClientOnly>
      <main
        style={{
          background: '#f9fafb',
          minHeight: '100vh',
          color: '#101828',
          fontFamily:
            "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif",
        }}
      >
        <div style={{ maxWidth: 800, margin: '0 auto', padding: 24 }}>
          <header style={{ marginBottom: 24 }}>
            <span
              style={{
                color: '#3b82f6',
                fontSize: 14,
                marginBottom: 8,
                display: 'block',
              }}
            >
              ← Dashboard
            </span>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                gap: 16,
              }}
            >
              <h1 style={{ fontSize: 24, fontWeight: 600, margin: 0 }}>
                Live Sessions
              </h1>
              <button
                type="button"
                aria-label="New Session"
                onClick={() =>
                  setNotice(
                    'New sessions can’t be scheduled in this build yet.',
                  )
                }
                style={{
                  padding: '10px 20px',
                  background: '#3b82f6',
                  color: 'white',
                  border: 'none',
                  borderRadius: 8,
                  fontSize: 14,
                  fontWeight: 500,
                  cursor: 'pointer',
                }}
              >
                + New Session
              </button>
            </div>
            <p style={{ color: '#667085', margin: '8px 0 0', fontSize: 14 }}>
              Acme Corporation
            </p>
          </header>

          {notice !== '' ? (
            <div
              role="status"
              style={{ marginBottom: 16, fontSize: 14, color: '#344054' }}
            >
              {notice}
            </div>
          ) : null}

          <div
            role="tablist"
            aria-label="Session filters"
            style={{
              display: 'flex',
              gap: 4,
              marginBottom: 24,
              borderBottom: '1px solid #eaecf0',
            }}
          >
            {FILTERS.map((tab) => (
              <button
                key={tab}
                type="button"
                role="tab"
                aria-selected={filter === tab}
                onClick={() => setFilter(tab)}
                style={{
                  padding: '10px 16px',
                  fontSize: 14,
                  fontWeight: 500,
                  color: filter === tab ? '#3b82f6' : '#667085',
                  borderBottom:
                    filter === tab
                      ? '2px solid #3b82f6'
                      : '2px solid transparent',
                  background: 'none',
                  borderTop: 'none',
                  borderLeft: 'none',
                  borderRight: 'none',
                  cursor: 'pointer',
                  marginBottom: -1,
                }}
              >
                {tab}
              </button>
            ))}
          </div>

          {loading ? (
            <div aria-busy="true" aria-label="Loading sessions">
              {[0, 1, 2].map((key) => (
                <div
                  key={key}
                  style={{
                    background: 'white',
                    border: '1px solid #eaecf0',
                    borderRadius: 12,
                    padding: 16,
                    marginBottom: 12,
                    color: '#98a2b3',
                  }}
                >
                  Loading session…
                </div>
              ))}
            </div>
          ) : loadError ? (
            <div
              role="alert"
              style={{
                background: 'white',
                border: '1px solid #eaecf0',
                borderRadius: 12,
                padding: 24,
                textAlign: 'center',
              }}
            >
              <p style={{ fontWeight: 600, margin: '0 0 12px' }}>
                Couldn&apos;t load sessions. Retry.
              </p>
              <button
                type="button"
                aria-label="Retry"
                onClick={() => void fetchSessions()}
                style={{
                  padding: '8px 16px',
                  background: '#3b82f6',
                  color: 'white',
                  border: 'none',
                  borderRadius: 8,
                  cursor: 'pointer',
                }}
              >
                Retry
              </button>
            </div>
          ) : visible.length === 0 ? (
            <div
              style={{
                textAlign: 'center',
                padding: '48px 24px',
                background: 'white',
                border: '1px dashed #d0d5dd',
                borderRadius: 12,
              }}
            >
              <p style={{ fontSize: 16, fontWeight: 600, margin: '0 0 8px' }}>
                No sessions yet
              </p>
              <p style={{ fontSize: 14, color: '#667085', margin: '0 0 16px' }}>
                When sessions are scheduled, they will appear here.
              </p>
              <button
                type="button"
                aria-label="New Session"
                onClick={() =>
                  setNotice(
                    'New sessions can’t be scheduled in this build yet.',
                  )
                }
                style={{
                  padding: '10px 20px',
                  background: '#3b82f6',
                  color: 'white',
                  border: 'none',
                  borderRadius: 8,
                  fontSize: 14,
                  fontWeight: 500,
                  cursor: 'pointer',
                }}
              >
                + New Session
              </button>
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              {visible.map((item) => (
                <Link
                  key={item.id}
                  href={`/session/${item.id}?preview=1`}
                  style={{
                    background: 'white',
                    border: '1px solid #eaecf0',
                    borderLeft:
                      item.status === 'live'
                        ? '4px solid #10b981'
                        : '4px solid #3b82f6',
                    borderRadius: 12,
                    padding: 16,
                    display: 'flex',
                    alignItems: 'center',
                    gap: 16,
                    textDecoration: 'none',
                    color: 'inherit',
                  }}
                >
                  <div
                    aria-hidden="true"
                    style={{
                      width: 56,
                      height: 56,
                      borderRadius: '50%',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      fontSize: 20,
                      fontWeight: 600,
                      color: 'white',
                      flexShrink: 0,
                      background: item.gradient,
                    }}
                  >
                    {item.initials}
                  </div>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ fontSize: 16, fontWeight: 600 }}>
                      {item.name}
                    </div>
                    <div
                      style={{
                        fontSize: 13,
                        color: '#667085',
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                      }}
                    >
                      <span
                        style={{
                          display: 'inline-flex',
                          padding: '2px 8px',
                          background: '#f5f3ff',
                          color: '#9333ea',
                          borderRadius: 4,
                          fontSize: 11,
                          fontFamily: 'monospace',
                        }}
                      >
                        {item.workflow}
                      </span>
                      <span aria-hidden="true">•</span>
                      <span>{item.step}</span>
                    </div>
                  </div>
                  <div
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'flex-end',
                      gap: 4,
                    }}
                  >
                    <span
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 6,
                        padding: '4px 10px',
                        borderRadius: 9999,
                        fontSize: 12,
                        fontWeight: 500,
                        background:
                          item.status === 'live' ? '#ecfdf5' : '#eff4ff',
                        color: item.status === 'live' ? '#047857' : '#1d4ed8',
                      }}
                    >
                      {item.status === 'live' ? 'Live' : 'Scheduled'}
                    </span>
                    <span style={{ fontSize: 12, color: '#667085' }}>
                      {item.time}
                    </span>
                  </div>
                </Link>
              ))}
            </div>
          )}

          <div style={{ borderTop: '1px solid #eaecf0', margin: '32px 0' }} />

          <h2
            style={{
              fontSize: 16,
              fontWeight: 600,
              color: '#344054',
              margin: '0 0 16px',
            }}
          >
            Start a session with
          </h2>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
            {STUB_CONTACTS.map((contact) => (
              <button
                key={contact.name}
                type="button"
                aria-label={`Start a session with ${contact.name}`}
                onClick={() =>
                  setNotice(
                    'New sessions can’t be scheduled in this build yet.',
                  )
                }
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 10,
                  padding: '8px 16px',
                  background: 'white',
                  border: '1px solid #eaecf0',
                  borderRadius: 9999,
                  cursor: 'pointer',
                  fontSize: 14,
                  fontWeight: 500,
                  color: '#344054',
                }}
              >
                <span
                  aria-hidden="true"
                  style={{
                    width: 32,
                    height: 32,
                    borderRadius: '50%',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    fontSize: 12,
                    fontWeight: 600,
                    background: contact.chip,
                    color: contact.ink,
                  }}
                >
                  {contact.initials}
                </span>
                {contact.name}
              </button>
            ))}
          </div>
        </div>
      </main>
    </ClientOnly>
  );
}
