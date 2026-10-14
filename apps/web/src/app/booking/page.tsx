'use client';
import { useState } from 'react';

export default function BookingPage() {
  const [selectedSlot, setSelectedSlot] = useState<string | null>(null);
  const [depositDone, setDepositDone] = useState(false);

  return (
    <main className="max-w-md mx-auto px-4 py-8">
      <h1 className="text-xl font-bold mb-4">Booking — 480px mobile variant</h1>
      <section aria-label="Slot picker">
        <p>
          UTC-backed slot picker (≤30-day window) — stubbed against TKT-051a
          contract.
        </p>
        <div className="flex gap-2 mt-2">
          {['10:00', '14:00', '18:00'].map((t) => (
            <button
              key={t}
              onClick={() => setSelectedSlot(t)}
              className={`px-3 py-1 rounded border ${selectedSlot === t ? 'bg-blue-600 text-white' : 'bg-white text-black'}`}
            >
              {t}
            </button>
          ))}
        </div>
      </section>
      {selectedSlot && !depositDone && (
        <section aria-label="Deposit" className="mt-6">
          <button
            onClick={() => setDepositDone(true)}
            className="px-4 py-2 bg-green-600 text-white rounded"
          >
            Confirm deposit
          </button>
        </section>
      )}
      {depositDone && (
        <section aria-label="Confirmation" className="mt-6 text-green-700">
          <p>Confirmed — {selectedSlot}</p>
          <p>Provider: live discovery endpoint / TKT-106o (stubbed wire)</p>
        </section>
      )}
      <section
        aria-label="Taken and expiry states"
        className="mt-6 text-sm text-gray-600"
      >
        <p>
          Concurrent-taken / expiry (Timer-A 15min / Timer-B 48h) — core-side
          substrate (TKT-051a), unwired.
        </p>
      </section>
    </main>
  );
}
