/**
 * Booking create call site — the consumer-side booking DHKE wiring
 * (TKT-125m).
 *
 * This module is the FIRST production consumer of the booking leg
 * (`crk/booking-leg.ts`, TKT-125b): it runs the Flow-2 ceremony over the
 * booking PII and posts the sealed record through the EXISTING booking
 * create surface (`createBooking` in this lane's `./api`,
 * `POST /api/v1/bookings`) as the opaque base64 handoff. The ceremony
 * module itself is NOT modified — it stays network-free, which is the
 * property its own suite proves.
 *
 * ## What this module owns
 *
 * Composition and nothing else. It supplies the caller's inputs to
 * `sealBookingPiiForProvider`, projects the result with `toBookingHandoff`,
 * and assigns those base64 fields onto the request body FIELD BY FIELD.
 * The one projection in the ceremony module is the only place the envelope
 * is encoded, so there is no second encoder at this boundary: no re-encode,
 * no re-decode, no field renaming, and no generic spread that could carry a
 * caller's extra field into the envelope.
 *
 * ## What this module does NOT own
 *
 * It never produces the long-term ciphertext. That blob is the caller's
 * input (the Phase-2 own-data ceremony is unbuilt), and it is threaded
 * through the seal as the retained recovery copy — never derived, never
 * rewritten, never dropped here. It also never fetches the provider's
 * long-term public key: that is a caller-supplied parameter too, because no
 * client route for it exists yet. Both are named handoffs in the ticket,
 * not silent gaps.
 *
 * ## Degradation
 *
 * When the caller has no long-term ciphertext, the booking is still created
 * through the same surface as a Phase-0 plaintext row: no WASM load, no
 * seal, and no envelope field on the wire (an `undefined` optional is
 * dropped by `JSON.stringify`, so the request is byte-identical to a
 * surface-only create). The backend reads a NULL envelope as the truthful
 * Phase-0 value (`tenant.go:124`), which is why this is a degradation rather
 * than a fabrication.
 */

import {
  createBooking as postBooking,
  type BookingView,
  type CreateBookingRequest,
  type RequestOptions,
} from './api';
import { loadCryptoBackend } from '../crk/wasm-crypto';
import { openOwnDataKey } from '../crk/ceremony';
import {
  sealOwnDataCiphertext,
  sealBookingPiiForProvider,
  toBookingHandoff,
  wrapEphemeralConsumerPrivkey,
  type BookingHandoff,
  type BookingKeyContext,
} from '../crk/booking-leg';

/**
 * The booking create surface's own fields, in this module's own camelCase
 * vocabulary. The wire spelling belongs to the API layer and is applied in
 * exactly one place — {@link bookingRequestBody}.
 */
export interface BookingCreateInput {
  /** The counterparty being booked (opaque id, never an authority field). */
  readonly providerId: string;
  /** Requested window start (RFC 3339). */
  readonly slotStart: string;
  /** Requested window end (RFC 3339). */
  readonly slotEnd: string;
}

/**
 * The caller-supplied envelope inputs. PRESENT ONLY when the caller holds
 * the already-produced long-term ciphertext and its nonce — absent, the
 * call degrades to the Phase-0 plaintext row and no seal is attempted.
 */
export interface BookingSealInput {
  /**
   * The booking id the derivation AAD binds (registry row 4's first `lp()`
   * field). The consumer names it before the row exists and the provider
   * needs it back to reconstruct the tuple, so it travels with the
   * envelope. The booking ROW id is minted server-side and is not this
   * value's purpose.
   */
  readonly bookingId: string;
  /** Plaintext PII. Consumed into the AEAD; never leaves this module. */
  readonly piiPlaintext: Uint8Array;
  /** 32 B provider long-term public key, caller-supplied. */
  readonly providerLongtermPubkey: Uint8Array;
  /** Own-data recovery material. Absent → Phase-0 degradation. */
  readonly ownData: OwnData;
}

export interface OwnData {
  readonly crk: Uint8Array;
  readonly wrappedKey: Uint8Array;
  readonly wrappedNonce: Uint8Array;
  readonly kekSalt: Uint8Array;
}

/** What a booking-create caller supplies. */
export interface CreateBookingInput {
  /** The surface's own fields, always required. */
  readonly fields: BookingCreateInput;
  /** Absent → Phase-0 plaintext row through the same surface. */
  readonly seal?: BookingSealInput;
}

function isAllZero(bytes: Uint8Array): boolean {
  for (const b of bytes) {
    if (b !== 0) return false;
  }
  return true;
}

/**
 * Run the Flow-2 ceremony for one booking and project the opaque handoff.
 *
 * The backend is loaded here, on the sealed path only: a Phase-0 create has
 * no reason to initialize a WASM module it will not use.
 */
/** Internal seal options — server-resolved identity, never from client body. */
interface SealCtx {
  readonly tenantId: string;
  readonly sub: string;
}

async function sealHandoffForProvider(
  seal: BookingSealInput,
  ctx: SealCtx,
): Promise<BookingHandoff> {
  const backend = await loadCryptoBackend();
  const ownDataKey = openOwnDataKey(backend, {
    ...seal.ownData,
    tenantId: ctx.tenantId,
    sub: ctx.sub,
  });
  const sealedLt = sealOwnDataCiphertext(backend, {
    ownDataKey,
    piiPlaintext: seal.piiPlaintext,
    tenantId: ctx.tenantId,
    sub: ctx.sub,
    bookingId: seal.bookingId,
  });
  // Two of the four context fields are the ceremony's own OUTPUTS — the
  // fresh per-booking salt and the fresh ephemeral public — and the seal
  // produces both internally, ignoring the caller's values. They are passed
  // as 32 B all-zero placeholders only because the context type requires
  // the fields; the freshness assertion below is what rejects a seal that
  // ever stopped overriding them.
  const placeholders: Pick<
    BookingKeyContext,
    'dhSalt' | 'consumerEphemeralPubkey'
  > = {
    dhSalt: new Uint8Array(32),
    consumerEphemeralPubkey: new Uint8Array(32),
  };
  const sealed = sealBookingPiiForProvider(backend, {
    ctx: {
      bookingId: seal.bookingId,
      ...placeholders,
      providerLongtermPubkey: seal.providerLongtermPubkey,
    },
    piiPlaintext: seal.piiPlaintext,
    ciphertextLt: sealedLt.ct,
    ciphertextLtNonce: sealedLt.nonce,
  });
  // A CSPRNG draw of 32 B is never all zero, so this proves the seal minted
  // its own salt and ephemeral public instead of adopting the placeholders
  // above. It is a guard on THIS composition: if a future seal change
  // stopped overriding the caller's context, the failure lands here, not as
  // a booking posted under a constant salt.
  if (
    isAllZero(sealed.record.dhSalt) ||
    isAllZero(sealed.record.ephemeralConsumerPubkey)
  ) {
    throw new Error('booking: seal produced no fresh salt or ephemeral key');
  }
  const wrapped = wrapEphemeralConsumerPrivkey(backend, {
    ownDataKey,
    ephemeralPrivkey: sealed.ephemeral.privateHalfForDerivation(),
    tenantId: ctx.tenantId,
    sub: ctx.sub,
    bookingId: seal.bookingId,
  });
  // The projection is the only encoder: the record's bytes become these
  // base64 strings exactly once, and this call site hands them on.
  return toBookingHandoff(sealed.record, wrapped);
}

/**
 * Build the create request body.
 *
 * Assignment is FIELD BY FIELD from the projected handoff — no spread, no
 * rebuild. With no handoff every envelope key is `undefined`, which
 * `JSON.stringify` drops, so the Phase-0 request carries no envelope key at
 * all rather than an empty one.
 */
function bookingRequestBody(
  fields: BookingCreateInput,
  handoff: BookingHandoff | null,
): CreateBookingRequest {
  return {
    provider_id: fields.providerId,
    slot_start: fields.slotStart,
    slot_end: fields.slotEnd,
    alg: handoff?.alg,
    version: handoff?.version,
    bookingId: handoff?.bookingId,
    ciphertextEphemeralB64: handoff?.ciphertextEphemeralB64,
    ciphertextEphemeralNonceB64: handoff?.ciphertextEphemeralNonceB64,
    ciphertextLtB64: handoff?.ciphertextLtB64,
    ciphertextLtNonceB64: handoff?.ciphertextLtNonceB64,
    dhSaltB64: handoff?.dhSaltB64,
    ephemeralConsumerPubkeyB64: handoff?.ephemeralConsumerPubkeyB64,
    ephemeralConsumerWrappedPrivkeyB64:
      handoff?.ephemeralConsumerWrappedPrivkeyB64,
    ephemeralConsumerWrappedPrivkeyNonceB64:
      handoff?.ephemeralConsumerWrappedPrivkeyNonceB64,
  } satisfies CreateBookingRequest;
}

/**
 * Create a booking, sealing the PII for the provider when the caller
 * supplied the long-term ciphertext and degrading to a Phase-0 plaintext
 * row when it did not.
 *
 * Both paths go through the SAME surface function, so the envelope is an
 * additive opaque payload on the create rather than a second route. Failures
 * propagate unchanged: a ceremony failure throws the ceremony's generic
 * error, and a transport failure surfaces as the API layer's
 * `JourneyApiError` — no success is ever fabricated here.
 */
export async function createBooking(
  input: CreateBookingInput,
  opts: RequestOptions = {},
  sealCtx?: SealCtx,
): Promise<BookingView> {
  const seal = input.seal;
  if (!seal) {
    return postBooking(bookingRequestBody(input.fields, null), opts);
  }
  if (!sealCtx) {
    throw new Error(
      'booking: sealCtx (tenantId, sub) required for sealed path',
    );
  }
  const handoff = await sealHandoffForProvider(seal, sealCtx);
  return postBooking(bookingRequestBody(input.fields, handoff), opts);
}
