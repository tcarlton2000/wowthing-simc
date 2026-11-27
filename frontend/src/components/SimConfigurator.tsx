import { useEffect, useState } from 'react';
import type { CatalystMinTrack, CatalystOptions, SimSettings, UpgradeMode } from '../types/api';

interface ClampedNumberInputProps {
  id: string;
  min: number;
  max: number;
  step?: number;
  disabled?: boolean;
  value: number;
  fallback: number;
  integer?: boolean;
  onCommit: (next: number) => void;
}

function ClampedNumberInput({
  id,
  min,
  max,
  step,
  disabled,
  value,
  fallback,
  integer = true,
  onCommit,
}: ClampedNumberInputProps) {
  const [draft, setDraft] = useState<string>(String(value));

  useEffect(() => {
    setDraft(String(value));
  }, [value]);

  const clamp = (raw: string): number => {
    const parsed = Number(raw);
    if (!raw.trim() || !Number.isFinite(parsed)) {
      return fallback;
    }
    const normalized = integer ? Math.round(parsed) : parsed;
    return Math.max(min, Math.min(max, normalized));
  };

  return (
    <input
      id={id}
      type="number"
      min={min}
      max={max}
      step={step}
      disabled={disabled}
      value={draft}
      onChange={(e) => {
        const nextRaw = e.target.value;
        setDraft(nextRaw);
        const parsed = Number(nextRaw);
        if (nextRaw.trim() !== '' && Number.isFinite(parsed) && parsed >= min && parsed <= max) {
          onCommit(integer ? Math.round(parsed) : parsed);
        }
      }}
      onBlur={() => {
        const clamped = clamp(draft);
        setDraft(String(clamped));
        if (clamped !== value) {
          onCommit(clamped);
        }
      }}
    />
  );
}

interface SimConfiguratorProps {
  characterRole?: string;
  mode: UpgradeMode;
  settings: SimSettings;
  catalyst?: CatalystOptions;
  availableCatalystCharges?: number;
  simcAvailable: boolean;
  qeAvailable?: boolean;
  running: boolean;
  error?: string | null;
  onModeChange: (mode: UpgradeMode) => void;
  onSettingsChange: (next: SimSettings) => void;
  onCatalystChange?: (next: CatalystOptions) => void;
  onRunSim: () => void;
}

const DEFAULT_CATALYST: CatalystOptions = {
  enabled: false,
  minTrack: 'Hero',
  maxCharges: 0,
  allowedSlots: [1, 3, 5, 10, 7],
};

const CATALYST_SLOTS: Array<{ slot: number; label: string }> = [
  { slot: 1, label: 'Head' },
  { slot: 3, label: 'Shoulders' },
  { slot: 5, label: 'Chest' },
  { slot: 10, label: 'Hands' },
  { slot: 7, label: 'Legs' },
];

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
  catalyst = DEFAULT_CATALYST,
  availableCatalystCharges = 0,
  simcAvailable,
  qeAvailable = false,
  running,
  error = null,
  onModeChange,
  onSettingsChange,
  onCatalystChange,
  onRunSim,
}: SimConfiguratorProps) {
  const update = <K extends keyof SimSettings>(key: K, value: SimSettings[K]) => {
    onSettingsChange({ ...settings, [key]: value });
  };
  const updateCatalyst = (patch: Partial<CatalystOptions>) => {
    if (!onCatalystChange) return;
    onCatalystChange({ ...catalyst, ...patch });
  };
  const toggleCatalystSlot = (slot: number) => {
    if (!onCatalystChange) return;
    const current = catalyst.allowedSlots.length > 0 ? catalyst.allowedSlots : [1, 3, 5, 10, 7];
    const exists = current.includes(slot);
    const next = exists ? current.filter((s) => s !== slot) : [...current, slot];
    if (next.length === 0) return; // Keep at least one slot selected.
    onCatalystChange({ ...catalyst, allowedSlots: next });
  };
  const effectiveMaxCharges =
    catalyst.maxCharges > 0 ? catalyst.maxCharges : availableCatalystCharges;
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

      {onCatalystChange && (
        <div style={{ marginTop: 14 }}>
          <h3>Matrix Catalyst (Tier Set Conversion)</h3>
          <label className="checkbox-label" style={{ marginBottom: 8 }}>
            <input
              type="checkbox"
              checked={catalyst.enabled}
              onChange={(e) => {
                const enabled = e.target.checked;
                updateCatalyst({
                  enabled,
                  maxCharges:
                    enabled && catalyst.maxCharges <= 0
                      ? Math.max(1, availableCatalystCharges)
                      : catalyst.maxCharges,
                });
              }}
            />
            <span>
              Use Matrix Catalyst charges to create tier set pieces{' '}
              <span className="small-muted">
                (Available: <strong>{availableCatalystCharges}</strong> Venomblight Manaflux)
              </span>
            </span>
          </label>
          <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
            Works independently of Upgrade Mode — e.g. pick <strong>Existing Item Level</strong> or{' '}
            <strong>Upgrade with Gold Only</strong> to spend 0 crests while catalyzing eligible gear
            (Midnight S2 preserves original secondary stats &amp; sockets).
          </p>

          {catalyst.enabled && (
            <div style={{ marginBottom: 10 }}>
              <div className="grid-3">
                <div className="field">
                  <label htmlFor="catalyst-min-track">Minimum Track</label>
                  <select
                    id="catalyst-min-track"
                    value={catalyst.minTrack}
                    onChange={(e) =>
                      updateCatalyst({ minTrack: e.target.value as CatalystMinTrack })
                    }
                  >
                    <option value="Hero">Hero or higher (Recommended)</option>
                    <option value="Myth">Myth only</option>
                    <option value="Champion">Champion or higher</option>
                    <option value="Veteran">Veteran or higher</option>
                  </select>
                </div>

                <div className="field">
                  <label htmlFor="catalyst-max-charges">Max Charges to Spend</label>
                  <ClampedNumberInput
                    id="catalyst-max-charges"
                    min={1}
                    max={8}
                    value={effectiveMaxCharges || 1}
                    fallback={Math.max(1, availableCatalystCharges)}
                    onCommit={(next) => updateCatalyst({ maxCharges: next })}
                  />
                  {effectiveMaxCharges > availableCatalystCharges && (
                    <span className="small-muted">
                      What-if mode: exceeds your current {availableCatalystCharges} charge
                      {availableCatalystCharges === 1 ? '' : 's'}.
                    </span>
                  )}
                </div>

                <fieldset className="field" style={{ border: 0, padding: 0, margin: 0 }}>
                  <legend style={{ fontSize: '0.85rem', color: 'var(--muted)', padding: 0 }}>
                    Eligible Tier Slots
                  </legend>
                  <div className="checkbox-grid" style={{ marginTop: 4 }}>
                    {CATALYST_SLOTS.map(({ slot, label }) => {
                      const activeSlots =
                        catalyst.allowedSlots.length > 0
                          ? catalyst.allowedSlots
                          : [1, 3, 5, 10, 7];
                      return (
                        <label key={slot} className="checkbox-label">
                          <input
                            type="checkbox"
                            checked={activeSlots.includes(slot)}
                            onChange={() => toggleCatalystSlot(slot)}
                          />
                          {label}
                        </label>
                      );
                    })}
                  </div>
                </fieldset>
              </div>
            </div>
          )}
        </div>
      )}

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
              <ClampedNumberInput
                id="sim-targets"
                min={1}
                max={20}
                disabled={isDungeonSlice}
                value={isDungeonSlice ? 1 : settings.targets}
                fallback={1}
                onCommit={(next) => update('targets', next)}
              />
            </div>

            <div className="field">
              <label htmlFor="sim-duration">Duration (seconds)</label>
              <ClampedNumberInput
                id="sim-duration"
                min={30}
                max={1200}
                step={30}
                value={settings.durationSec}
                fallback={isDungeonSlice ? 360 : 300}
                onCommit={(next) => update('durationSec', next)}
              />
            </div>

            <div className="field">
              <label htmlFor="sim-target-error">Target Error (%)</label>
              <ClampedNumberInput
                id="sim-target-error"
                min={0.05}
                max={1.0}
                step={0.05}
                integer={false}
                value={settings.targetError}
                fallback={0.2}
                onCommit={(next) => update('targetError', next)}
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

      {error && (
        <div className="banner error" role="alert">
          {error}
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

