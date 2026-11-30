/**
 * Device lifecycle unit tests (TKT-207e, 2026-10-16).
 *
 * A fake device stands in for `mediasoup-client` (no browser RTC stack in
 * the suite); production injects the real `Device` via the default
 * factory. Covers load-once semantics, loaded/closed guards, and load
 * failure leaving the instance unloaded.
 */

import type { types } from 'mediasoup-client';
import {
  DEVICE_ALREADY_LOADED,
  DEVICE_CLOSED,
  DEVICE_NOT_LOADED,
  RtcDevice,
  type DeviceLike,
} from './device';

const CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

class FakeDevice implements DeviceLike {
  loaded = false;
  loadCalls = 0;
  constructor(private readonly failLoad = false) {}
  async load(_options: {
    routerRtpCapabilities: types.RtpCapabilities;
  }): Promise<void> {
    this.loadCalls += 1;
    if (this.failLoad) throw new Error('router caps refused');
    this.loaded = true;
  }
  get rtpCapabilities(): types.RtpCapabilities {
    return CAPS;
  }
}

describe('RtcDevice lifecycle', () => {
  it('loads once and exposes the loaded native device', async () => {
    const fake = new FakeDevice();
    const rtc = new RtcDevice(() => fake);
    expect(rtc.loaded).toBe(false);
    await rtc.load(CAPS);
    expect(rtc.loaded).toBe(true);
    expect(rtc.device()).toBe(fake);
    expect(fake.loadCalls).toBe(1);
  });

  it('guards use before load', () => {
    const rtc = new RtcDevice(() => new FakeDevice());
    expect(() => rtc.device()).toThrow(DEVICE_NOT_LOADED);
  });

  it('refuses a second load (sessions are single-use)', async () => {
    const rtc = new RtcDevice(() => new FakeDevice());
    await rtc.load(CAPS);
    await expect(rtc.load(CAPS)).rejects.toThrow(DEVICE_ALREADY_LOADED);
  });

  it('close is terminal: guards fire and reload is refused', async () => {
    const rtc = new RtcDevice(() => new FakeDevice());
    await rtc.load(CAPS);
    rtc.close();
    expect(rtc.loaded).toBe(false);
    expect(() => rtc.device()).toThrow(DEVICE_CLOSED);
    await expect(rtc.load(CAPS)).rejects.toThrow(DEVICE_CLOSED);
    expect(() => rtc.close()).not.toThrow();
  });

  it('a refused load leaves the instance unloaded', async () => {
    const rtc = new RtcDevice(() => new FakeDevice(true));
    await expect(rtc.load(CAPS)).rejects.toThrow('router caps refused');
    expect(rtc.loaded).toBe(false);
    expect(() => rtc.device()).toThrow(DEVICE_NOT_LOADED);
  });
});
