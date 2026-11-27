import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import { api, ApiClientError } from '../api/client';
import type { CharacterProfile, OptimizationResult, SimJob } from '../types/api';

function makeChar(overrides: Partial<CharacterProfile> = {}): CharacterProfile {
  return {
    id: 1,
    name: 'Andazari',
    realmId: 1,
    realmName: 'Illidan',
    realmSlug: 'illidan',
    region: 'us',
    level: 90,
    classId: 6,
    className: 'Death Knight',
    classSlug: 'deathknight',
    raceId: 2,
    raceName: 'Orc',
    raceSlug: 'orc',
    faction: 1,
    activeSpecId: 251,
    specName: 'Frost',
    specSlug: 'frost',
    role: 'attack',
    equippedItemLevel: 305,
    gold: 10000,
    warbankGold: 0,
    talentLoadoutCode: 'CsP_VALID',
    talentSource: 'battlenet',
    availableSpecs: [
      {
        specId: 251,
        specName: 'Frost',
        specSlug: 'frost',
        role: 'attack',
        heroTreeName: 'Deathbringer',
        loadoutCode: 'CsP_VALID',
        source: 'battlenet',
        isActive: true,
      },
      {
        specId: 250,
        specName: 'Blood',
        specSlug: 'blood',
        role: 'tank',
        heroTreeName: 'Sanlayn',
        loadoutCode: 'CoP_BLOOD',
        source: 'battlenet',
        isActive: false,
      },
    ],
    equippedItems: {
      '1': {
        instanceId: 'eq-1',
        source: 'equipped',
        slot: 1,
        itemId: 270001,
        name: 'Hero Helm',
        itemLevel: 305,
        quality: 4,
        inventoryType: 1,
        classId: 4,
        subclassId: 4,
        primaryStat: 3,
      },
    },
    bagItems: [
      {
        instanceId: 'bag-1',
        source: 'bag',
        slot: 1,
        itemId: 270002,
        name: 'Mythic Helm',
        itemLevel: 318,
        quality: 4,
        inventoryType: 1,
        classId: 4,
        subclassId: 4,
        primaryStat: 3,
      },
    ],
    highestItemLevel: {},
    currencies: {
      '3465': {
        currencyId: 3465,
        name: 'Venomblight Manaflux',
        quantity: 3,
        max: 8,
        totalQuantity: 3,
        weekQuantity: 0,
        weekMax: 0,
      },
    },
    publicMode: false,
    fetchedAt: new Date().toISOString(),
    ...overrides,
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('api/client.ts error and AbortSignal handling', () => {
  it('throws typed ApiClientError for JSON errors, plain-text errors, and malformed 200 JSON', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch');

    fetchMock.mockResolvedValueOnce(
      jsonResponse({ error: { code: 'INVALID_USERNAME', message: 'bad user' } }, 400)
    );
    await expect(api.fetchWowthingUser('bad!')).rejects.toMatchObject({
      name: 'Error',
      code: 'INVALID_USERNAME',
      message: 'bad user',
      status: 400,
    });

    fetchMock.mockResolvedValueOnce(new Response('upstream gateway down', { status: 502 }));
    await expect(api.getHealth()).rejects.toBeInstanceOf(ApiClientError);

    fetchMock.mockResolvedValueOnce(new Response('not-json', { status: 200 }));
    await expect(api.listSims()).rejects.toMatchObject({ code: 'INVALID_JSON', status: 200 });
  });
});

describe('<App /> end-to-end state machine', () => {
  it('loads profile, resets Catalyst charges on alt switch, runs a sim with double-submit guard, and displays results', async () => {
    const mainChar = makeChar({ id: 1, name: 'Andazari' });
    const altChar = makeChar({
      id: 2,
      name: 'ZeroChargeAlt',
      currencies: {},
    });

    const completedJob: SimJob = {
      id: 'sim-42',
      characterName: 'ZeroChargeAlt',
      realmSlug: 'illidan',
      region: 'us',
      specName: 'Frost',
      upgradeMode: 'existing',
      status: 'completed',
      stage: 'done',
      progressPct: 100,
      totalCombinations: 4,
      settingsJson: '{}',
      createdAt: 1700000000,
      updatedAt: 1700000005,
    };
    const simResult: OptimizationResult = {
      engine: 'simc',
      metric: 'dps',
      baselineDps: 150000,
      winning: {
        candidateId: 'c_1',
        meanDps: 162000,
        dpsDelta: 12000,
        dpsDeltaPct: 8.0,
        swaps: [],
        budget: { affordable: true, totalGoldCost: 0, crestsSpent: {} },
      },
      topCandidates: [],
      totalCombinations: 4,
      rawSearchSpace: 4,
      pruned: false,
      durationMs: 320,
    };

    let createCalls = 0;
    let pollCalls = 0;

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url === '/api/health') {
        return jsonResponse({ status: 'ok', dbOk: true, simcOk: true, qeOk: true, armoryOk: true });
      }
      if (url === '/api/upgrade-rules') {
        return jsonResponse({
          seasonKey: 'midnight-s2',
          displayName: 'Midnight S2',
          catalystCurrencyId: 3465,
          catalystCurrencyName: 'Venomblight Manaflux',
          upConversionCost: 45,
          upConversionYield: 15,
          warbandDiscountPct: 50,
          tracks: [],
        });
      }
      if (url === '/api/sims' && (!init?.method || init.method === 'GET')) {
        return jsonResponse({ jobs: pollCalls > 0 ? [completedJob] : [] });
      }
      if (url === '/api/wowthing/user') {
        return jsonResponse({
          username: 'tcarlton',
          publicMode: false,
          warbankGold: 0,
          characters: [mainChar, altChar],
        });
      }
      if (url === '/api/character/prepare') {
        const body = JSON.parse(String(init?.body ?? '{}'));
        const isMain = body.character.id === 1;
        return jsonResponse({
          character: body.character,
          rawSimc: `deathknight="${body.character.name}"\n`,
          slotHighWater: {},
          warbandDiscounts: {},
          availableCatalystCharges: isMain ? 3 : 0,
        });
      }
      if (url === '/api/sims' && init?.method === 'POST') {
        createCalls++;
        return jsonResponse(
          {
            job: {
              ...completedJob,
              status: 'running',
              stage: 'stage 1',
              progressPct: 30,
            },
          },
          202
        );
      }
      if (url === '/api/sims/sim-42') {
        pollCalls++;
        return jsonResponse({ job: completedJob, result: simResult });
      }
      return jsonResponse({ error: { code: 'NOT_FOUND', message: url } }, 404);
    });

    render(<App />);

    // Wait for initial health pills
    await waitFor(() => {
      expect(screen.getByText(/SimC: Ready/i)).toBeInTheDocument();
    });

    // Fetch wowthing profile with 2 characters
    fireEvent.change(screen.getByLabelText(/WoWthing Username or Profile URL/i), {
      target: { value: 'tcarlton' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Load Profile/i }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Andazari/i })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /ZeroChargeAlt/i })).toBeInTheDocument();
    });

    // Select 3-charge main, enable Catalyst, then switch to 0-charge alt -> maxCharges must reset!
    fireEvent.click(screen.getByRole('button', { name: /Andazari/i }));
    await waitFor(() => {
      expect(screen.getByText(/2\. Andazari/i)).toBeInTheDocument();
    });

    fireEvent.click(screen.getByLabelText(/Use Matrix Catalyst charges/i));
    expect(screen.getByLabelText(/Max Charges to Spend/i)).toHaveValue(3);

    fireEvent.click(screen.getByRole('button', { name: /ZeroChargeAlt/i }));
    await waitFor(() => {
      expect(screen.getByText(/2\. ZeroChargeAlt/i)).toBeInTheDocument();
    });
    // Must not keep main's 3 charges on the 0-charge alt (input displays min 1 when 0 available).
    expect(screen.getByLabelText(/Max Charges to Spend/i)).toHaveValue(1);

    // Double-click Run Sim -> only 1 POST /api/sims is sent.
    const runBtn = screen.getByRole('button', { name: /Find Best Gear Locally/i });
    fireEvent.click(runBtn);
    fireEvent.click(runBtn);

    await waitFor(
      () => {
        expect(screen.getByText('162,000')).toBeInTheDocument();
      },
      { timeout: 4000 }
    );
    expect(createCalls).toBe(1);
    expect(pollCalls).toBeGreaterThanOrEqual(1);
  });
});

