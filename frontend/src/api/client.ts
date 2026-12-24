import type {
  BagFodderOptions,
  CatalystOptions,
  CharacterProfile,
  HealthResponse,
  PrepareCharacterResponse,
  SeasonRules,
  SimJob,
  SimJobDetailResponse,
  SimJobListResponse,
  SimSettings,
  TierAppearanceOptions,
  UpgradeMode,
  UserCharactersResponse,
} from '../types/api';

export class ApiClientError extends Error {
  public readonly code: string;
  public readonly status: number;

  constructor(code: string, message: string, status: number) {
    super(message);
    this.code = code;
    this.status = status;
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });

  const text = await res.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      if (!res.ok) {
        throw new ApiClientError('HTTP_ERROR', `HTTP ${res.status}: ${text.slice(0, 200)}`, res.status);
      }
      throw new ApiClientError('INVALID_JSON', 'Server returned invalid JSON', res.status);
    }
  }

  if (!res.ok) {
    const errObj = (parsed as { error?: { code?: string; message?: string } } | null)?.error;
    throw new ApiClientError(
      errObj?.code ?? 'HTTP_ERROR',
      errObj?.message ?? `Request failed with status ${res.status}`,
      res.status
    );
  }

  return parsed as T;
}

export const api = {
  getHealth: () => requestJSON<HealthResponse>('/api/health'),

  getUpgradeRules: () => requestJSON<SeasonRules>('/api/upgrade-rules'),

  fetchWowthingUser: (username: string, sessionCookie?: string, signal?: AbortSignal) =>
    requestJSON<UserCharactersResponse>('/api/wowthing/user', {
      method: 'POST',
      body: JSON.stringify({ username, sessionCookie: sessionCookie || '' }),
      signal,
    }),

  prepareCharacter: (character: CharacterProfile, selectedSpecId?: number, signal?: AbortSignal) =>
    requestJSON<PrepareCharacterResponse>('/api/character/prepare', {
      method: 'POST',
      body: JSON.stringify({
        character,
        ...(selectedSpecId ? { selectedSpecId } : {}),
      }),
      signal,
    }),

  createSim: (payload: {
    character: CharacterProfile;
    mode: UpgradeMode;
    settings: SimSettings;
    catalyst?: CatalystOptions;
    tierAppearance?: TierAppearanceOptions;
    bagFodder?: BagFodderOptions;
    excludedInstanceIds?: string[];
    pinnedBySlot?: Record<number, string>;
    maxCombinations?: number;
  }) =>
    requestJSON<{ job: SimJob }>('/api/sims', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listSims: (opts?: { page?: number; pageSize?: number; signal?: AbortSignal } | AbortSignal) => {
    let page: number | undefined;
    let pageSize: number | undefined;
    let signal: AbortSignal | undefined;
    if (opts) {
      if (opts instanceof AbortSignal) {
        signal = opts;
      } else {
        page = opts.page;
        pageSize = opts.pageSize;
        signal = opts.signal;
      }
    }
    const params = new URLSearchParams();
    if (page && page > 1) params.set('page', String(page));
    if (pageSize && pageSize !== 10) params.set('pageSize', String(pageSize));
    const qs = params.toString();
    return requestJSON<SimJobListResponse>(qs ? `/api/sims?${qs}` : '/api/sims', { signal });
  },

  getSim: (id: string, signal?: AbortSignal) =>
    requestJSON<SimJobDetailResponse>(`/api/sims/${encodeURIComponent(id)}`, { signal }),

  cancelSim: (id: string) =>
    requestJSON<{ id: string; cancelled: boolean }>(`/api/sims/${encodeURIComponent(id)}/cancel`, {
      method: 'POST',
    }),
};

