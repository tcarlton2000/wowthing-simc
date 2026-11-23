import type { SimSettings, UpgradeMode } from '../types/api';

interface SimConfiguratorProps {
  characterRole?: string;
  mode: UpgradeMode;
  settings: SimSettings;
  simcAvailable: boolean;
  qeAvailable?: boolean;
  running: boolean;
  onModeChange: (mode: UpgradeMode) => void;
  onSettingsChange: (next: SimSettings) => void;
  onRunSim: () => void;
}

const FIGHT_STYLES = [
  { value: 'Patchwerk', label: 'Patchwerk (Single-Target / Pure DPS)' },
  { value: 'DungeonSlice', label: 'DungeonSlice (Mythic+ Mix)' },
  { value: 'HecticAddCleave', label: 'HecticAddCleave (Heavy AoE / Movement)' },
  { value: 'CleaveAdd', label: 'CleaveAdd (Sustained Cleave)' },
  { value: 'LightMovement', label: 'LightMovement' },
  { value: 'HeavyMovement', label: 'HeavyMovement' },
];

export function SimConfigurator({
  characterRole,
  mode,
  settings,
  simcAvailable,
  qeAvailable = false,
  running,
  onModeChange,
  onSettingsChange,
  onRunSim,
}: SimConfiguratorProps) {
  const update = <K extends keyof SimSettings>(key: K, value: SimSettings[K]) => {
    onSettingsChange({ ...settings, [key]: value });
  };
  const isHealer = characterRole === 'heal';
  const activeEngine = isHealer && settings.engine === 'qe-live' ? 'qe-live' : 'simc';
  const isQE = activeEngine === 'qe-live';
  const handleFightStyleChange = (nextStyle: string) => {
    const next: SimSettings = { ...settings, fightStyle: nextStyle };
    if (nextStyle === 'DungeonSlice') {
      // Match Raidbots DungeonSlice defaults: 6-minute route and desired_targets=1.
      next.durationSec = 360;
      next.targets = 1;
    } else if (settings.fightStyle === 'DungeonSlice' && settings.durationSec === 360) {
      next.durationSec = 300;
    }
    onSettingsChange(next);
  };
  const isDungeonSlice = settings.fightStyle === 'DungeonSlice';
  const unsupportedTankDungeonSlice =
    !isQE && characterRole === 'tank' && isDungeonSlice;
  const engineReady = isQE ? qeAvailable : simcAvailable;

  return (
    <section className="card" aria-label="Local SimulationCraft Optimizer">
      <h2>Option B: Run Local SimulationCraft Optimization</h2>

      <h3>Upgrade Mode</h3>
      <div className="mode-cards" role="radiogroup" aria-label="Gear upgrade mode">
        <label className={`mode-card ${mode === 'existing' ? 'active' : ''}`}>
          <input
            type="radio"
            name="upgrade-mode"
            value="existing"
            checked={mode === 'existing'}
            onChange={() => onModeChange('existing')}
          />
          <strong>Existing Item Level</strong>
          <span>Optimize equipped + bag gear strictly at current item levels with zero upgrades.</span>
        </label>

        <label className={`mode-card ${mode === 'gold-only' ? 'active' : ''}`}>
          <input
            type="radio"
            name="upgrade-mode"
            value="gold-only"
            checked={mode === 'gold-only'}
            onChange={() => onModeChange('gold-only')}
          />
          <strong>Upgrade with Gold Only</strong>
          <span>Apply 0-crest upgrades up to each slot&apos;s unlocked high-water ilvl within your gold balance.</span>
        </label>

        <label className={`mode-card ${mode === 'all-currency' ? 'active' : ''}`}>
          <input
            type="radio"
            name="upgrade-mode"
            value="all-currency"
            checked={mode === 'all-currency'}
            onChange={() => onModeChange('all-currency')}
          />
          <strong>Upgrade Using All Currency</strong>
          <span>Shared multi-slot crest + gold budget with crest up-conversion &amp; 50% Warband discounts.</span>
        </label>
      </div>

      {isHealer && (
        <>
          <h3>Healing vs Damage Engine</h3>
          <div className="mode-cards" role="radiogroup" aria-label="Optimization engine">
            <label className={`mode-card ${isQE ? 'active' : ''}`}>
              <input
                type="radio"
                name="sim-engine"
                value="qe-live"
                checked={isQE}
                onChange={() => update('engine', 'qe-live')}
              />
              <strong>Healing (QE Live Engine)</strong>
              <span>
                Analytical HPS, mana, trinket, tier set &amp; embellishment scoring powered by
                Questionably Epic Live.
              </span>
            </label>

            <label className={`mode-card ${!isQE ? 'active' : ''}`}>
              <input
                type="radio"
                name="sim-engine"
                value="simc"
                checked={!isQE}
                onChange={() => update('engine', 'simc')}
              />
              <strong>Damage Only (SimulationCraft)</strong>
              <span>Run standard SimulationCraft DPS optimization instead of healing.</span>
            </label>
          </div>
        </>
      )}

      {isQE ? (
        <>
          <h3>QE Live Healing Settings</h3>
          <p className="small-muted" style={{ marginTop: 0, marginBottom: 10 }}>
            Evaluates every legal gear &amp; upgrade loadout using Questionably Epic Live&apos;s
            Retail Top Gear engine (including Raid/Dungeon CastModels, Hero Talents, tier sets, and
            trinket formulas).
          </p>
          <div className="grid-3">
            <div className="field">
              <label htmlFor="qe-content-type">Content Type</label>
              <select
                id="qe-content-type"
                value={settings.contentType || 'Raid'}
                onChange={(e) => update('contentType', e.target.value as 'Raid' | 'Dungeon')}
              >
                <option value="Raid">Raid</option>
                <option value="Dungeon">Dungeon (Mythic+)</option>
              </select>
            </div>
          </div>
        </>
      ) : (
        <>
          <h3>Encounter &amp; Precision Settings</h3>
          <p className="small-muted" style={{ marginTop: 0, marginBottom: 10 }}>
            Defaults match Raidbots (Optimal Raid Buffs, 360s / 1-target script for DungeonSlice,
            300s for Patchwerk, 0.2% target error).
          </p>
          <div className="grid-3">
            <div className="field">
              <label htmlFor="sim-fight-style">Fight Style</label>
              <select
                id="sim-fight-style"
                value={settings.fightStyle}
                onChange={(e) => handleFightStyleChange(e.target.value)}
              >
                {FIGHT_STYLES.map((fs) => (
                  <option key={fs.value} value={fs.value}>
                    {fs.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="field">
              <label htmlFor="sim-targets">
                Targets{isDungeonSlice ? ' (fixed by DungeonSlice)' : ''}
              </label>
              <input
                id="sim-targets"
                type="number"
                min={1}
                max={20}
                disabled={isDungeonSlice}
                value={isDungeonSlice ? 1 : settings.targets}
                onChange={(e) => update('targets', Math.max(1, Number(e.target.value) || 1))}
              />
            </div>

            <div className="field">
              <label htmlFor="sim-duration">Duration (seconds)</label>
              <input
                id="sim-duration"
                type="number"
                min={30}
                max={1200}
                step={30}
                value={settings.durationSec}
                onChange={(e) =>
                  update('durationSec', Math.max(30, Number(e.target.value) || (isDungeonSlice ? 360 : 300)))
                }
              />
            </div>

            <div className="field">
              <label htmlFor="sim-target-error">Target Error (%)</label>
              <input
                id="sim-target-error"
                type="number"
                min={0.05}
                max={1.0}
                step={0.05}
                value={settings.targetError}
                onChange={(e) => update('targetError', Number(e.target.value) || 0.2)}
              />
            </div>

            <div className="field">
              <label htmlFor="sim-flask">Flask (optional SimC token)</label>
              <input
                id="sim-flask"
                type="text"
                placeholder="e.g. tempered_mastery"
                value={settings.flask}
                onChange={(e) => update('flask', e.target.value)}
              />
            </div>

            <div className="field">
              <label htmlFor="sim-food">Food (optional SimC token)</label>
              <input
                id="sim-food"
                type="text"
                placeholder="e.g. feast_of_the_midnight_masquerade"
                value={settings.food}
                onChange={(e) => update('food', e.target.value)}
              />
            </div>
          </div>

          <h3>Raid Buffs &amp; Consumables</h3>
          <div className="checkbox-grid">
            {(
              [
                ['bloodlust', 'Bloodlust / Heroism'],
                ['arcaneIntellect', 'Arcane Intellect'],
                ['battleShout', 'Battle Shout'],
                ['fortitude', 'Power Word: Fortitude'],
                ['markOfTheWild', 'Mark of the Wild'],
                ['chaosBrand', 'Chaos Brand'],
                ['mysticTouch', 'Mystic Touch'],
                ['skyfury', 'Skyfury'],
                ['huntersMark', "Hunter's Mark"],
                ['bleeding', 'Bleeding'],
                ['augmentRune', 'Augment Rune'],
              ] as const
            ).map(([key, label]) => (
              <label key={key} className="checkbox-label">
                <input
                  type="checkbox"
                  checked={settings[key]}
                  onChange={(e) => update(key, e.target.checked)}
                />
                {label}
              </label>
            ))}
          </div>
        </>
      )}

      {unsupportedTankDungeonSlice && (
        <div className="banner warn" role="status">
          SimulationCraft does not support <strong>DungeonSlice</strong> for Tank specs (results are
          inaccurate and can crash <code>simc</code>).{' '}
          <button
            type="button"
            style={{ marginLeft: 8, padding: '4px 10px' }}
            onClick={() => handleFightStyleChange('HecticAddCleave')}
          >
            Switch to HecticAddCleave (M+ AoE)
          </button>{' '}
          <button
            type="button"
            style={{ marginLeft: 4, padding: '4px 10px' }}
            onClick={() => handleFightStyleChange('Patchwerk')}
          >
            Switch to Patchwerk
          </button>
        </div>
      )}

      {isQE && !qeAvailable && (
        <div className="banner warn" role="status">
          Local QE Live healing engine is unavailable on the backend. Run{' '}
          <code>docker compose up --build</code> to bundle QE Live automatically.
        </div>
      )}

      {!isQE && !simcAvailable && (
        <div className="banner warn" role="status">
          Local SimulationCraft binary is unavailable on the backend. Run via{' '}
          <code>docker compose up --build</code> to bundle <code>simc</code> automatically.
        </div>
      )}

      <div className="actions-bar" style={{ marginTop: 14 }}>
        <button
          type="button"
          className="primary"
          disabled={running || !engineReady || unsupportedTankDungeonSlice}
          onClick={onRunSim}
        >
          {running
            ? 'Simulation Running…'
            : isQE
            ? 'Find Best Healing Gear (QE Live)'
            : 'Find Best Gear Locally'}
        </button>
      </div>
    </section>
  );
}

