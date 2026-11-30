'use client';

import { useState } from 'react';
import { useStore } from 'zustand';
import { setTenantCookie } from '../lib/cookie-isolation';
import { createWorkspaceSwitcherMenuStore } from '../lib/stores/workspace-switcher-menu';
import styles from './WorkspaceSwitcher.module.css';

/* Workspace / tenant switcher for multi-tenant same-user login (TKT-070 Phase 4).
 * Demonstrates multi-tenant session isolation via cookie isolation:
 * selecting a workspace sets a subdomain-isolated cookie so separate tabs
 * for slug.brand.com work independently (cookie isolation ensures no conflict).
 * Real wiring connects to DeriveTenancy(sub, repo) via gateway/auth backend;
 * deferred to prod subdomain transition.
 */
export default function WorkspaceSwitcher() {
  const [menuStore] = useState(() => createWorkspaceSwitcherMenuStore());
  const open = useStore(menuStore, (s) => s.open);
  const setOpen = useStore(menuStore, (s) => s.setOpen);
  // Stubbed tenant list — real data comes from DeriveTenancy(sub, repo)
  const tenants = [
    { slug: 'acme-corp', name: 'Acme Corp', role: 'Admin' },
    { slug: 'northstar', name: 'Northstar LLC', role: 'Member' },
  ];
  const [current, setCurrent] = useState(tenants[0]);

  const handleSelect = (t: (typeof tenants)[0]) => {
    setCurrent(t);
    setOpen(false);
    // Demonstrate multi-tenant session isolation: set cookie for
    // this tenant's subdomain (Domain=slug.brand.com) so separate tabs
    // maintain independent sessions (cookie isolation concept).
    setTenantCookie(`csprng_tenant_${t.slug}`, t.slug, {
      maxAge: 3600,
      secure: true,
      sameSite: 'Lax',
      domain: `${t.slug}.brand.com`,
    });
  };

  return (
    <div className={styles.switcherWrapper}>
      <button
        onClick={() => setOpen(!open)}
        aria-label="Switch workspace"
        aria-expanded={open}
        className={styles.switcherBtn}
      >
        <span style={{ fontWeight: 600 }}>{current.name}</span>
        <span style={{ color: '#888', fontSize: 12 }}>({current.slug})</span>
        <span style={{ fontSize: 10 }}>{open ? '▲' : '▼'}</span>
      </button>
      {open && (
        <ul
          className={styles.switcherMenu}
          role="menu"
          aria-label="Available workspaces"
        >
          <li className={styles.switcherLabel}>
            Logged in as same user (global identity + per-tenant membership)
          </li>
          {tenants.map((t) => (
            <li key={t.slug} role="none">
              <button
                role="menuitem"
                className={
                  t.slug === current.slug ? styles.switcherCurrent : ''
                }
                onClick={() => handleSelect(t)}
                style={{
                  width: '100%',
                  padding: '8px 12px',
                  border: 'none',
                  background: 'transparent',
                  cursor: 'pointer',
                  borderRadius: 4,
                  fontSize: 14,
                  fontWeight: t.slug === current.slug ? 600 : 400,
                  color: t.slug === current.slug ? '#667eea' : '#333',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  transition: 'background 0.15s',
                }}
                aria-label={`Switch to ${t.name} (${t.slug}, ${t.role})`}
              >
                <span>
                  {t.name}{' '}
                  <span style={{ color: '#888', fontSize: 12 }}>
                    ({t.slug}, {t.role})
                  </span>
                </span>
              </button>
            </li>
          ))}
          <li role="none">
            <div
              className={styles.switcherHint}
              aria-label="Cookie isolation note"
            >
              Cookie isolation ensures separate tabs work independently
            </div>
          </li>
        </ul>
      )}
    </div>
  );
}
