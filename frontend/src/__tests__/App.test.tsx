import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { CharacterOverview } from '../components/CharacterOverview';
import { ProfileLoader } from '../components/ProfileLoader';
import { RaidbotsExport } from '../components/RaidbotsExport';
import { SimConfigurator } from '../components/SimConfigurator';
import { SimResults } from '../components/SimResults';
import type { CharacterProfile, OptimizationResult, SimJob } from '../types/api';

describe('RaidbotsExport (AC-006)', () => {
  it('copies raw .simc to clipboard and shows confirmation without triggering any network sim call', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    const fetchSpy = vi.spyOn(globalThis, 'fetch');

    const raw = 'warrior="Arthas"\nlevel=90\nhead=,id=200001\n### Gear from Bags\n# head=,id=200002\n';
    render(<RaidbotsExport characterName="Arthas" rawSimc={raw} />);

    fireEvent.click(screen.getByRole('button', { name: /Copy \.simc for Raidbots/i }));

    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith(raw);
    });
    expect(screen.getByRole('status')).toHaveTextContent(/Copied raw \.simc/i);
    expect(fetchSpy).not.toHaveBeenCalled();
    fetchSpy.mockRestore();
  });
});

describe('SimConfigurator (AC-007)', () => {
  it('allows switching between all three upgrade modes and fight settings', () => {
    const onModeChange = vi.fn();
    const onSettingsChange = vi.fn();
    const onRunSim = vi.fn();

    render(
      <SimConfigurator
        mode="existing"
        settings={{
          fightStyle: 'Patchwerk',
          targets: 1,
          durationSec: 300,
          targetError: 0.2,
          iterations: 0,
          bloodlust: true,
          arcaneIntellect: true,
          battleShout: true,
          fortitude: true,
          markOfTheWild: true,
          chaosBrand: true,
          mysticTouch: true,
          skyfury: true,
          huntersMark: true,
          bleeding: true,
          flask: '',
          food: '',
          augmentRune: false,
          potion: '',
        }}
        simcAvailable={true}
        running={false}
        onModeChange={onModeChange}
        onSettingsChange={onSettingsChange}
        onRunSim={onRunSim}
      />
    );

    fireEvent.click(screen.getByLabelText(/Upgrade Using All Currency/i));
    expect(onModeChange).toHaveBeenCalledWith('all-currency');

    fireEvent.click(screen.getByLabelText(/Upgrade with Gold Only/i));
    expect(onModeChange).toHaveBeenCalledWith('gold-only');

    fireEvent.change(screen.getByLabelText(/Fight Style/i), { target: { value: 'DungeonSlice' } });
    expect(onSettingsChange).toHaveBeenCalledWith(
      expect.objectContaining({ fightStyle: 'DungeonSlice', durationSec: 360, targets: 1 })
    );

    fireEvent.click(screen.getByRole('button', { name: /Find Best Gear Locally/i }));
    expect(onRunSim).toHaveBeenCalledTimes(1);
  });
});

describe('SimResults (null swaps regression)', () => {
  it('renders cleanly when baseline wins and swaps is null in JSON', () => {
    const job: SimJob = {
      id: 'job-1',
      characterName: 'Ninjanda',
      realmSlug: 'thunderhorn',
      region: 'us',
      specName: 'Brewmaster',
      upgradeMode: 'gold-only',
      status: 'completed',
      stage: 'done',
      progressPct: 100,
      totalCombinations: 10,
      settingsJson: '{}',
      createdAt: 1700000000,
      updatedAt: 1700000005,
    };
    const result = {
      baselineDps: 97210,
      winning: {
        candidateId: 'baseline',
        meanDps: 97210,
        dpsDelta: 0,
        dpsDeltaPct: 0,
        swaps: null,
        budget: { affordable: true, totalGoldCost: 0, crestsSpent: {} },
      },
      topCandidates: [],
      totalCombinations: 10,
      rawSearchSpace: 10,
      pruned: false,
      durationMs: 4200,
    } as unknown as OptimizationResult;

    render(
      <SimResults
        job={job}
        result={result}
        history={[job]}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
      />
    );

    expect(
      screen.getByText(/Your currently equipped gear is already optimal for this mode!/i)
    ).toBeInTheDocument();
  });
});

describe('CharacterOverview Spec + Hero Tree selector', () => {
  it('lists available specs with hero tree names and triggers onSelectSpec', () => {
    const onSelectSpec = vi.fn();
    const char: CharacterProfile = {
      id: 1,
      name: 'Ninjanda',
      realmId: 1,
      realmName: 'Thunderhorn',
      realmSlug: 'thunderhorn',
      region: 'us',
      level: 90,
      classId: 10,
      className: 'Monk',
      classSlug: 'monk',
      raceId: 29,
      raceName: 'Void Elf',
      raceSlug: 'void_elf',
      faction: 0,
      activeSpecId: 268,
      specName: 'Brewmaster',
      specSlug: 'brewmaster',
      role: 'tank',
      equippedItemLevel: 300,
      gold: 5000,
      warbankGold: 0,
      talentLoadoutCode: 'CwQ_BM',
      talentSource: 'battlenet',
      availableSpecs: [
        {
          specId: 268,
          specName: 'Brewmaster',
          specSlug: 'brewmaster',
          role: 'tank',
          heroTreeName: 'Master of Harmony',
          loadoutCode: 'CwQ_BM',
          source: 'battlenet',
          isActive: true,
        },
        {
          specId: 269,
          specName: 'Windwalker',
          specSlug: 'windwalker',
          role: 'attack',
          heroTreeName: 'Shado-Pan',
          loadoutCode: 'C0Q_WW',
          source: 'battlenet',
          isActive: false,
        },
      ],
      equippedItems: {},
      bagItems: [],
      highestItemLevel: {},
      currencies: {},
      publicMode: false,
      fetchedAt: new Date().toISOString(),
    };

    render(
      <CharacterOverview
        character={char}
        rules={null}
        warbandDiscounts={{}}
        excludedIds={new Set()}
        onToggleBagItem={vi.fn()}
        onSelectSpec={onSelectSpec}
      />
    );

    const select = screen.getByLabelText(/Spec & Hero Talent Build/i);
    expect(select).toHaveDisplayValue('Brewmaster — Master of Harmony (Active)');
    expect(screen.getByRole('option', { name: 'Windwalker — Shado-Pan' })).toBeInTheDocument();

    fireEvent.change(select, { target: { value: '269' } });
    expect(onSelectSpec).toHaveBeenCalledWith(269);
  });
});

describe('QE Live Healing Engine UI', () => {
  it('shows QE Live Raid/Dungeon controls for healers and renders HPS metrics in results', () => {
    const onSettingsChange = vi.fn();
    render(
      <SimConfigurator
        characterRole="heal"
        mode="gold-only"
        settings={{
          engine: 'qe-live',
          contentType: 'Raid',
          fightStyle: 'Patchwerk',
          targets: 1,
          durationSec: 300,
          targetError: 0.2,
          iterations: 0,
          bloodlust: true,
          arcaneIntellect: true,
          battleShout: true,
          fortitude: true,
          markOfTheWild: true,
          chaosBrand: true,
          mysticTouch: true,
          skyfury: true,
          huntersMark: true,
          bleeding: true,
          flask: '',
          food: '',
          augmentRune: false,
          potion: '',
        }}
        simcAvailable={true}
        qeAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={onSettingsChange}
        onRunSim={vi.fn()}
      />
    );

    expect(screen.getByRole('button', { name: /Find Best Healing Gear \(QE Live\)/i })).toBeEnabled();
    fireEvent.change(screen.getByLabelText(/Content Type/i), { target: { value: 'Dungeon' } });
    expect(onSettingsChange).toHaveBeenCalledWith(
      expect.objectContaining({ contentType: 'Dungeon' })
    );

    const healResult: OptimizationResult = {
      engine: 'qe-live',
      metric: 'hps',
      contentType: 'Raid',
      modelName: 'Mistweaver Monk (Conduit of the Celestials)',
      baselineDps: 420000,
      winning: {
        candidateId: 'c_1',
        meanDps: 438500,
        dpsDelta: 18500,
        dpsDeltaPct: 4.4,
        swaps: [],
        budget: { affordable: true, totalGoldCost: 0, crestsSpent: {} },
      },
      topCandidates: [],
      totalCombinations: 12,
      rawSearchSpace: 12,
      pruned: false,
      durationMs: 420,
    };

    render(
      <SimResults
        job={null}
        result={healResult}
        history={[]}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
      />
    );

    expect(screen.getByText(/QE Live Healing Engine/i)).toBeInTheDocument();
    expect(screen.getByText('Baseline HPS')).toBeInTheDocument();
    expect(screen.getByText('Best Loadout HPS')).toBeInTheDocument();
    expect(screen.getByText('HPS Gain')).toBeInTheDocument();
  });
});

describe('Matrix Catalyst Configurator & Results UI', () => {
  it('allows enabling Catalyst with Hero+ track filter and renders Catalyst conversions in results', () => {
    const onCatalystChange = vi.fn();
    render(
      <SimConfigurator
        characterRole="attack"
        mode="gold-only"
        settings={{
          engine: 'simc',
          fightStyle: 'Patchwerk',
          targets: 1,
          durationSec: 300,
          targetError: 0.2,
          iterations: 0,
          bloodlust: true,
          arcaneIntellect: true,
          battleShout: true,
          fortitude: true,
          markOfTheWild: true,
          chaosBrand: true,
          mysticTouch: true,
          skyfury: true,
          huntersMark: true,
          bleeding: true,
          flask: '',
          food: '',
          augmentRune: false,
          potion: '',
        }}
        catalyst={{
          enabled: true,
          minTrack: 'Hero',
          maxCharges: 2,
          allowedSlots: [1, 3, 5, 10, 7],
        }}
        availableCatalystCharges={3}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onCatalystChange={onCatalystChange}
        onRunSim={vi.fn()}
      />
    );

    expect(screen.getByText(/Venomblight Manaflux/i)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/Minimum Track/i), { target: { value: 'Myth' } });
    expect(onCatalystChange).toHaveBeenCalledWith(expect.objectContaining({ minTrack: 'Myth' }));

    const catResult: OptimizationResult = {
      engine: 'simc',
      metric: 'dps',
      baselineDps: 180000,
      winning: {
        candidateId: 'c_1',
        meanDps: 194500,
        dpsDelta: 14500,
        dpsDeltaPct: 8.06,
        swaps: [
          {
            slotName: 'head',
            fromItemId: 270378,
            fromItemName: "Venomous Warmonger's Faceplate",
            fromItemLevel: 305,
            toItemId: 271456,
            toItemName: 'Tempered Horns of the Jade Warlord',
            toItemLevel: 305,
            isItemSwap: false,
            isUpgraded: false,
            isCatalyzed: true,
            catalyzedFromName: "Venomous Warmonger's Faceplate",
          },
        ],
        budget: {
          affordable: true,
          totalGoldCost: 0,
          crestsSpent: {},
          catalystChargesSpent: 1,
          catalystSteps: [
            {
              instanceId: 'eq-1',
              slotName: 'head',
              fromItemId: 270378,
              fromItemName: "Venomous Warmonger's Faceplate",
              toItemId: 271456,
              toItemName: 'Tempered Horns of the Jade Warlord',
              trackName: 'Hero',
              itemLevel: 305,
            },
          ],
        },
      },
      topCandidates: [
        {
          candidateId: 'c_1',
          meanDps: 194500,
          dpsDelta: 14500,
          dpsDeltaPct: 8.06,
          swaps: [
            {
              slotName: 'head',
              fromItemId: 270378,
              fromItemName: "Venomous Warmonger's Faceplate",
              fromItemLevel: 305,
              toItemId: 271456,
              toItemName: 'Tempered Horns of the Jade Warlord',
              toItemLevel: 305,
              isItemSwap: false,
              isUpgraded: false,
              isCatalyzed: true,
              catalyzedFromName: "Venomous Warmonger's Faceplate",
            },
          ],
          budget: {
            affordable: true,
            totalGoldCost: 0,
            crestsSpent: {},
            catalystChargesSpent: 1,
          },
        },
        {
          candidateId: 'c_2',
          meanDps: 194420,
          dpsDelta: 14420,
          dpsDeltaPct: 8.01,
          swaps: [
            {
              slotName: 'back',
              toItemId: 272230,
              toItemName: "Pledgebearer's Pall",
              toItemLevel: 305,
              upgradedFromIlvl: 295,
              isItemSwap: true,
              isUpgraded: true,
            },
          ],
          budget: {
            affordable: true,
            totalGoldCost: 90,
            crestsSpent: {},
            catalystChargesSpent: 0,
          },
        },
      ],
      totalCombinations: 8,
      rawSearchSpace: 8,
      pruned: false,
      durationMs: 900,
    };

    render(
      <SimResults
        job={null}
        result={catResult}
        history={[]}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
      />
    );

    expect(screen.getByText(/Matrix Catalyst Conversions \(1 charge\)/i)).toBeInTheDocument();
    expect(screen.getByText(/Catalyzed from Venomous Warmonger's Faceplate/i)).toBeInTheDocument();
    expect(screen.getByText('Catalyze')).toBeInTheDocument();
    expect(screen.getByText(/Top Simulated Loadouts \(2\)/i)).toBeInTheDocument();
    expect(screen.getByText(/Pledgebearer's Pall/i)).toBeInTheDocument();
    expect(screen.getByText('90g')).toBeInTheDocument();
  });
});

describe('ProfileLoader browser storage persistence', () => {
  const createStorageMock = () => {
    const backing = new Map<string, string>();
    const storageMock: Storage = {
      get length() {
        return backing.size;
      },
      clear: () => backing.clear(),
      getItem: (key: string) => backing.get(key) ?? null,
      key: (index: number) => Array.from(backing.keys())[index] ?? null,
      removeItem: (key: string) => {
        backing.delete(key);
      },
      setItem: (key: string, value: string) => {
        backing.set(key, String(value));
      },
    };
    return storageMock;
  };

  it('stores link in localStorage and cookie in sessionStorage by default, with opt-in localStorage cookie persistence', () => {
    const localMock = createStorageMock();
    const sessionMock = createStorageMock();
    vi.stubGlobal('localStorage', localMock);
    vi.stubGlobal('sessionStorage', sessionMock);
    const onFetchUser = vi.fn();

    try {
      const { unmount } = render(
        <ProfileLoader
          loading={false}
          error={null}
          userData={null}
          selectedCharId={null}
          onFetchUser={onFetchUser}
          onSelectCharacter={vi.fn()}
        />
      );

      fireEvent.change(screen.getByLabelText(/WoWthing Username or Profile URL/i), {
        target: { value: 'https://wowthing.org/user/tcarlton' },
      });
      fireEvent.click(screen.getByRole('button', { name: /Private Access/i }));
      fireEvent.change(screen.getByLabelText(/wowthing\.org Session Cookie/i), {
        target: { value: 'CfDJ8_test_cookie_value' },
      });

      // Default security behavior: cookie is saved in sessionStorage (survives refresh) and NOT written to localStorage.
      expect(window.localStorage.getItem('wowthing-simc.username')).toBe('https://wowthing.org/user/tcarlton');
      expect(window.sessionStorage.getItem('wowthing-simc.sessionCookie')).toBe('CfDJ8_test_cookie_value');
      expect(window.localStorage.getItem('wowthing-simc.sessionCookie')).toBeNull();
      unmount();

      // Simulate page refresh by re-mounting ProfileLoader.
      render(
        <ProfileLoader
          loading={false}
          error={null}
          userData={null}
          selectedCharId={null}
          onFetchUser={onFetchUser}
          onSelectCharacter={vi.fn()}
        />
      );

      expect(screen.getByLabelText(/WoWthing Username or Profile URL/i)).toHaveValue(
        'https://wowthing.org/user/tcarlton'
      );
      expect(screen.getByLabelText(/wowthing\.org Session Cookie/i)).toHaveValue(
        'CfDJ8_test_cookie_value'
      );

      fireEvent.click(screen.getByRole('button', { name: /Load Profile/i }));
      expect(onFetchUser).toHaveBeenCalledWith(
        'https://wowthing.org/user/tcarlton',
        'CfDJ8_test_cookie_value'
      );

      // Opt-in checkbox persists cookie to localStorage across browser restarts.
      fireEvent.click(screen.getByLabelText(/Also persist session cookie across browser restarts/i));
      expect(window.localStorage.getItem('wowthing-simc.sessionCookie')).toBe('CfDJ8_test_cookie_value');

      fireEvent.click(screen.getByRole('button', { name: /Clear Saved/i }));
      expect(window.localStorage.getItem('wowthing-simc.username')).toBeNull();
      expect(window.localStorage.getItem('wowthing-simc.sessionCookie')).toBeNull();
      expect(window.sessionStorage.getItem('wowthing-simc.sessionCookie')).toBeNull();
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe('Batch 3 UX & accessibility regressions', () => {
  it('shows an error alert banner when RaidbotsExport clipboard copy fails', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('denied'));
    Object.assign(navigator, { clipboard: { writeText } });

    render(<RaidbotsExport characterName="Arthas" rawSimc="warrior=&quot;Arthas&quot;\n" />);
    fireEvent.click(screen.getByRole('button', { name: /Copy \.simc for Raidbots/i }));

    await waitFor(() => {
      const alert = screen.getByRole('alert');
      expect(alert).toHaveClass('error');
      expect(alert).toHaveTextContent(/Clipboard write was blocked/i);
    });
  });

  it('lets numeric inputs edit freely and clamps on blur, and renders inline sim errors', () => {
    const onSettingsChange = vi.fn();
    render(
      <SimConfigurator
        mode="existing"
        settings={{
          fightStyle: 'Patchwerk',
          targets: 1,
          durationSec: 300,
          targetError: 0.2,
          iterations: 0,
          bloodlust: true,
          arcaneIntellect: true,
          battleShout: true,
          fortitude: true,
          markOfTheWild: true,
          chaosBrand: true,
          mysticTouch: true,
          skyfury: true,
          huntersMark: true,
          bleeding: true,
          flask: '',
          food: '',
          augmentRune: false,
          potion: '',
        }}
        simcAvailable={true}
        running={false}
        error="Too many requests"
        onModeChange={vi.fn()}
        onSettingsChange={onSettingsChange}
        onRunSim={vi.fn()}
      />
    );

    expect(screen.getByRole('alert')).toHaveTextContent('Too many requests');

    const durationInput = screen.getByLabelText(/Duration \(seconds\)/i);
    // Clearing mid-edit should NOT snap immediately to 30; blurring clamps/restores cleanly.
    fireEvent.change(durationInput, { target: { value: '' } });
    expect(durationInput).toHaveValue(null);
    fireEvent.change(durationInput, { target: { value: '10' } });
    expect(durationInput).toHaveValue(10);
    fireEvent.blur(durationInput);
    expect(onSettingsChange).toHaveBeenCalledWith(expect.objectContaining({ durationSec: 30 }));
  });

  it('clears stale RaidbotsExport copy banner when rawSimc changes (CLICK-PATH-004)', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });

    const { rerender } = render(<RaidbotsExport characterName="Arthas" rawSimc="warrior=&quot;Arthas&quot;\n" />);
    fireEvent.click(screen.getByRole('button', { name: /Copy \.simc for Raidbots/i }));
    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveTextContent(/Copied raw \.simc/i);
    });

    rerender(<RaidbotsExport characterName="Jaina" rawSimc="mage=&quot;Jaina&quot;\n" />);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });

  it('applies WoW class color classes to character names in ProfileLoader and CharacterOverview', () => {
    const dkChar: CharacterProfile = {
      id: 7,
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
      equippedItemLevel: 308,
      gold: 1000,
      warbankGold: 0,
      talentLoadoutCode: 'CsP_VALID',
      talentSource: 'battlenet',
      equippedItems: {},
      bagItems: [],
      highestItemLevel: {},
      currencies: {},
      publicMode: false,
      fetchedAt: new Date().toISOString(),
    };

    render(
      <>
        <ProfileLoader
          loading={false}
          error={null}
          userData={{ username: 'tcarlton', publicMode: false, warbankGold: 0, characters: [dkChar] }}
          selectedCharId={7}
          onFetchUser={vi.fn()}
          onSelectCharacter={vi.fn()}
        />
        <CharacterOverview
          character={dkChar}
          rules={null}
          warbandDiscounts={{}}
          excludedIds={new Set()}
          onToggleBagItem={vi.fn()}
          onSelectSpec={vi.fn()}
        />
        <SimResults
          job={{
            id: 'run-1',
            characterName: 'Andazari',
            realmSlug: 'illidan',
            region: 'us',
            specName: 'Frost',
            upgradeMode: 'gold-only',
            status: 'completed',
            stage: 'done',
            progressPct: 100,
            totalCombinations: 10,
            settingsJson: '{}',
            createdAt: 1700000000,
            updatedAt: 1700000005,
          }}
          result={null}
          history={[
            {
              id: 'run-1',
              characterName: 'Andazari',
              realmSlug: 'illidan',
              region: 'us',
              specName: 'Frost',
              upgradeMode: 'gold-only',
              status: 'completed',
              stage: 'done',
              progressPct: 100,
              totalCombinations: 10,
              settingsJson: '{}',
              createdAt: 1700000000,
              updatedAt: 1700000005,
            },
            {
              id: 'run-2',
              characterName: 'Yoi',
              realmSlug: 'thunderhorn',
              region: 'us',
              specName: 'Assassination',
              upgradeMode: 'gold-only',
              status: 'completed',
              stage: 'done',
              progressPct: 100,
              totalCombinations: 250,
              settingsJson: '{}',
              createdAt: 1700000001,
              updatedAt: 1700000006,
            },
          ]}
          characters={[dkChar]}
          onCancel={vi.fn()}
          onSelectHistory={vi.fn()}
        />
      </>
    );

    const coloredNames = screen.getAllByText('Andazari');
    expect(coloredNames).toHaveLength(4);
    for (const el of coloredNames) {
      expect(el).toHaveClass('class-6');
    }
    // Unique spec fallback colors historical runs even before that character is in the loaded roster.
    expect(screen.getByText('Yoi')).toHaveClass('class-4');
  });

  it('sorts loaded characters by Recently Updated by default, supports switching sort order, and displays update timestamps', () => {
    const nowSec = Math.floor(Date.now() / 1000);
    const makeChar = (overrides: Partial<CharacterProfile>): CharacterProfile => ({
      id: 1,
      name: 'Alpha',
      realmId: 57,
      realmName: 'Illidan',
      realmSlug: 'illidan',
      region: 'us',
      level: 90,
      classId: 4,
      className: 'Rogue',
      classSlug: 'rogue',
      raceId: 1,
      raceName: 'Human',
      raceSlug: 'human',
      faction: 0,
      activeSpecId: 259,
      specName: 'Assassination',
      specSlug: 'assassination',
      role: 'attack',
      equippedItemLevel: 300,
      gold: 1000,
      warbankGold: 0,
      talentLoadoutCode: 'CsP_VALID',
      talentSource: 'battlenet',
      equippedItems: {},
      bagItems: [],
      highestItemLevel: {},
      currencies: {},
      publicMode: false,
      fetchedAt: new Date().toISOString(),
      ...overrides,
    });

    const higherIlvlOlder = makeChar({
      id: 10,
      name: 'Zara',
      equippedItemLevel: 320,
      lastSeenAddon: nowSec - 7200, // 2h ago
      lastApiModified: nowSec - 10800,
    });
    const lowerIlvlRecent = makeChar({
      id: 11,
      name: 'Bryn',
      equippedItemLevel: 295,
      lastSeenAddon: nowSec - 300, // 5m ago
      lastApiModified: nowSec - 600,
    });
    const bankAltLowLevel = makeChar({
      id: 12,
      name: 'Bankmule',
      level: 70,
      equippedItemLevel: 120,
      lastSeenAddon: nowSec - 240, // 4m ago (newer than Bryn's 5m, should still be hidden as sub-max-level)
    });

    render(
      <>
        <ProfileLoader
          loading={false}
          error={null}
          userData={{
            username: 'tcarlton',
            publicMode: false,
            warbankGold: 0,
            lastModified: nowSec - 180,
            characters: [higherIlvlOlder, lowerIlvlRecent, bankAltLowLevel],
          }}
          selectedCharId={11}
          onFetchUser={vi.fn()}
          onSelectCharacter={vi.fn()}
        />
        <CharacterOverview
          character={lowerIlvlRecent}
          rules={null}
          warbandDiscounts={{}}
          excludedIds={new Set()}
          onToggleBagItem={vi.fn()}
          onSelectSpec={vi.fn()}
        />
      </>
    );

    // Profile summary and overview show relative update timestamps and max-level count.
    expect(screen.getByText(/max-level \(Lv 90\) characters/i)).toBeInTheDocument();
    expect(screen.getByText(/Updated 3m ago/i)).toBeInTheDocument();
    expect(screen.getByText(/WoWthing data updated 5m ago/i)).toBeInTheDocument();
    expect(screen.queryByText('Bankmule')).not.toBeInTheDocument();

    const getCardOrder = () =>
      screen
        .getAllByRole('button')
        .filter((b) => b.classList.contains('char-card'))
        .map((b) => b.textContent ?? '');

    // Default sort is Recently Updated: Bryn (5m ago) before Zara (2h ago); Bankmule excluded.
    expect(getCardOrder()).toHaveLength(2);
    expect(getCardOrder()[0]).toContain('Bryn');
    expect(getCardOrder()[1]).toContain('Zara');

    // Switch to Level & ilvl: Zara (320) before Bryn (295).
    const sortSelect = screen.getByLabelText(/Sort by/i);
    fireEvent.change(sortSelect, { target: { value: 'ilvl' } });
    expect(getCardOrder()[0]).toContain('Zara');
    expect(getCardOrder()[1]).toContain('Bryn');

    // Switch to Name (A–Z): Bryn before Zara.
    fireEvent.change(sortSelect, { target: { value: 'name' } });
    expect(getCardOrder()[0]).toContain('Bryn');
    expect(getCardOrder()[1]).toContain('Zara');
  });

  it('paginates Recent Local Simulations in both client-side fallback and server-backed modes', () => {
    const makeJob = (n: number): SimJob => ({
      id: `sim-${n}`,
      characterName: `Hero${n}`,
      realmSlug: 'illidan',
      region: 'us',
      specName: 'Assassination',
      upgradeMode: 'gold-only',
      status: 'completed',
      stage: 'done',
      progressPct: 100,
      totalCombinations: 10 + n,
      settingsJson: '{}',
      createdAt: 1700000000 + n,
      updatedAt: 1700000005 + n,
    });

    // 1. Client-side fallback when onHistoryPageChange is omitted: 12 items split into 10 + 2.
    const twelveJobs = Array.from({ length: 12 }, (_, idx) => makeJob(idx + 1));
    const { unmount } = render(
      <SimResults
        job={null}
        result={null}
        history={twelveJobs}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
      />
    );

    expect(screen.getByRole('columnheader', { name: 'Date' })).toBeInTheDocument();
    expect(document.querySelectorAll('time')).toHaveLength(10);
    expect(screen.getByText('Hero1')).toBeInTheDocument();
    expect(screen.getByText('Hero10')).toBeInTheDocument();
    expect(screen.queryByText('Hero11')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Previous' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled();

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(screen.getByText('Hero11')).toBeInTheDocument();
    expect(screen.getByText('Hero12')).toBeInTheDocument();
    expect(screen.queryByText('Hero1')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Previous' })).toBeEnabled();

    // Switching page size to 25 resets to page 1 and displays all 12 rows.
    fireEvent.change(screen.getByLabelText(/Per page/i), { target: { value: '25' } });
    expect(document.querySelectorAll('time')).toHaveLength(12);
    expect(screen.getByText('Hero1')).toBeInTheDocument();
    expect(screen.getByText('Hero12')).toBeInTheDocument();
    unmount();

    // 2. Server-backed pagination mode invokes callbacks with requested page and pageSize.
    const onPageChange = vi.fn();
    const onPageSizeChange = vi.fn();
    render(
      <SimResults
        job={null}
        result={null}
        history={twelveJobs.slice(0, 10)}
        historyPage={1}
        historyPageSize={10}
        historyTotal={35}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
        onHistoryPageChange={onPageChange}
        onHistoryPageSizeChange={onPageSizeChange}
      />
    );

    expect(screen.getByText(/Showing/i)).toHaveTextContent('Showing 1–10 of 35');
    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(onPageChange).toHaveBeenCalledWith(2);

    fireEvent.change(screen.getByLabelText(/Per page/i), { target: { value: '25' } });
    expect(onPageSizeChange).toHaveBeenCalledWith(25);
  });

  it('highlights high-water bootstrap fodder steps in the Upgrade Shopping List', () => {
    const job: SimJob = {
      id: 'boot-1',
      characterName: 'Yoi',
      realmSlug: 'thunderhorn',
      region: 'us',
      specName: 'Assassination',
      upgradeMode: 'all-currency',
      status: 'completed',
      stage: 'done',
      progressPct: 100,
      totalCombinations: 10,
      settingsJson: '{}',
      createdAt: 1700000000,
      updatedAt: 1700000010,
    };
    const result: OptimizationResult = {
      baselineDps: 170000,
      winning: {
        candidateId: 'c_1',
        meanDps: 172000,
        dpsDelta: 2000,
        dpsDeltaPct: 1.18,
        swaps: [],
        budget: {
          affordable: true,
          totalGoldCost: 70,
          crestsSpent: { '3444': 20 },
          steps: [
            {
              instanceId: 'bag-t-1',
              itemId: 279999,
              itemName: 'Fodder Champion Trinket',
              slotName: 'trinket',
              trackName: 'Champion',
              fromRank: 5,
              toRank: 6,
              fromItemLevel: 305,
              toItemLevel: 308,
              crestCurrencyId: 3444,
              crestName: 'Champion Mistcrest',
              crestCost: 20,
              goldCost: 30,
              isBootstrap: true,
            },
            {
              instanceId: 'eq-13',
              itemId: 265657,
              itemName: 'Hero Trinket',
              slotName: 'trinket1',
              trackName: 'Hero',
              fromRank: 1,
              toRank: 2,
              fromItemLevel: 305,
              toItemLevel: 308,
              crestCurrencyId: 3445,
              crestName: 'Hero Mistcrest',
              crestCost: 0,
              goldCost: 40,
            },
            {
              instanceId: 'bag-hero-waist',
              itemId: 272245,
              itemName: "Miststalker's Cinch",
              slotName: 'waist',
              trackName: 'Hero',
              fromRank: 1,
              toRank: 6,
              fromItemLevel: 305,
              toItemLevel: 321,
              crestCurrencyId: 3445,
              crestName: 'Hero Mistcrest',
              crestCost: 40,
              goldCost: 200,
              isBootstrap: true,
              isAppearance: true,
            },
          ],
          catalystChargesSpent: 1,
          catalystSteps: [
            {
              instanceId: 'bag-hero-waist',
              slotName: 'waist',
              fromItemId: 272245,
              fromItemName: "Miststalker's Cinch",
              toItemId: 271525,
              toItemName: "Enigmatic Dreamwatcher's Sigiled Cincture",
              trackName: 'Hero',
              itemLevel: 321,
              forAppearance: true,
              inBags: true,
            },
          ],
        },
      },
      topCandidates: [],
      totalCombinations: 10,
      rawSearchSpace: 10,
      pruned: false,
      durationMs: 500,
    };

    render(
      <SimResults
        job={job}
        result={result}
        history={[job]}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
      />
    );

    expect(screen.getByText('Fodder Champion Trinket')).toBeInTheDocument();
    expect(screen.getByText(/\(bag fodder\)/i)).toBeInTheDocument();
    expect(screen.getByText(/Upgrade first to unlock 308 slot discount \(not equipped\)/i)).toBeInTheDocument();
    expect(screen.getByText(/\(tier appearance\)/i)).toBeInTheDocument();
    expect(
      screen.getByText(/Upgrade in bags for tier appearance & 321 slot discount \(not equipped\)/i)
    ).toBeInTheDocument();
    expect(screen.getByText(/Tier appearance in bags \(after 4-piece\)/i)).toBeInTheDocument();
    expect(screen.getByText('0 (Gold-only)')).toBeInTheDocument();
  });

  it('warns on Demon Hunter DungeonSlice and unlocks Run when Force enable DungeonSlice is checked', () => {
    const onSettingsChange = vi.fn();
    const baseSettings = {
      engine: 'simc' as const,
      contentType: 'Raid' as const,
      fightStyle: 'DungeonSlice',
      enableDungeonSlice: false,
      targets: 1,
      durationSec: 360,
      targetError: 0.2,
      iterations: 0,
      bloodlust: true,
      arcaneIntellect: true,
      battleShout: true,
      fortitude: true,
      markOfTheWild: true,
      chaosBrand: true,
      mysticTouch: true,
      skyfury: true,
      huntersMark: true,
      bleeding: true,
      flask: '',
      food: '',
      augmentRune: false,
      potion: '',
    };

    const { rerender } = render(
      <SimConfigurator
        characterRole="spell"
        characterClassId={12}
        mode="existing"
        settings={baseSettings}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={onSettingsChange}
        onRunSim={vi.fn()}
      />
    );

    expect(screen.getByText(/disables/i)).toHaveTextContent(/Demon Hunter/i);
    expect(screen.getByRole('button', { name: /Find Best Gear Locally/i })).toBeDisabled();

    fireEvent.click(screen.getByLabelText(/Force enable DungeonSlice anyway/i));
    expect(onSettingsChange).toHaveBeenCalledWith(expect.objectContaining({ enableDungeonSlice: true }));

    rerender(
      <SimConfigurator
        characterRole="spell"
        characterClassId={12}
        mode="existing"
        settings={{ ...baseSettings, enableDungeonSlice: true }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={onSettingsChange}
        onRunSim={vi.fn()}
      />
    );
    expect(screen.getByRole('button', { name: /Find Best Gear Locally/i })).toBeEnabled();
  });

  it('shows Tier Appearance Currency Priority only in all-currency mode and defaults to Hero track', () => {
    const onTierAppearanceChange = vi.fn();
    const onCatalystChange = vi.fn();
    const baseSettings = {
      engine: 'simc' as const,
      contentType: 'Raid' as const,
      fightStyle: 'Patchwerk',
      targets: 1,
      durationSec: 300,
      targetError: 0.2,
      iterations: 0,
      bloodlust: true,
      arcaneIntellect: true,
      battleShout: true,
      fortitude: true,
      markOfTheWild: true,
      chaosBrand: true,
      mysticTouch: true,
      skyfury: true,
      huntersMark: true,
      bleeding: true,
      flask: '',
      food: '',
      augmentRune: false,
      potion: '',
    };

    const { rerender } = render(
      <SimConfigurator
        characterRole="spell"
        characterClassId={12}
        mode="existing"
        settings={baseSettings}
        tierAppearance={{ enabled: false, tracks: ['Hero'] }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onTierAppearanceChange={onTierAppearanceChange}
        onRunSim={vi.fn()}
      />
    );

    expect(
      screen.queryByLabelText(/Tier appearances first/i)
    ).not.toBeInTheDocument();

    rerender(
      <SimConfigurator
        characterRole="spell"
        characterClassId={12}
        mode="all-currency"
        settings={baseSettings}
        tierAppearance={{ enabled: false, tracks: ['Hero'] }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onTierAppearanceChange={onTierAppearanceChange}
        onRunSim={vi.fn()}
      />
    );

    const toggle = screen.getByLabelText(/Tier appearances first/i);
    fireEvent.click(toggle);
    expect(onTierAppearanceChange).toHaveBeenCalledWith({ enabled: true, tracks: ['Hero'] });

    rerender(
      <SimConfigurator
        characterRole="spell"
        characterClassId={12}
        mode="all-currency"
        settings={baseSettings}
        catalyst={{ enabled: false, minTrack: 'Hero', maxCharges: 0, allowedSlots: [1, 3, 5, 10, 7] }}
        availableCatalystCharges={3}
        tierAppearance={{ enabled: true, tracks: ['Hero'], catalyzeForAppearances: false }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onCatalystChange={onCatalystChange}
        onTierAppearanceChange={onTierAppearanceChange}
        onRunSim={vi.fn()}
      />
    );

    const heroCheckbox = screen.getByLabelText('Hero') as HTMLInputElement;
    const championCheckbox = screen.getByLabelText('Champion') as HTMLInputElement;
    expect(heroCheckbox.checked).toBe(true);
    expect(heroCheckbox.disabled).toBe(true); // Cannot uncheck last remaining track.
    expect(championCheckbox.checked).toBe(false);

    fireEvent.click(championCheckbox);
    expect(onTierAppearanceChange).toHaveBeenCalledWith({
      enabled: true,
      tracks: ['Champion', 'Hero'],
      catalyzeForAppearances: false,
    });

    const catAppearanceToggle = screen.getByLabelText(
      /Catalyze leftover charges for missing appearances/i
    );
    fireEvent.click(catAppearanceToggle);
    expect(onTierAppearanceChange).toHaveBeenCalledWith({
      enabled: true,
      tracks: ['Hero'],
      catalyzeForAppearances: true,
    });
    expect(onCatalystChange).toHaveBeenCalledWith(
      expect.objectContaining({ enabled: true, maxCharges: 3 })
    );
  });

  it('renders unified Crest Spending Strategy presets, hold-until-9/9 auto-strict toggle, and proactive fodder badges', () => {
    const onTierAppearanceChange = vi.fn();
    const onBagFodderChange = vi.fn();
    const onCatalystChange = vi.fn();
    const baseSettings = {
      engine: 'simc' as const,
      contentType: 'Raid' as const,
      fightStyle: 'Patchwerk',
      targets: 1,
      durationSec: 300,
      targetError: 0.2,
      iterations: 0,
      bloodlust: true,
      arcaneIntellect: true,
      battleShout: true,
      fortitude: true,
      markOfTheWild: true,
      chaosBrand: true,
      mysticTouch: true,
      skyfury: true,
      huntersMark: true,
      bleeding: true,
      flask: '',
      food: '',
      augmentRune: false,
      potion: '',
    };

    // Hidden outside all-currency mode.
    const { rerender } = render(
      <SimConfigurator
        characterRole="dps"
        characterClassId={1}
        mode="gold-only"
        settings={baseSettings}
        tierAppearance={{ enabled: false, tracks: ['Hero'] }}
        bagFodder={{ mode: 'off', proactiveLeftovers: false }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onTierAppearanceChange={onTierAppearanceChange}
        onBagFodderChange={onBagFodderChange}
        onRunSim={vi.fn()}
      />
    );
    expect(screen.queryByLabelText(/Bag Fodder Priority/i)).not.toBeInTheDocument();

    // Shown in all-currency mode: clicking "Hero Appearances + Fodder First" preset configures everything in 1 click!
    rerender(
      <SimConfigurator
        characterRole="dps"
        characterClassId={1}
        mode="all-currency"
        settings={baseSettings}
        catalyst={{ enabled: false, minTrack: 'Hero', maxCharges: 0, allowedSlots: [1, 3, 5, 10, 7] }}
        availableCatalystCharges={4}
        tierAppearance={{ enabled: false, tracks: ['Hero'] }}
        bagFodder={{ mode: 'off', proactiveLeftovers: false }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onCatalystChange={onCatalystChange}
        onTierAppearanceChange={onTierAppearanceChange}
        onBagFodderChange={onBagFodderChange}
        onRunSim={vi.fn()}
      />
    );
    fireEvent.click(screen.getByRole('button', { name: 'Hero Appearances + Fodder First' }));
    expect(onTierAppearanceChange).toHaveBeenCalledWith({
      enabled: true,
      tracks: ['Hero'],
      catalyzeForAppearances: true,
    });
    expect(onBagFodderChange).toHaveBeenCalledWith({
      mode: 'strict',
      proactiveLeftovers: false,
      holdFullPriceUntilAll9: true,
    });
    expect(onCatalystChange).toHaveBeenCalledWith(
      expect.objectContaining({ enabled: true, maxCharges: 4 })
    );

    // Even when Bag Fodder is "off", checking "Hold full-price upgrades until all 9/9 can finish"
    // under Tier Appearances is visible and automatically enables strict mode!
    onBagFodderChange.mockClear();
    rerender(
      <SimConfigurator
        characterRole="dps"
        characterClassId={1}
        mode="all-currency"
        settings={baseSettings}
        tierAppearance={{ enabled: true, tracks: ['Hero'] }}
        bagFodder={{ mode: 'off', proactiveLeftovers: false, holdFullPriceUntilAll9: false }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onTierAppearanceChange={onTierAppearanceChange}
        onBagFodderChange={onBagFodderChange}
        onRunSim={vi.fn()}
      />
    );
    const holdAll9Cb = screen.getByLabelText(
      /Hold full-price upgrades \(without bag fodder\) until all 9\/9 can finish/i
    );
    fireEvent.click(holdAll9Cb);
    expect(onBagFodderChange).toHaveBeenCalledWith({
      mode: 'strict',
      proactiveLeftovers: false,
      holdFullPriceUntilAll9: true,
    });

    // Switching Bag Fodder Priority to strict keeps Tier Appearance enabled and exposes proactive leftovers checkbox.
    onBagFodderChange.mockClear();
    onTierAppearanceChange.mockClear();
    rerender(
      <SimConfigurator
        characterRole="dps"
        characterClassId={1}
        mode="all-currency"
        settings={baseSettings}
        tierAppearance={{ enabled: true, tracks: ['Hero'] }}
        bagFodder={{ mode: 'strict', proactiveLeftovers: false, holdFullPriceUntilAll9: false }}
        simcAvailable={true}
        running={false}
        onModeChange={vi.fn()}
        onSettingsChange={vi.fn()}
        onTierAppearanceChange={onTierAppearanceChange}
        onBagFodderChange={onBagFodderChange}
        onRunSim={vi.fn()}
      />
    );
    const select = screen.getByLabelText(/Bag Fodder Priority/i);
    fireEvent.change(select, { target: { value: 'prefer-savings' } });
    expect(onBagFodderChange).toHaveBeenCalledWith({
      mode: 'prefer-savings',
      proactiveLeftovers: false,
      holdFullPriceUntilAll9: false,
    });
    expect(onTierAppearanceChange).not.toHaveBeenCalled();

    const proactiveCb = screen.getByLabelText(/Also spend leftover lower-tier crests on bag fodder/i);
    fireEvent.click(proactiveCb);
    expect(onBagFodderChange).toHaveBeenCalledWith({
      mode: 'strict',
      proactiveLeftovers: true,
      holdFullPriceUntilAll9: false,
    });

    // SimResults renders proactive fodder label and crest-savings note.
    const job: SimJob = {
      id: 'fodder-1',
      characterName: 'Andazari',
      realmSlug: 'illidan',
      region: 'us',
      specName: 'Unholy',
      upgradeMode: 'all-currency',
      status: 'completed',
      stage: 'done',
      progressPct: 100,
      totalCombinations: 5,
      settingsJson: '{}',
      createdAt: 1700000000,
      updatedAt: 1700000005,
    };
    const result: OptimizationResult = {
      baselineDps: 150000,
      winning: {
        candidateId: 'c_1',
        meanDps: 152500,
        dpsDelta: 2500,
        dpsDeltaPct: 1.67,
        swaps: [],
        budget: {
          affordable: true,
          totalGoldCost: 100,
          crestsSpent: { '3444': 10 },
          fodderCrestsSaved: 10,
          steps: [
            {
              instanceId: 'bag-waist-5',
              itemId: 279006,
              itemName: 'Champion Fodder Belt',
              slotName: 'waist',
              trackName: 'Champion',
              fromRank: 5,
              toRank: 6,
              fromItemLevel: 305,
              toItemLevel: 308,
              crestCurrencyId: 3444,
              crestName: 'Champion Mistcrest',
              crestCost: 10,
              goldCost: 50,
              isBootstrap: true,
              isProactiveFodder: true,
            },
          ],
        },
      },
      topCandidates: [],
      bagCleanup: [
        {
          instanceId: 'bag-dup-1',
          itemId: 251785,
          itemName: "Void-Reaper's Libram",
          slotName: 'trinket',
          itemLevel: 295,
          trackName: 'Champion',
          category: 'duplicate',
          reason: "Duplicate of Void-Reaper's Libram (you already have a 321 ilvl copy).",
        },
      ],
      bagCleanupCrossCheckedSpecs: ['Mistweaver', 'Windwalker'],
      totalCombinations: 5,
      rawSearchSpace: 5,
      pruned: false,
      durationMs: 1200,
    };

    render(
      <SimResults
        job={job}
        result={result}
        history={[job]}
        onCancel={vi.fn()}
        onSelectHistory={vi.fn()}
      />
    );
    expect(screen.getByText(/higher-tier crests via bag\/2H fodder/i)).toHaveTextContent(
      'Saved 10 higher-tier crests via bag/2H fodder.'
    );
    expect(screen.getByText('(proactive fodder)')).toBeInTheDocument();
    expect(
      screen.getByText(/Upgrade in bags to raise slot discount to 308 for future drops \(not equipped\)/i)
    ).toBeInTheDocument();
    expect(screen.getByText(/Bag Cleanup — Safe to Vendor \/ Disenchant \(1 item\)/i)).toBeInTheDocument();
    expect(screen.getByText(/Mistweaver, Windwalker/i)).toBeInTheDocument();
    expect(screen.getByText('Lower Duplicate')).toBeInTheDocument();
    expect(
      screen.getByText(/Duplicate of Void-Reaper's Libram \(you already have a 321 ilvl copy\)/i)
    ).toBeInTheDocument();
  });
});



