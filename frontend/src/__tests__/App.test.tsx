import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { RaidbotsExport } from '../components/RaidbotsExport';
import { SimConfigurator } from '../components/SimConfigurator';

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
      expect.objectContaining({ fightStyle: 'DungeonSlice' })
    );

    fireEvent.click(screen.getByRole('button', { name: /Find Best Gear Locally/i }));
    expect(onRunSim).toHaveBeenCalledTimes(1);
  });
});

