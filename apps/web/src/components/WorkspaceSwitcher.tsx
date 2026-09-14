'use client';

import { useState } from 'react';

/* Workspace / tenant switcher for multi-tenant same-user login.
 * Stubbed — shows concept. Real wiring connects to DeriveTenancy
 * (TKT-049) via gateway/auth backend; deferred to prod subdomain
 * transition (see TKT-070 decision log 2026-09-14).
 */
export default function WorkspaceSwitcher() {
  const [open, setOpen] = useState(false);
  // Stubbed tenant list — real data comes from DeriveTenancy(sub, repo)
  const tenants = [
    { slug: 'acme-corp', name: 'Acme Corp', role: 'Admin' },
    { slug: 'northstar', name: 'Northstar LLC', role: 'Member' },
  ];
  const [current, setCurrent] = useState(tenants[0]);

  return (
    <div style={{ position: 'relative', display: 'inline-block' }}>
      <button
        onClick={() => setOpen(!open)}
        aria-label="Switch workspace"
        aria-expanded={open}
        style={{
          padding: '8px 16px',
          border: '1px solid #ddd',
          borderRadius: 8,
          background: '#fff',
          fontSize: 14,
          cursor: 'pointer',
          display: 'flex',
          alignItems: 'center',
          gap: 8,
        }}
      >
        <span style={{ fontWeight: 600 }}>{current.name}</span>
        <span style={{ color: '#888', fontSize: 12 }}>({current.slug})</span>
        <span style={{ fontSize: 10 }}>{open ? '▲' : '▼'}</span>
      </button>
      {open && (
        <ul
          role="menu"
          style={{
            position: 'absolute',
            top: '100%',
            left: 0,
            right: 0,
            marginTop: 4,
            background: '#fff',
            border: '1px solid #ddd',
            borderRadius: 8,
            boxShadow: '0 4px 16px rgba(0,0,0,0.1)',
            listStyle: 'none',
            padding: 4,
            zIndex: 100,
            minWidth: 220,
          }}
        >
          <li
            style={{
              padding: 8,
              fontSize: 11,
              color: '#666',
              borderBottom: '1px solid #eee',
            }}
          >
            Logged in as same user (global identity + per-tenant membership)
          </li>
          {tenants.map((t) => (
            <li key={t.slug} role="none">
              <button
                role="menuitem"
                onClick={() => {
                  setCurrent(t);
                  setOpen(false);
                }}
                style={{
                  width: '100%',
                  textAlign: 'left',
                  padding: '8px 12px',
                  border: 'none',
                  background: 'transparent',
                  cursor: 'pointer',
                  borderRadius: 4,
                  fontSize: 14,
                  fontWeight: t.slug === current.slug ? 600 : 400,
                }}
              >
                {t.name}{' '}
                <span style={{ color: '#888', fontSize: 12 }}>
                  ({t.slug}, {t.role})
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
