import { AvailabilityRouteHandler } from './availability.route-handler';

/**
 * AC13 — GET /v1/availability/slots: the CONSUMER projection is the only
 * shape the browser receives. A privileged-view payload is re-projected at
 * the boundary: only provider_id / start_utc / end_utc survive, and
 * hold_id / name / reason are never forwarded (ADR-039 D4a/D28a).
 *
 * NEGATIVE CONTROL is the second case: the same guard must NOT pass a
 * payload that carries the privileged keys.
 */
function makeReq() {
  return { headers: {} } as any;
}

const privilegedSlot = {
  providerId: 'prov-1',
  startUtc: '2026-11-01T09:00:00Z',
  endUtc: '2026-11-01T09:30:00Z',
  holdId: 'hold-must-not-leak',
  name: 'private-provider-name',
  reason: 'internal-reason',
};

describe('AvailabilityRouteHandler (TKT-051a AC13)', () => {
  it('projects only provider_id / start_utc / end_utc, dropping hold_id / name / reason', async () => {
    const client = {
      querySlots: () => ({
        toPromise: () =>
          Promise.resolve({
            providerId: 'prov-1',
            slots: [privilegedSlot],
            nextCursor: '',
            windowAdjusted: false,
          }),
      }),
    } as any;
    const handler = new AvailabilityRouteHandler(client);

    const out = await handler.querySlots(
      'prov-1',
      '2026-11-01',
      '2026-11-02',
      '',
    );

    expect(out.slots).toHaveLength(1);
    expect(Object.keys(out.slots[0]).sort()).toEqual([
      'end_utc',
      'provider_id',
      'start_utc',
    ]);
    // NEGATIVE CONTROL: none of the privileged keys survived.
    expect(JSON.stringify(out)).not.toContain('hold-must-not-leak');
    expect(JSON.stringify(out)).not.toContain('private-provider-name');
    expect(JSON.stringify(out)).not.toContain('internal-reason');
  });

  it('fails closed with BOOKING_READ_AUDIT_UNAVAILABLE when the gRPC call fails', async () => {
    const client = {
      querySlots: () => ({
        toPromise: () => Promise.reject(new Error('upstream down')),
      }),
    } as any;
    const handler = new AvailabilityRouteHandler(client);

    await expect(
      handler.querySlots('prov-1', '2026-11-01', '2026-11-02', ''),
    ).rejects.toThrow('BOOKING_READ_AUDIT_UNAVAILABLE');
  });
});
