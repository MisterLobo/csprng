/**
 * mediasoup Device lifecycle (TKT-207e, 2026-10-16).
 *
 * `RtcDevice` owns the client-side mediasoup `Device`: load it against the
 * router RTP capabilities supplied by the signal server (TKT-207c owns the
 * server half and hands the capabilities over as an opaque input), expose
 * the loaded native device to the transport layer, and guard every use on
 * loaded-and-not-closed.
 *
 * Interim posture (TKT-207a `G-INTERIM-RTC-ENFORCEMENT`): this module
 * performs zero environment lookups (the signal URL and router capabilities
 * arrive as call arguments) and reaches no production key module. The
 * concrete `Device` constructor is injectable so suites run without a
 * browser RTC stack; production passes the real `mediasoup-client` Device.
 */

import { Device, type types } from 'mediasoup-client';

/** Thrown when the device is used before a successful `load`. */
export const DEVICE_NOT_LOADED = 'rtc: device not loaded';

/** Thrown when the device is used after `close`. */
export const DEVICE_CLOSED = 'rtc: device closed';

/** Thrown on a second `load` — sessions are single-use. */
export const DEVICE_ALREADY_LOADED = 'rtc: device already loaded';

/** Minimal structural view of the mediasoup Device this module drives. */
export interface DeviceLike {
  readonly loaded: boolean;
  load(options: {
    routerRtpCapabilities: types.RtpCapabilities;
  }): Promise<void>;
  readonly rtpCapabilities: types.RtpCapabilities;
}

/** Factory for the concrete device (production: the real Device). */
export type DeviceFactory = () => DeviceLike;

/** Production factory: a real `mediasoup-client` Device (browser-side). */
export function createRealDevice(): DeviceLike {
  return new Device();
}

/**
 * Client-side mediasoup Device lifecycle.
 *
 * One instance per session: `load` once, drive transports through
 * `device()`, `close` at session end. Reloading after close is refused —
 * sessions are single-use, matching the ephemeral-key stance in `e2ee.ts`.
 */
export class RtcDevice {
  private native: DeviceLike | null = null;
  private closedFlag = false;

  constructor(
    private readonly createDevice: DeviceFactory = createRealDevice,
  ) {}

  /** Load against the router RTP capabilities from the signal server. */
  async load(routerRtpCapabilities: types.RtpCapabilities): Promise<void> {
    if (this.closedFlag) throw new Error(DEVICE_CLOSED);
    if (this.native !== null) throw new Error(DEVICE_ALREADY_LOADED);
    const device = this.createDevice();
    await device.load({ routerRtpCapabilities });
    this.native = device;
  }

  /** True once `load` has resolved and before `close`. */
  get loaded(): boolean {
    return this.native !== null && this.native.loaded && !this.closedFlag;
  }

  /** The loaded native device for transport creation (guarded). */
  device(): DeviceLike {
    if (this.closedFlag) throw new Error(DEVICE_CLOSED);
    if (this.native === null || !this.native.loaded)
      throw new Error(DEVICE_NOT_LOADED);
    return this.native;
  }

  /** End the session: drop the native device; further use throws. */
  close(): void {
    this.closedFlag = true;
    this.native = null;
  }
}
