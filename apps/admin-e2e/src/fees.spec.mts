import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';

/**
 * TKT-316f AC7 — composed booking-fee round-trip on a real venue.
 *
 * No network is mocked and no session is fabricated. The browser drives the
 * genuine first-admin accept flow (the page runs the OPAQUE WASM registration
 * against the real enroll relay), then the live fees page PATCHes the real
 * tenant-journey endpoint. The invite token is supplied by the venue seeder
 * through the environment at run time; it is never committed or printed.
 */
const STUB_NOTICE =
  'Not persisted — TKT-316f wires this to the live fee config (this page is the stub).';
const SAVED_NOTICE = 'Booking fees saved.';
const GENERIC_DENIAL =
  'This invite is invalid, expired, or already used. Ask your administrator for a new invite.';
const MAX_FIXED_HUMAN = '999999999.99';
const MAX_FIXED_MINOR = 99999999999;

function requiredEnv(name: string): string {
  const value = process.env[name]?.trim();
  if (!value) {
    throw new Error(
      `AC7 harness input ${name} is missing — seed a fresh accept-session tenant on the scratch venue first`,
    );
  }
  return value;
}

test('AC7 venue round-trip: commission/fixed max, reload persistence, invalid PATCH 400', async ({
  page,
  context,
}) => {
  // In-process, run-scoped inputs. Never echoed, never written to a fixture.
  const token = requiredEnv('AC7_INVITE_TOKEN');
  const slug = requiredEnv('AC7_TENANT_SLUG');
  const email = requiredEnv('AC7_ADMIN_EMAIL');
  const password = requiredEnv('AC7_ADMIN_PASSWORD');
  const baseURL = (process.env['BASE_URL'] || 'http://localhost:3002').replace(
    /\/+$/,
    '',
  );

  // ---- (0) real first-admin accept: OPAQUE enroll + session cookie -------
  test.setTimeout(120_000);
  await page.goto(`/accept/invite?token=${encodeURIComponent(token)}`);
  await expect(
    page.getByRole('heading', { name: 'Accept invitation' }),
  ).toBeVisible();
  // Fail fast and name the cause when the running stack cannot see the
  // scratch-seeded invite — never wait out a silent 30s locator timeout.
  await expect(page.getByText(GENERIC_DENIAL).or(page.locator('#accept-email')))
    .toBeVisible({ timeout: 20_000 });
  // eslint-disable-next-line playwright/no-conditional-in-test -- venue fail-fast: the denial and the form are both legitimate page states here
  if (await page.getByText(GENERIC_DENIAL).isVisible()) {
    throw new Error(
      'AC7 VENUE BLOCKER: the running admin -> Ops -> core stack is bound to ' +
        'the durable 5432 database; an invite seeded on the scratch 15432 ' +
        'venue is invisible to it. No 5432 mutation and no service restart ' +
        'are permitted, so a real accept-session tenant cannot be established ' +
        'at this HEAD. No session or network response is fabricated.',
    );
  }
  await page.locator('#accept-email').fill(email);
  await expect(page.locator('#accept-password')).toBeVisible();
  await page.locator('#accept-password').fill(password);
  await page.locator('#accept-password-confirm').fill(password);
  await page.getByRole('button', { name: 'Accept invitation' }).click();

  await page.waitForURL(
    (url) =>
      url.pathname === '/tenant-onboard/welcome' ||
      url.pathname === '/settings/tenant',
    { timeout: 45_000 },
  );
  expect(new URL(page.url()).searchParams.get('slug')).toBe(slug);
  const cookies = await context.cookies(baseURL);
  expect(
    cookies.some((c) => c.name.startsWith('csprng.tenant')),
    'accept must land a real tenant-scoped session cookie',
  ).toBeTruthy();
  console.log(
    `AC7 SESSION established for slug=${slug} (real accept flow; token withheld)`,
  );

  // ---- (a) live Save -> exactly one PATCH with minor-unit max -----------
  await page.goto(
    `/tenant-onboard/fees?slug=${encodeURIComponent(slug)}`,
  );
  await expect(
    page.getByRole('heading', { name: 'Booking fees' }),
  ).toBeVisible();
  await expect(page.getByText('Loading booking fees…')).toHaveCount(0);
  await expect(page.locator('#fee-value')).toBeVisible();

  type ObservedPatch = { body: Record<string, unknown>; status: number };
  const patches: ObservedPatch[] = [];
  const intercept = async (route: import('@playwright/test').Route) => {
    const request = route.request();
    const isFeePatch =
      // eslint-disable-next-line playwright/no-conditional-in-test -- route filtering: only the one fee PATCH is observed; every other request continues untouched
      request.method() === 'PATCH' &&
      new URL(request.url()).pathname.endsWith(`/v1/tenants/${slug}`);
    // eslint-disable-next-line playwright/no-conditional-in-test -- route filtering, not an assertion branch
    if (!isFeePatch) {
      await route.continue();
      return;
    }
    let body: Record<string, unknown> = {};
    try {
      body = JSON.parse(request.postData() ?? '{}') as Record<string, unknown>;
    } catch {
      body = { unparseable: request.postData() };
    }
    const observed: ObservedPatch = { body, status: 0 };
    patches.push(observed);
    const response = await route.fetch();
    observed.status = response.status();
    console.log(
      `AC7 PATCH-1 body=${JSON.stringify(body)} status=${observed.status}`,
    );
    await route.fulfill({ response });
  };
  await page.route('**/v1/tenants/*', intercept);

  await page
    .locator('input[name="fee-application"][value="commission"]')
    .check();
  await page.locator('input[name="fee-kind"][value="fixed"]').check();
  await page.locator('#fee-value').fill(MAX_FIXED_HUMAN);
  await page.getByRole('button', { name: 'Save booking fees' }).click();

  await expect(page.getByText(SAVED_NOTICE)).toBeVisible({ timeout: 20_000 });
  await expect
    .poll(() => patches.length, { timeout: 20_000 })
    .toBe(1);
  expect(patches[0].body).toEqual({
    fee_application: 'commission',
    fee_kind: 'fixed',
    fee_value: MAX_FIXED_MINOR,
  });
  expect(patches[0].status).toBe(200);
  await page.unroute('**/v1/tenants/*', intercept);

  // ---- (b) reload renders all three persisted values, no stub notice ----
  await page.reload();
  await expect(
    page.getByRole('heading', { name: 'Booking fees' }),
  ).toBeVisible();
  await expect(page.getByText('Loading booking fees…')).toHaveCount(0);
  await expect(
    page.locator('input[name="fee-application"][value="commission"]'),
  ).toBeChecked();
  await expect(
    page.locator('input[name="fee-kind"][value="fixed"]'),
  ).toBeChecked();
  await expect(page.locator('#fee-value')).toHaveValue(MAX_FIXED_HUMAN);
  await expect(page.getByText(STUB_NOTICE)).toHaveCount(0);
  console.log(
    `AC7 RELOAD application=Commission kind=Fixed value=${MAX_FIXED_HUMAN} stubNotice=absent`,
  );

  // ---- (c) one direct invalid PATCH is answered HTTP 400 ----------------
  const csrf = cookies.find((c) => c.name === 'csprng.tenant.csrf')?.value;
  expect(csrf, 'CSRF cookie issued by the real GET').toBeTruthy();
  const invalid = await context.request.patch(
    `${baseURL}/v1/tenants/${slug}`,
    {
      headers: {
        'Content-Type': 'application/json',
        'X-CSRF-Token': csrf as string,
        'x-request-id': randomUUID(),
      },
      data: { fee_application: 'foo' },
    },
  );
  expect(invalid.status()).toBe(400);
  console.log(
    `AC7 INVALID-PATCH fee_application=foo status=${invalid.status()} body=${(await invalid.text()).slice(0, 120)}`,
  );

  // No crash: page still renders the persisted config after the denial.
  await page.reload();
  await expect(
    page.getByRole('heading', { name: 'Booking fees' }),
  ).toBeVisible();
  await expect(page.locator('#fee-value')).toHaveValue(MAX_FIXED_HUMAN);
  console.log('AC7 POST-400 page still renders persisted fee values');
});
