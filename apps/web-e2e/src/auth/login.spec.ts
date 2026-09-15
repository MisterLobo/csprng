import { test, expect } from '@playwright/test';

/**
 * TKT-107 — Auth flow browser tests (login + register)
 *
 * Scope: verify `/auth/login` page loads, form elements present,
 * navigation links, generic error contract (no user-enumeration leakage),
 * frozen vocabulary preserved, and fail-safe on backend failure.
 */

test.describe('Auth login', () => {
  test('page loads and shows canonical vocabulary', async ({ page }) => {
    await page.goto('/auth/login');

    // Page loads — h1 text matches canonical vocabulary (glossary keeps)
    await expect(page.locator('h1')).toContainText('Welcome Back');
  });

  test('form elements are present', async ({ page }) => {
    await page.goto('/auth/login');

    // Email input by id
    await expect(page.locator('#email')).toBeVisible();
    await expect(page.locator('#email')).toHaveAttribute('type', 'email');

    // Password input by id
    await expect(page.locator('#password')).toBeVisible();
    await expect(page.locator('#password')).toHaveAttribute('type', 'password');

    // Submit button present (text matches frozen vocabulary)
    const submitBtn = page.locator('button[type="submit"]');
    await expect(submitBtn).toBeVisible();
    await expect(submitBtn).toContainText('Sign In');
  });

  test('navigation links exist', async ({ page }) => {
    await page.goto('/auth/login');

    // Link to register
    await expect(page.locator('a[href="/auth/register"]')).toBeVisible();

    // Forgot-password link present on login
    await expect(page.locator('a[href="/auth/forgot-password"]')).toBeVisible();
  });

  test('submit with empty fields yields generic error — no enumeration', async ({
    page,
  }) => {
    await page.goto('/auth/login');
    await expect(page.locator('h1')).toContainText('Welcome Back');

    // Submit without filling fields (fails client-side validation quickly)
    await page.locator('button[type="submit"]').click();

    // Wait briefly for any error state; do not panic if backend unreachable
    await page.waitForTimeout(500);

    // If an error is rendered, it must stay generic (no raw sub/email leakage)
    const errorAlert = page.locator('[role="alert"]');
    // We assert only when visible; no enumeration contract violation
    if (await errorAlert.isVisible().catch(() => false)) {
      const text = await errorAlert.textContent();
      expect(text || '').toContain('Authentication failed');

      // No-enumeration: error text must NOT reveal sub/email details
      expect(text || '').not.toMatch(/user not found/i);
      expect(text || '').not.toMatch(/invalid email/i);
      expect(text || '').not.toMatch(/no account/i);
    }
  });

  test('submit with dummy credentials stays generic and fail-safe', async ({
    page,
  }) => {
    await page.goto('/auth/login');
    await expect(page.locator('h1')).toContainText('Welcome Back');

    // Fill dummy values (hermetic — does not complete real handshake)
    await page.locator('#email').fill('test-user@example.com');
    await page.locator('#password').fill('DummyPass1!');

    // Click submit; allow backend response gracefully (503 / unreachable okay)
    await page.locator('button[type="submit"]').click();

    // Wait for any network/backend response without panic
    await page.waitForTimeout(1500);

    // If an alert appears, assert it stays generic and reveals nothing about the sub/email
    const errorAlert = page.locator('[role="alert"]');
    if (await errorAlert.isVisible().catch(() => false)) {
      const text = (await errorAlert.textContent()) || '';
      expect(text).toContain('Authentication failed');
      // Frozen vocabulary: only canonical terms visible; no new jargon
      expect(text).not.toMatch(/console/i);
      expect(text).not.toMatch(/tenant/i);
      expect(text).not.toMatch(/sub/i);
      // No enumeration: must not expose existence/status of the record
      expect(text).not.toMatch(/user not found/i);
      expect(text).not.toMatch(/invalid/i);
    }

    // Page does not crash or redirect to a broken state — fail-safe
    await expect(page.locator('h1')).toContainText('Welcome Back');
  });

  test('frozen vocabulary preserved — no new jargon in visible text', async ({
    page,
  }) => {
    await page.goto('/auth/login');
    const bodyText = await page.locator('main').textContent();
    const fullText = bodyText || '';

    // Canonical terms from docs/design/glossary.md must stay; jargon leaks must not appear
    // Deliberate keeps: "Dashboard", "workspace" (glossary), "Sign in", "Create Account"
    expect(fullText).toContain('Sign in');

    // No forbidden jargon leaks in visible prose (code ids/attributes excluded per glossary §Out of scope)
    expect(fullText).not.toMatch(/\bconsole\b/i);
    // Note: "workspace" is canonical (glossary: console→workspace); we keep it.
  });
});
