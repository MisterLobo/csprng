import { RequestMethod } from '@nestjs/common';
import { PATH_METADATA, METHOD_METADATA } from '@nestjs/common/constants';
import { Test } from '@nestjs/testing';
import { AvailabilityModule } from './availability.module';
import { AvailabilityRouteHandler } from './availability.route-handler';
import {
  AVAILABILITY_GRPC_CHANNEL,
  AVAILABILITY_GRPC_CLIENT,
} from './availability-grpc-tokens';

/**
 * Availability route registration (TKT-051a AC13/AC14).
 *
 * Asserts the real `AvailabilityModule` registers its thin controller at the
 * browser path (`GET /api/v1/availability/slots`, global `api` prefix) and at
 * that path only — the slots leg owns no booking route.
 */

interface RouteEntry {
  method: string;
  path: string;
}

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
    routes.push({
      method: RequestMethod[method as number],
      path: `/${['api', joined].filter(Boolean).join('/')}`,
    });
  }
  return routes;
}

describe('Availability route registration (TKT-051a AC13)', () => {
  let routes: RouteEntry[];

  beforeAll(async () => {
    const moduleRef = await Test.createTestingModule({
      imports: [AvailabilityModule],
    })
      .overrideProvider(AVAILABILITY_GRPC_CHANNEL)
      .useValue({})
      .overrideProvider(AVAILABILITY_GRPC_CLIENT)
      .useValue({})
      .compile();

    expect(moduleRef.get(AvailabilityRouteHandler)).toBeInstanceOf(
      AvailabilityRouteHandler,
    );
    await moduleRef.close();

    routes = routesOf(AvailabilityRouteHandler);
  });

  it('registers GET /api/v1/availability/slots', () => {
    expect(routes).toEqual([
      { method: 'GET', path: '/api/v1/availability/slots' },
    ]);
  });

  it('the slots path carries no tenant segment', () => {
    for (const route of routes) {
      expect(route.path).not.toMatch(/\{tenant\}|:tenant/);
    }
  });
});
