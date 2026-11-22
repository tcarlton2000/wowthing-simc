import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { CharacterOverview } from '../components/CharacterOverview';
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

