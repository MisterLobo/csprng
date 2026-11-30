/**
 * TKT-350 — unit contract for `handleTenantJourneyError`.
 *
 * No mock of `fetch`: real `JourneyApiError` values are constructed
 * inline and a stubbed router records `push`. Branches covered:
 * 401 → redirect (push invoked exactly once with `/accept/invite`);
 * 403/404/500 → outcome `render` with the original message preserved;
 * absent/non-numeric/ non-Error errors → render, never redirect.
 */
import { JourneyApiError } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from './session-error';

function stubRouter() {
  return { push: jest.fn<void, [string]>() };
}

describe('handleTenantJourneyError (TKT-350)', () => {
  it('redirects to /accept/invite on 401 JourneyApiError and pushes exactly once', () => {
    const router = stubRouter();
    const err = new JourneyApiError(
      'unauthenticated',
      'Request failed (401). Please try again.',
      401,
    );

    const result = handleTenantJourneyError(err, router);

    expect(result).toEqual({ outcome: 'redirect' });
    expect(router.push).toHaveBeenCalledTimes(1);
    expect(router.push).toHaveBeenCalledWith('/accept/invite');
  });

  it.each([403, 404, 500])(
    'renders with the original message preserved on %i',
    (status) => {
      const router = stubRouter();
      const err = new JourneyApiError(
        'some_code',
        `Request failed (${status}). Please try again.`,
        status,
      );

      const result = handleTenantJourneyError(err, router);

      expect(result).toEqual({
        outcome: 'render',
        message: `Request failed (${status}). Please try again.`,
      });
      expect(router.push).not.toHaveBeenCalled();
    },
  );

  it('renders (never redirects) for an error carrying no status field', () => {
    const router = stubRouter();
    const err = new Error('network blew up');

    const result = handleTenantJourneyError(err, router);

    expect(result).toEqual({ outcome: 'render', message: 'network blew up' });
    expect(router.push).not.toHaveBeenCalled();
  });

  it('renders (never redirects) for a non-Error thrown value', () => {
    const router = stubRouter();

    const result = handleTenantJourneyError('boom', router);

    expect(result).toEqual({
      outcome: 'render',
      message: 'Unable to complete the request.',
    });
    expect(router.push).not.toHaveBeenCalled();
  });

  it('renders (never redirects) for an error whose status is not a finite number', () => {
    const router = stubRouter();
    const err = { status: '401', message: 'stringly status' };

    const result = handleTenantJourneyError(err, router);

    expect(result).toEqual({ outcome: 'render', message: 'stringly status' });
    expect(router.push).not.toHaveBeenCalled();
  });

  it('redirects on a plain error carrying a numeric 401 status', () => {
    const router = stubRouter();
    const err = { status: 401, message: 'raw 401' };

    const result = handleTenantJourneyError(err, router);

    expect(result).toEqual({ outcome: 'redirect' });
    expect(router.push).toHaveBeenCalledTimes(1);
    expect(router.push).toHaveBeenCalledWith('/accept/invite');
  });
});
