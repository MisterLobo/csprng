'use client';

import { useState, useEffect, useCallback } from 'react';
import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import { resetBrowserQueryClient } from './QueryProvider';
import { Menu, X, LogOut } from 'lucide-react';
import { ThemeToggle } from './ThemeToggle';
import { getCachedToken, setCachedToken } from '@/lib/token-store';
import { authApi, fetchProtectedSession } from '@/lib/auth/api';

interface NavLink {
  href: string;
  label: string;
}

const PUBLIC_LINKS: NavLink[] = [
  { href: '/', label: 'Home' },
  { href: '/bookings', label: 'Bookings' },
  { href: '/session', label: 'Sessions' },
  { href: '/conference', label: 'Conference' },
];

const AUTHENTICATED_LINKS: NavLink[] = [
  { href: '/', label: 'Home' },
  { href: '/dashboard', label: 'Dashboard' },
  { href: '/onboarding', label: 'Onboarding' },
  { href: '/bookings', label: 'Bookings' },
  { href: '/session', label: 'Sessions' },
  { href: '/conference', label: 'Conference' },
];

export function NavMenu() {
  const pathname = usePathname();
  const router = useRouter();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [authLoading, setAuthLoading] = useState(true);

  // Check auth status: first from in-memory cache, then rehydrate via
  // server-side session endpoint (mirrors the dashboard pattern).
  useEffect(() => {
    let cancelled = false;

    async function checkAuth() {
      const token = getCachedToken();
      if (token) {
        if (!cancelled) {
          setAuthenticated(true);
          setAuthLoading(false);
        }
        return;
      }

      // Memory cache empty (e.g. hard refresh) — rehydrate server-side.
      // TKT-416d: the shared helper routes an expiry 401 through the
      // single-flight refresh and rehydrates; a generic failure stays logged out.
      try {
        const session = await fetchProtectedSession();
        if (!cancelled && session !== null) {
          setAuthenticated(true);
        }
      } catch {
        // Best-effort: stay unauthenticated
      } finally {
        if (!cancelled) setAuthLoading(false);
      }
    }

    void checkAuth();
    return () => {
      cancelled = true;
    };
  }, []);

  // Close mobile menu on route change
  useEffect(() => {
    setMobileOpen(false);
  }, [pathname]);

  // Close mobile menu on Escape key
  useEffect(() => {
    if (!mobileOpen) return;
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMobileOpen(false);
    };
    document.addEventListener('keydown', handleEscape);
    return () => document.removeEventListener('keydown', handleEscape);
  }, [mobileOpen]);

  const handleSignOut = useCallback(async () => {
    try {
      await authApi.authLogout();
    } catch {
      // Best-effort logout
    } finally {
      setCachedToken(null);
      try {
        await fetch('/api/auth/session', { method: 'DELETE' });
      } catch {
        // Best-effort logout
      }
      setAuthenticated(false);
      resetBrowserQueryClient();
      setMobileOpen(false);
      router.push('/');
      router.refresh();
    }
  }, [router]);

  const isActive = (href: string) => {
    if (href === '/') return pathname === '/';
    return pathname.startsWith(href);
  };

  const linkClasses = (active: boolean) =>
    `rounded-lg px-3 py-2.5 text-sm font-medium transition flex items-center gap-1.5 min-h-[44px]${
      active
        ? 'bg-violet-50 text-brand dark:bg-slate-800 dark:text-white'
        : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white'
    }`;

  const links = authenticated ? [...AUTHENTICATED_LINKS] : [...PUBLIC_LINKS];
  // Dev-only: the loop-debug debug surface is reachable from the nav in dev
  // builds only; the page itself 404s under a production build.
  if (process.env.NODE_ENV === 'development') {
    links.push({ href: '/loop-debug', label: 'Loop debug' });
  }

  return (
    <header
      className="sticky top-0 z-50 border-b border-slate-200 bg-white/90 backdrop-blur-md dark:border-slate-800 dark:bg-slate-950/90"
      role="banner"
    >
      <div className="flex w-full items-center justify-between px-4 py-3 sm:px-6">
        {/* Brand */}
        <Link
          href="/"
          className="text-xl font-bold tracking-tight text-slate-900 dark:text-white"
          aria-label="CSPRNG home"
        >
          csprng
          <span className="bg-gradient-to-r from-brand to-brand-dark bg-clip-text text-transparent">
            .
          </span>
        </Link>

        {/* Desktop nav */}
        <nav
          aria-label="Main navigation"
          className="hidden items-center gap-1 md:flex"
        >
          {links.map((link) => (
            <Link
              key={link.href}
              href={link.href}
              className={linkClasses(isActive(link.href))}
              aria-current={isActive(link.href) ? 'page' : undefined}
            >
              {link.label}
            </Link>
          ))}

          {/* Auth actions */}
          {authenticated ? (
            <button
              type="button"
              onClick={handleSignOut}
              className="ml-2 inline-flex items-center gap-1.5 rounded-lg px-3 py-2 text-sm font-medium text-slate-600 transition hover:bg-rose-50 hover:text-rose-600 dark:text-slate-300 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
            >
              <LogOut className="h-4 w-4" />
              Sign out
            </button>
          ) : (
            <>
              <Link
                href="/auth/login"
                className="ml-2 rounded-lg px-3 py-2 text-sm font-medium text-slate-600 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
              >
                Sign in
              </Link>
              <Link
                href="/auth/register"
                className="ml-1 rounded-lg bg-gradient-to-r from-brand to-brand-dark px-4 py-2 text-sm font-semibold text-white shadow-sm transition hover:opacity-95"
              >
                Get started
              </Link>
            </>
          )}
        </nav>

        {/* Right side: theme toggle + mobile hamburger */}
        <div className="flex items-center gap-2">
          <ThemeToggle />
          <button
            type="button"
            className="inline-flex min-h-[44px] min-w-[44px] items-center justify-center rounded-lg p-2.5 text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white md:hidden"
            aria-label={
              mobileOpen ? 'Close navigation menu' : 'Open navigation menu'
            }
            aria-expanded={mobileOpen}
            onClick={() => setMobileOpen((v) => !v)}
          >
            {mobileOpen ? (
              <X className="h-5 w-5" />
            ) : (
              <Menu className="h-5 w-5" />
            )}
          </button>
        </div>
      </div>

      {/* Mobile nav */}
      {mobileOpen && (
        <nav
          aria-label="Mobile navigation"
          className="max-h-[calc(100vh-3.5rem)] overflow-y-auto border-t border-slate-200 bg-white px-4 pb-4 pt-2 dark:border-slate-800 dark:bg-slate-950 md:hidden"
        >
          <div className="flex flex-col gap-1">
            {authLoading ? (
              <p className="px-3 py-2 text-sm text-slate-500 dark:text-slate-400">
                Loading…
              </p>
            ) : (
              <>
                {links.map((link) => (
                  <Link
                    key={link.href}
                    href={link.href}
                    className={linkClasses(isActive(link.href))}
                    aria-current={isActive(link.href) ? 'page' : undefined}
                    onClick={() => setMobileOpen(false)}
                  >
                    {link.label}
                  </Link>
                ))}
                {authenticated ? (
                  <button
                    type="button"
                    onClick={handleSignOut}
                    className="mt-1 flex items-center gap-1.5 rounded-lg px-3 py-2.5 text-left text-sm font-medium text-slate-600 transition hover:bg-rose-50 hover:text-rose-600 dark:text-slate-300 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
                  >
                    <LogOut className="h-4 w-4" />
                    Sign out
                  </button>
                ) : (
                  <>
                    <Link
                      href="/auth/login"
                      className="rounded-lg px-3 py-2.5 text-sm font-medium text-slate-600 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
                      onClick={() => setMobileOpen(false)}
                    >
                      Sign in
                    </Link>
                    <Link
                      href="/auth/register"
                      className="mt-1 rounded-lg bg-gradient-to-r from-brand to-brand-dark px-3 py-2.5 text-center text-sm font-semibold text-white"
                      onClick={() => setMobileOpen(false)}
                    >
                      Get started
                    </Link>
                  </>
                )}
              </>
            )}
          </div>
        </nav>
      )}
    </header>
  );
}
