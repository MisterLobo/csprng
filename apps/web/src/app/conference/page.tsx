'use client';

/**
 * Conference list (TKT-207h Slice C, S3).
 *
 * Mock source of truth: the conference index mock — tabs
 * All / Live Now / Upcoming / Ended / My Conferences, conference cards with
 * thumbnail, host line, participant avatars and a join affordance. Light
 * page, max-width 1200, one `h1`. List states (loading skeletons with
 * aria-busy, mock dashed empty block, inline error card with Retry) follow
 * SP3. Empty-state copy ("No sessions yet" + New Session action) is the
 * SP3-fixed text, kept verbatim across the S1/S3 lists.
 */

import { useEffect, useMemo, useState } from 'react';
import { ClientOnly } from '@/components/ClientOnly';
import styles from './page.module.css';

export type ConferenceTab =
  | 'All'
  | 'Live Now'
  | 'Upcoming'
  | 'Ended'
  | 'My Conferences';

const TABS: ConferenceTab[] = [
  'All',
  'Live Now',
  'Upcoming',
  'Ended',
  'My Conferences',
];

type ConferenceStatus = 'live' | 'upcoming' | 'ended';

interface Conference {
  id: string;
  title: string;
  host: string;
  hostedByMe: boolean;
  status: ConferenceStatus;
  participants: number;
  messages: number;
  badge?: string;
  meta: string[];
  gradient: string;
  icon: string;
  duration: string;
}

const CONFERENCES: Conference[] = [
  {
    id: 'q4-planning',
    title: 'Q4 Planning Session',
    host: 'Sarah Chen',
    hostedByMe: true,
    status: 'live',
    participants: 24,
    messages: 156,
    badge: 'Live',
    meta: ['👥 24 participants', '💬 156 messages'],
    gradient: 'linear-gradient(135deg, #9333ea, #ec4899)',
    icon: '🎯',
    duration: '42:15',
  },
  {
    id: 'product-demo',
    title: 'Product Demo: New Features',
    host: 'Mike Ross',
    hostedByMe: false,
    status: 'live',
    participants: 8,
    messages: 42,
    badge: 'Live',
    meta: ['👥 8 participants', '💬 42 messages'],
    gradient: 'linear-gradient(135deg, #059669, #10b981)',
    icon: '🚀',
    duration: '1:23:08',
  },
  {
    id: 'eng-allhands',
    title: 'Engineering All-Hands',
    host: 'Alex Kim',
    hostedByMe: false,
    status: 'upcoming',
    participants: 15,
    messages: 0,
    meta: ['📅 Today, 3:00 PM', '⏱ 1 hour'],
    gradient: 'linear-gradient(135deg, #6366f1, #8b5cf6)',
    icon: '📚',
    duration: 'Starts in 2h 15m',
  },
  {
    id: 'design-workshop',
    title: 'Design System Workshop',
    host: 'Lisa Park',
    hostedByMe: true,
    status: 'upcoming',
    participants: 10,
    messages: 0,
    meta: ['📅 Tomorrow, 10:00 AM', '⏱ 2 hours'],
    gradient: 'linear-gradient(135deg, #f59e0b, #ef4444)',
    icon: '🎨',
    duration: 'Tomorrow, 10:00 AM',
  },
  {
    id: 'techcorp-onboarding',
    title: 'Client Onboarding: TechCorp',
    host: 'David Lee',
    hostedByMe: false,
    status: 'upcoming',
    participants: 6,
    messages: 0,
    meta: ['📅 Nov 12, 2:00 PM', '⏱ 30 min'],
    gradient: 'linear-gradient(135deg, #0ea5e9, #06b6d4)',
    icon: '🤝',
    duration: 'Wed, Nov 12',
  },
  {
    id: 'sprint-retro',
    title: 'Sprint Retrospective',
    host: 'Priya Patel',
    hostedByMe: false,
    status: 'ended',
    participants: 12,
    messages: 89,
    badge: 'Ended',
    meta: ['👥 12 participants', '💬 89 messages'],
    gradient: 'linear-gradient(135deg, #475569, #64748b)',
    icon: '📋',
    duration: '1:05:22',
  },
];

type ListStatus = 'loading' | 'loaded' | 'empty' | 'error';

/** Manual/test hook: `?fixture=empty|error` forces that list state. */
function fixtureFromUrl(): ListStatus | null {
  if (typeof window === 'undefined') return null;
  const query = window.location.search;
  if (query.includes('fixture=empty')) return 'empty';
  if (query.includes('fixture=error')) return 'error';
  return null;
}

function matchesTab(conf: Conference, tab: ConferenceTab): boolean {
  switch (tab) {
    case 'All':
      return true;
    case 'Live Now':
      return conf.status === 'live';
    case 'Upcoming':
      return conf.status === 'upcoming';
    case 'Ended':
      return conf.status === 'ended';
    case 'My Conferences':
      return conf.hostedByMe;
  }
}

export default function ConferenceListPage() {
  const [tab, setTab] = useState<ConferenceTab>('All');
  const [status, setStatus] = useState<ListStatus>('loading');
  const [reminderIds, setReminderIds] = useState<string[]>([]);

  useEffect(() => {
    const forced = fixtureFromUrl();
    if (forced !== null) {
      setStatus(forced);
      return;
    }
    const timer = setTimeout(() => setStatus('loaded'), 150);
    return () => clearTimeout(timer);
  }, []);

  const visible = useMemo(
    () => CONFERENCES.filter((conf) => matchesTab(conf, tab)),
    [tab],
  );

  const showEmpty =
    status === 'empty' || (status === 'loaded' && visible.length === 0);

  const retry = () => {
    setStatus('loading');
    setTimeout(() => {
      const forced = fixtureFromUrl();
      setStatus(forced ?? 'loaded');
    }, 150);
  };

  return (
    <ClientOnly>
      <main className={styles.page}>
        <header className={styles.header}>
          <span className={styles.breadcrumb}>← Dashboard</span>
          <div className={styles.titleRow}>
            <h1 className={styles.title}>Conferences</h1>
            <button type="button" className={styles.createBtn}>
              + Create Conference
            </button>
          </div>
          <p className={styles.tenant}>Acme Corporation</p>
        </header>

        <div
          className={styles.tabs}
          role="tablist"
          aria-label="Conference filters"
        >
          {TABS.map((name) => (
            <button
              key={name}
              type="button"
              role="tab"
              aria-selected={tab === name}
              className={
                tab === name ? `${styles.tab} ${styles.tabActive}` : styles.tab
              }
              onClick={() => setTab(name)}
            >
              {name}
            </button>
          ))}
        </div>

        {status === 'loading' ? (
          <div
            className={styles.grid}
            aria-busy="true"
            aria-label="Loading conferences"
          >
            {[0, 1, 2].map((n) => (
              <div key={n} className={styles.skeletonCard} aria-hidden="true">
                <div className={styles.skeletonThumb} />
                <div className={styles.skeletonLine} />
                <div className={styles.skeletonLineShort} />
              </div>
            ))}
          </div>
        ) : status === 'error' ? (
          <div className={styles.errorCard} role="alert">
            <p className={styles.errorTitle}>
              Couldn&apos;t load sessions. Retry.
            </p>
            <button type="button" className={styles.retryBtn} onClick={retry}>
              Retry
            </button>
          </div>
        ) : showEmpty ? (
          <div className={styles.emptyState}>
            <div className={styles.emptyIcon} aria-hidden="true">
              📹
            </div>
            <p className={styles.emptyTitle}>No sessions yet</p>
            <p className={styles.emptyDesc}>
              When conferences are scheduled, they will show up here.
            </p>
            <button type="button" className={styles.createBtn}>
              New Session
            </button>
          </div>
        ) : (
          <div className={styles.grid}>
            {visible.map((conf) => (
              <article
                key={conf.id}
                className={styles.card}
                aria-label={conf.title}
              >
                <div
                  className={styles.thumbnail}
                  style={{ background: conf.gradient }}
                >
                  <div className={styles.thumbPattern} aria-hidden="true" />
                  {conf.badge !== undefined ? (
                    <span
                      className={
                        conf.status === 'live'
                          ? `${styles.badge} ${styles.badgeLive}`
                          : `${styles.badge} ${styles.badgeEnded}`
                      }
                    >
                      {conf.status === 'live' ? (
                        <span className={styles.liveDot} aria-hidden="true" />
                      ) : null}
                      {conf.badge}
                    </span>
                  ) : null}
                  <span className={styles.duration}>{conf.duration}</span>
                  <span className={styles.thumbIcon} aria-hidden="true">
                    {conf.icon}
                  </span>
                </div>
                <div className={styles.cardBody}>
                  <h2 className={styles.cardTitle}>{conf.title}</h2>
                  <p className={styles.cardHost}>Hosted by {conf.host}</p>
                  <div className={styles.cardMeta}>
                    {conf.meta.map((item) => (
                      <span key={item} className={styles.metaItem}>
                        {item}
                      </span>
                    ))}
                  </div>
                </div>
                <div className={styles.cardFooter}>
                  <div className={styles.avatars} aria-hidden="true">
                    <div className={styles.avatar}>SC</div>
                    <div className={styles.avatar}>JD</div>
                    <div className={styles.avatar}>MK</div>
                    <div className={styles.avatarMore}>
                      +{conf.participants - 3}
                    </div>
                  </div>
                  {conf.status === 'live' ? (
                    <a
                      className={styles.joinBtn}
                      href={`/conference/${conf.id}?preview=1`}
                    >
                      Join →
                    </a>
                  ) : conf.status === 'upcoming' ? (
                    reminderIds.includes(conf.id) ? (
                      <button
                        type="button"
                        className={styles.reminderBtn}
                        aria-pressed="true"
                        onClick={() =>
                          setReminderIds((ids) =>
                            ids.filter((id) => id !== conf.id),
                          )
                        }
                      >
                        Reminder set ✓
                      </button>
                    ) : (
                      <button
                        type="button"
                        className={styles.reminderBtn}
                        aria-pressed="false"
                        onClick={() =>
                          setReminderIds((ids) => [...ids, conf.id])
                        }
                      >
                        Set Reminder
                      </button>
                    )
                  ) : (
                    <span className={styles.endedPill}>Ended</span>
                  )}
                </div>
              </article>
            ))}
          </div>
        )}
      </main>
    </ClientOnly>
  );
}
