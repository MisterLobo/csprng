'use client';

import { useEffect, useState } from 'react';
import styles from './DevicePicker.module.css';

export type DeviceKind = 'camera' | 'microphone' | 'speaker';
export type DevicePickerVariant = 'full' | 'compact' | 'chevron';

export interface DeviceOption {
  deviceId: string;
  label: string;
  kind: string;
}

export interface DevicePickerProps {
  kind: DeviceKind;
  /** Compact renders inside the in-call Settings dialog; chevron is the mic-only quick-switch. */
  variant?: DevicePickerVariant;
  /** Supplied options; when omitted the picker enumerates on mount. */
  devices?: DeviceOption[];
  selectedId?: string;
  onSelect?: (deviceId: string) => void;
  /** 0..1 mic level for the lobby test meter (full microphone variant). */
  level?: number;
}

export const DEVICE_STORAGE_KEY = 'callscreen.devices.v1';
const HINT_COPY = 'Names appear after you allow access.';
const KIND_NOUN: Record<DeviceKind, string> = {
  camera: 'Camera',
  microphone: 'Microphone',
  speaker: 'Speaker',
};
const MEDIA_KIND: Record<DeviceKind, string> = {
  camera: 'videoinput',
  microphone: 'audioinput',
  speaker: 'audiooutput',
};

function fallbackLabel(kind: DeviceKind, index: number): string {
  return `${KIND_NOUN[kind]} ${index + 1}`;
}

function speakerSupported(): boolean {
  if (typeof HTMLMediaElement === 'undefined') return false;
  return 'setSinkId' in HTMLMediaElement.prototype;
}

function readStored(kind: DeviceKind): string | undefined {
  try {
    if (typeof window === 'undefined' || !('localStorage' in window))
      return undefined;
    const raw = window.localStorage.getItem(DEVICE_STORAGE_KEY);
    if (!raw) return undefined;
    const parsed = JSON.parse(raw) as Partial<Record<DeviceKind, string>>;
    return parsed[kind];
  } catch {
    return undefined;
  }
}

function writeStored(kind: DeviceKind, deviceId: string): void {
  try {
    if (typeof window === 'undefined' || !('localStorage' in window)) return;
    const raw = window.localStorage.getItem(DEVICE_STORAGE_KEY);
    const parsed = (raw ? JSON.parse(raw) : {}) as Partial<
      Record<DeviceKind, string>
    >;
    parsed[kind] = deviceId;
    window.localStorage.setItem(DEVICE_STORAGE_KEY, JSON.stringify(parsed));
  } catch {
    /* storage unavailable — selection still applies for this session */
  }
}

export default function DevicePicker({
  kind,
  variant = 'full',
  devices,
  selectedId,
  onSelect,
  level,
}: DevicePickerProps) {
  const [autoDevices, setAutoDevices] = useState<DeviceOption[]>([]);
  const [storedId, setStoredId] = useState<string | undefined>(undefined);
  // The speaker row is omitted (not disabled) where setSinkId is absent.
  // The support check runs before hooks so hook order stays stable.
  const supported = kind !== 'speaker' || speakerSupported();

  useEffect(() => {
    setStoredId(readStored(kind));
  }, [kind]);

  useEffect(() => {
    if (devices !== undefined) return;
    if (
      typeof navigator === 'undefined' ||
      !navigator.mediaDevices?.enumerateDevices
    )
      return;
    let cancelled = false;
    navigator.mediaDevices
      .enumerateDevices()
      .then((all) => {
        if (cancelled) return;
        setAutoDevices(
          all
            .filter((d) => d.kind === MEDIA_KIND[kind])
            .map((d) => ({
              deviceId: d.deviceId,
              label: d.label,
              kind: d.kind,
            })),
        );
      })
      .catch(() => {
        /* enumeration failure surfaces as the fallback list */
      });
    return () => {
      cancelled = true;
    };
  }, [devices, kind]);

  const options = devices ?? autoDevices;
  const effectiveId = selectedId ?? storedId ?? options[0]?.deviceId ?? '';

  const handleSelect = (deviceId: string) => {
    writeStored(kind, deviceId);
    setStoredId(deviceId);
    onSelect?.(deviceId);
  };

  if (!supported) return null;

  if (variant === 'chevron') {
    return (
      <div className={styles.chevronWrap}>
        <label className={styles.visuallyHidden} htmlFor="mic-quick-switch">
          Switch microphone
        </label>
        <select
          id="mic-quick-switch"
          className={styles.chevronSelect}
          aria-label="Switch microphone"
          value={effectiveId}
          onChange={(e) => handleSelect(e.target.value)}
        >
          {options.map((d, i) => (
            <option key={d.deviceId || i} value={d.deviceId}>
              {d.label || fallbackLabel(kind, i)}
            </option>
          ))}
        </select>
      </div>
    );
  }

  const selectId = `device-picker-${kind}`;
  const showMeter =
    kind === 'microphone' && variant === 'full' && typeof level === 'number';
  const segments = 5;
  const litCount =
    typeof level === 'number'
      ? Math.max(0, Math.min(segments, Math.round(level * segments)))
      : 0;
  const levelWord = typeof level === 'number' && level >= 0.3 ? 'good' : 'low';

  return (
    <div className={variant === 'compact' ? styles.compact : styles.full}>
      <label className={styles.label} htmlFor={selectId}>
        {KIND_NOUN[kind]}
      </label>
      <select
        id={selectId}
        className={styles.select}
        value={effectiveId}
        onChange={(e) => handleSelect(e.target.value)}
      >
        {options.length === 0 ? (
          <option value="">{fallbackLabel(kind, 0)}</option>
        ) : (
          options.map((d, i) => (
            <option key={d.deviceId || i} value={d.deviceId}>
              {d.label || fallbackLabel(kind, i)}
            </option>
          ))
        )}
      </select>
      <p className={styles.hint}>{HINT_COPY}</p>
      {showMeter ? (
        <div className={styles.meterRow}>
          <div className={styles.meter} aria-hidden="true">
            {Array.from({ length: segments }, (_, i) => (
              <span
                key={i}
                className={i < litCount ? styles.segmentLit : styles.segment}
              />
            ))}
          </div>
          <span className={styles.meterText}>Mic level: {levelWord}</span>
        </div>
      ) : null}
    </div>
  );
}
