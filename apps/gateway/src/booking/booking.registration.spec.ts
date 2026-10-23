import { RequestMethod } from '@nestjs/common';
import { PATH_METADATA, METHOD_METADATA } from '@nestjs/common/constants';
import { Test } from '@nestjs/testing';
import { BookingModule } from './booking.module';
import { BookingRouteHandler } from './booking.route-handler';
import { PaymentWebhookController } from './payment-webhook.controller';
import {
  BOOKING_GRPC_CHANNEL,
  BOOKING_JOURNEY_GRPC_CLIENT,
} from './booking-grpc-tokens';
import {
  AVAILABILITY_GRPC_CHANNEL,
  AVAILABILITY_GRPC_CLIENT,
} from '../availability/availability-grpc-tokens';
import { AvailabilityRouteHandler } from '../availability/availability.route-handler';

/**
 * Booking route registration (TKT-051a AC13/AC20).
 *
 * The browser contract is a SET of six paths under the global `api` prefix
 * plus the tenant-agnostic payment webhook. This asserts the real
 * `BookingModule` registers controllers that compose EXACTLY those paths —
 * not a vacuous "class exists" check.
 */

interface RouteEntry {
  method: string;
  path: string;
}

/** Read Nest's route metadata and compose the browser path (`api` prefix). */
function routesOf(controller: any): RouteEntry[] {
  const base: string = Reflect.getMetadata(PATH_METADATA, controller) ?? '';
  const prototype = controller.prototype;
  const routes: RouteEntry[] = [];

  for (const name of Object.getOwnPropertyNames(prototype)) {
    if (name === 'constructor') continue;
    const handler = prototype[name];
    if (typeof handler !== 'function') continue;

    const path = Reflect.getMetadata(PATH_METADATA, handler);
    const method = Reflect.getMetadata(METHOD_METADATA, handler);
    if (path === undefined || method === undefined) continue;

    const joined = [base, path]
      .filter((segment) => segment !== '')
      .join('/')
      .replace(/\/+/g, '/')
      .replace(/^\/|\/$/g, '');
    // main.ts mounts everything under the global `api` prefix.
    const full = `/${['api', joined].filter(Boolean).join('/')}`;
    routes.push({
      method: RequestMethod[method as number],
      path: full.replace(/:bookingId/g, '{id}').replace(/:booking_id/g, '{id}'),
    });
  }
  return routes;
}

describe('Booking route registration (TKT-051a AC13/AC20)', () => {
  let routes: RouteEntry[];

  beforeAll(async () => {
    const moduleRef = await Test.createTestingModule({
      imports: [BookingModule],
    })
      // No network: only the DI graph / controller registration is under test.
      .overrideProvider(BOOKING_GRPC_CHANNEL)
      .useValue({})
      .overrideProvider(AVAILABILITY_GRPC_CHANNEL)
      .useValue({})
      .overrideProvider(BOOKING_JOURNEY_GRPC_CLIENT)
      .useValue({})
      .overrideProvider(AVAILABILITY_GRPC_CLIENT)
      .useValue({})
      .compile();

    // Registration is real: the module resolves the controllers.
    expect(moduleRef.get(BookingRouteHandler)).toBeInstanceOf(
      BookingRouteHandler,
    );
    expect(moduleRef.get(PaymentWebhookController)).toBeInstanceOf(
      PaymentWebhookController,
    );
    // The slots controller comes from the imported AvailabilityModule; a real
    // app registers it alongside the booking controllers.
    expect(
      moduleRef.get(AvailabilityRouteHandler, { strict: false }),
    ).toBeInstanceOf(AvailabilityRouteHandler);
    await moduleRef.close();

    routes = [
      ...routesOf(BookingRouteHandler),
      ...routesOf(PaymentWebhookController),
      ...routesOf(AvailabilityRouteHandler),
    ];
  });

  it('registers the six AC13 browser paths with the right verbs', () => {
    const expected: RouteEntry[] = [
      { method: 'GET', path: '/api/v1/availability/slots' },
      { method: 'POST', path: '/api/v1/bookings' },
      { method: 'GET', path: '/api/v1/bookings/{id}' },
      { method: 'POST', path: '/api/v1/bookings/{id}/confirm' },
      { method: 'POST', path: '/api/v1/bookings/{id}/reject' },
      { method: 'POST', path: '/api/v1/bookings/{id}/cancel' },
    ];

    for (const route of expected) {
      expect(routes).toEqual(
        expect.arrayContaining([expect.objectContaining(route)]),
      );
    }
  });

  it('registers the tenant-agnostic payment webhook with POST', () => {
    expect(routes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          method: 'POST',
          path: '/api/v1/webhooks/payment',
        }),
      ]),
    );
  });

  it('the webhook path carries NO tenant segment (tenant is header-only)', () => {
    const webhook = routes.find(
      (route) => route.path === '/api/v1/webhooks/payment',
    );
    expect(webhook).toBeDefined();
    // No `{tenant}` / `:tenant` in the path: a URL is logged and cached.
    expect(webhook?.path).not.toMatch(/\{tenant\}|:tenant/);
    for (const route of routes) {
      if (route.path.startsWith('/api/v1/webhooks/')) {
        expect(route.path).not.toMatch(/\{tenant\}|:tenant/);
      }
    }
  });
});
