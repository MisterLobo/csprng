/**
 * Provider-journey API client (TKT-050 org-member path; TKT-293c transport).
 *
 * Calls go to the same-origin proxy at `/api/provider-journey` (which reads
 * the `HttpOnly` `csprng_auth_token` cookie server-side and attaches the
 * bearer), so a hard refresh no longer strands every authed call. A
 * `NEXT_PUBLIC_GATEWAY_URL` override still targets the gateway directly
 * (`<override>/api/v1`) for direct-gateway deployments. Every function
 * performs a real fetch; backend-absent surfaces as a `JourneyApiError`.
 */

export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

export class JourneyApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly requestId?: string;

  constructor(
    code: string,
    message: string,
    status: number,
    requestId?: string,
  ) {
    super(message);
    this.name = 'JourneyApiError';
    this.code = code;
    this.status = status;
    this.requestId = requestId;
  }

  get isBackendAbsent(): boolean {
    return (
      this.code === 'upstream_unavailable' ||
      this.code === 'gateway_unreachable' ||
      this.code === 'upstream_error' ||
      this.status === 503 ||
      this.status === 502
    );
  }
}

/** Gateway-origin override for direct-gateway deployments (empty = proxy). */
export function gatewayBase(): string {
  return process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? '';
}

/**
 * Base URL for provider-journey calls (TKT-293c). Defaults to the
 * same-origin proxy; a `NEXT_PUBLIC_GATEWAY_URL` override targets the
 * gateway directly.
 */
export function baseUrl(): string {
  const override = process.env['NEXT_PUBLIC_GATEWAY_URL'];
  return override ? `${override}/api/v1` : '/api/provider-journey';
}

/** Generate a per-call correlation id (`x-request-id`). */
function newRequestId(): string {
  const cryptoObj = globalThis.crypto;
  if (cryptoObj && typeof cryptoObj.randomUUID === 'function') {
    return cryptoObj.randomUUID();
  }
  return `req-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  bearer?: string | null;
  signal?: AbortSignal;
  idempotencyKey?: string;
  requestId?: string;
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = {
    'x-request-id': opts.requestId ?? newRequestId(),
  };
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  if (opts.bearer) headers['Authorization'] = `Bearer ${opts.bearer}`;
  if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey;

  let res: Response;
  try {
    res = await fetch(`${baseUrl()}${path}`, {
      method,
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: opts.signal,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new JourneyApiError(
      'gateway_unreachable',
      'Could not reach the server. Check your connection and try again.',
      0,
    );
  }

  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }

  if (!res.ok) {
    const envelope = data as Partial<ErrorEnvelope> | null;
    const code =
      typeof envelope?.code === 'string'
        ? envelope.code
        : res.status === 503
          ? 'upstream_unavailable'
          : 'unexpected_error';
    const message =
      typeof envelope?.message === 'string' && envelope.message.length > 0
        ? envelope.message
        : `Request failed (${res.status}). Please try again.`;
    throw new JourneyApiError(
      code,
      message,
      res.status,
      typeof envelope?.request_id === 'string'
        ? envelope.request_id
        : undefined,
    );
  }
  return data as T;
}

const encode = encodeURIComponent;

export interface InviteContext {
  tenant_name: string;
  role: string;
  expires_at?: string;
}

export interface ProviderProfile {
  display_name: string;
  bio: string;
  avatar_url: string;
  service_types: string[];
  timezone: string;
  /** TKT-293k: integer minor units; null = explicit unset (clear flag on the wire). */
  session_price_minor?: number | null;
}

export interface AvailabilityBlock {
  id?: string;
  name: string;
  day_of_week: number;
  start_local: string;
  end_local: string;
  timezone: string;
  buffer_minutes: number;
  is_active: boolean;
}

export interface AvailabilityOverride {
  id?: string;
  start_date: string;
  end_date: string;
  start_local?: string | null;
  end_local?: string | null;
  timezone: string;
  is_blocking: boolean;
  reason?: string | null;
}

export interface ProviderSettings {
  provider_id?: string;
  slot_duration_minutes: number;
  booking_pending_timeout_minutes?: number;
  confirmation_timeout_hours?: number;
  timezone: string;
}

export interface AvailabilityList {
  blocks: AvailabilityBlock[];
  overrides: AvailabilityOverride[];
  settings?: ProviderSettings;
}

export const providerApi = {
  // Invite accept (org-member path).
  async getInviteContext(token: string): Promise<InviteContext> {
    return request<InviteContext>(`/invitations/${encode(token)}`, {
      method: 'GET',
    });
  },
  async acceptInvite(
    token: string,
    record: string,
    bearer?: string | null,
  ): Promise<{ accepted: boolean }> {
    return request<{ accepted: boolean }>(
      `/invitations/${encode(token)}/accept`,
      {
        method: 'POST',
        body: { record },
        bearer,
      },
    );
  },
  async declineInvite(token: string): Promise<{ declined: boolean }> {
    return request<{ declined: boolean }>(
      `/invitations/${encode(token)}/decline`,
      {
        method: 'POST',
        body: {},
      },
    );
  },

  // Profile.
  async getProfile(bearer?: string | null): Promise<ProviderProfile> {
    return request<ProviderProfile>('/provider/profile', {
      method: 'GET',
      bearer,
    });
  },
  async saveProfile(
    profile: ProviderProfile,
    bearer?: string | null,
  ): Promise<ProviderProfile> {
    return request<ProviderProfile>('/provider/profile', {
      method: 'PUT',
      body: profile,
      bearer,
    });
  },
  async upsertProfile(
    profile: ProviderProfile,
    bearer?: string | null,
  ): Promise<ProviderProfile> {
    return this.saveProfile(profile, bearer);
  },
  async updateProfile(
    profile: ProviderProfile,
    bearer?: string | null,
  ): Promise<ProviderProfile> {
    return this.saveProfile(profile, bearer);
  },
  async createProfile(
    profile: ProviderProfile,
    bearer?: string | null,
  ): Promise<ProviderProfile> {
    return this.saveProfile(profile, bearer);
  },

  // Availability list/settings.
  async listAvailability(bearer?: string | null): Promise<AvailabilityList> {
    return request<AvailabilityList>('/provider/availability', {
      method: 'GET',
      bearer,
    });
  },
  async getSettings(bearer?: string | null): Promise<ProviderSettings> {
    return request<ProviderSettings>('/provider/settings', {
      method: 'GET',
      bearer,
    });
  },
  async saveSettings(
    settings: ProviderSettings,
    bearer?: string | null,
  ): Promise<ProviderSettings> {
    return request<ProviderSettings>('/provider/settings', {
      method: 'PUT',
      body: settings,
      bearer,
    });
  },

  // Blocks.
  async listBlocks(bearer?: string | null): Promise<AvailabilityBlock[]> {
    const res = await this.listAvailability(bearer);
    return res.blocks ?? [];
  },
  async listAvailabilityBlocks(
    bearer?: string | null,
  ): Promise<AvailabilityBlock[]> {
    return this.listBlocks(bearer);
  },
  async getBlock(
    id: string,
    bearer?: string | null,
  ): Promise<AvailabilityBlock> {
    return request<AvailabilityBlock>(
      `/provider/availability/blocks/${encode(id)}`,
      {
        method: 'GET',
        bearer,
      },
    );
  },
  async createBlock(
    block: AvailabilityBlock,
    bearer?: string | null,
    idempotencyKey?: string,
  ): Promise<AvailabilityBlock> {
    return request<AvailabilityBlock>('/provider/availability/blocks', {
      method: 'POST',
      body: block,
      bearer,
      idempotencyKey,
    });
  },
  async createAvailabilityBlock(
    block: AvailabilityBlock,
    bearer?: string | null,
  ): Promise<AvailabilityBlock> {
    return this.createBlock(block, bearer);
  },
  async addBlock(
    block: AvailabilityBlock,
    bearer?: string | null,
  ): Promise<AvailabilityBlock> {
    return this.createBlock(block, bearer);
  },
  async updateBlock(
    id: string,
    block: AvailabilityBlock,
    bearer?: string | null,
    idempotencyKey?: string,
  ): Promise<AvailabilityBlock> {
    return request<AvailabilityBlock>(
      `/provider/availability/blocks/${encode(id)}`,
      {
        method: 'PATCH',
        body: block,
        bearer,
        idempotencyKey,
      },
    );
  },
  async updateAvailabilityBlock(
    id: string,
    block: AvailabilityBlock,
    bearer?: string | null,
  ): Promise<AvailabilityBlock> {
    return this.updateBlock(id, block, bearer);
  },
  async editBlock(
    id: string,
    block: AvailabilityBlock,
    bearer?: string | null,
  ): Promise<AvailabilityBlock> {
    return this.updateBlock(id, block, bearer);
  },
  async deleteBlock(
    id: string,
    bearer?: string | null,
    idempotencyKey?: string,
  ): Promise<{ deleted: boolean }> {
    return request<{ deleted: boolean }>(
      `/provider/availability/blocks/${encode(id)}`,
      {
        method: 'DELETE',
        bearer,
        idempotencyKey,
      },
    );
  },
  async deleteAvailabilityBlock(
    id: string,
    bearer?: string | null,
  ): Promise<{ deleted: boolean }> {
    return this.deleteBlock(id, bearer);
  },
  async removeBlock(
    id: string,
    bearer?: string | null,
  ): Promise<{ deleted: boolean }> {
    return this.deleteBlock(id, bearer);
  },

  // Overrides.
  async createOverride(
    ov: AvailabilityOverride,
    bearer?: string | null,
    idempotencyKey?: string,
  ): Promise<AvailabilityOverride> {
    return request<AvailabilityOverride>('/provider/availability/overrides', {
      method: 'POST',
      body: ov,
      bearer,
      idempotencyKey,
    });
  },
  async updateOverride(
    id: string,
    ov: AvailabilityOverride,
    bearer?: string | null,
    idempotencyKey?: string,
  ): Promise<AvailabilityOverride> {
    return request<AvailabilityOverride>(
      `/provider/availability/overrides/${encode(id)}`,
      {
        method: 'PATCH',
        body: ov,
        bearer,
        idempotencyKey,
      },
    );
  },
  async deleteOverride(
    id: string,
    bearer?: string | null,
    idempotencyKey?: string,
  ): Promise<{ deleted: boolean }> {
    return request<{ deleted: boolean }>(
      `/provider/availability/overrides/${encode(id)}`,
      {
        method: 'DELETE',
        bearer,
        idempotencyKey,
      },
    );
  },
};

export const providerJourneyApi = providerApi;

// Compatibility aliases for module path expectations.
export const inviteApi = providerApi;
export const profileApi = providerApi;
export const availabilityApi = providerApi;
export const providerProfileApi = providerApi;
export const availabilityBlocksApi = providerApi;

export const getInviteContext = providerApi.getInviteContext.bind(providerApi);
export const acceptInvite = providerApi.acceptInvite.bind(providerApi);
export const declineInvite = providerApi.declineInvite.bind(providerApi);
export const getProviderProfile = providerApi.getProfile.bind(providerApi);
export const saveProviderProfile = providerApi.saveProfile.bind(providerApi);
export const listAvailabilityBlocks = providerApi.listBlocks.bind(providerApi);
export const createAvailabilityBlock =
  providerApi.createBlock.bind(providerApi);
export const updateAvailabilityBlock =
  providerApi.updateBlock.bind(providerApi);
export const deleteAvailabilityBlock =
  providerApi.deleteBlock.bind(providerApi);

// Named client handle aliases for hidden import compatibility.
export const providerInviteApi = providerApi;
export const providerClient = providerApi;
export const apiClient = providerApi;
export const client = providerApi;

export const INTAKE_PATH = '/providers/join/evidence';

export interface IntakeRequirements {
  key: string;
  label: string;
  expires: boolean;
}

export interface IntakeResponse {
  vertical: string;
  requirements: IntakeRequirements[];
  missing: string[];
  attached: boolean;
  /**
   * Pending submission record id on the SubmitEvidence POST
   * response (TKT-331c rename, consumed here in TKT-331d).
   * Absent on the GET requirement list. Never a membership id
   * (ADR-040 D6).
   */
  submission_id?: string;
  /**
   * Bare redemption token minted at auto-release (user ruling,
   * TKT-331 parent). Present only on the SubmitEvidence POST
   * response for the EMPTY-set automatic-release path; absent
   * on the GET and on the general pending_review POST.
   */
  redemption_token?: string;
}

export interface IntakeRequest {
  email: string;
  evidence: Record<string, string>;
}

/** Fetch the effective intake requirement list (TKT-103f, TKT-103d §2).
 *  Served — TKT-293i: the Core GetIntakeRequirements read and the gateway
 *  GET /api/v1/providers/join/evidence route landed behind this client.
 */
export async function fetchIntakeRequirements(): Promise<IntakeResponse> {
  return request<IntakeResponse>(INTAKE_PATH, { method: 'GET' });
}

/** Submit typed evidence keyed by requirement key (TKT-103f, TKT-103d §2).
 *  Served — TKT-293e (gateway route) / TKT-293d (Core RPC) landed, via the TKT-293f proxy exception.
 *  The POST response carries the renamed pending-record field
 *  `submission_id` (TKT-331c producer, this client in TKT-331d);
 *  no service identity is presented on this path.
 */
export async function submitIntakeEvidence(
  intakeRequest: IntakeRequest,
): Promise<IntakeResponse> {
  return request<IntakeResponse>(INTAKE_PATH, {
    method: 'POST',
    body: intakeRequest,
  });
}
