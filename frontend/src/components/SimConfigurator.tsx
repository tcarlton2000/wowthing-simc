import { useEffect, useState } from 'react';
import type {
  BagFodderMode,
  BagFodderOptions,
  CatalystMinTrack,
  CatalystOptions,
  SimSettings,
  TierAppearanceOptions,
  UpgradeMode,
  UpgradeTrackName,
} from '../types/api';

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
  const [clampNote, setClampNote] = useState<string | null>(null);

  useEffect(() => {
    setDraft(String(value));
  }, [value]);

  const clamp = (raw: string): { clamped: number; adjusted: boolean } => {
    const parsed = Number(raw);
    if (!raw.trim() || !Number.isFinite(parsed)) {
      return { clamped: fallback, adjusted: raw.trim() !== '' };
    }
    const normalized = integer ? Math.round(parsed) : parsed;
    const clamped = Math.max(min, Math.min(max, normalized));
    return { clamped, adjusted: clamped !== normalized };
  };

  return (
    <>
      <input
        id={id}
        type="number"
        inputMode={integer ? 'numeric' : 'decimal'}
        min={min}
        max={max}
        step={step}
        disabled={disabled}
        value={draft}
        aria-describedby={clampNote ? `${id}-clamp-note` : undefined}
        onChange={(e) => {
          const nextRaw = e.target.value;
          setDraft(nextRaw);
          setClampNote(null);
          const parsed = Number(nextRaw);
          if (nextRaw.trim() !== '' && Number.isFinite(parsed) && parsed >= min && parsed <= max) {
            onCommit(integer ? Math.round(parsed) : parsed);
          }
        }}
        onBlur={() => {
          const { clamped, adjusted } = clamp(draft);
          setDraft(String(clamped));
          setClampNote(adjusted ? `Adjusted to valid range (${min}–${max}).` : null);
          if (clamped !== value) {
            onCommit(clamped);
          }
        }}
      />
      {clampNote && (
        <span id={`${id}-clamp-note`} className="small-muted" role="status">
          {clampNote}
        </span>
      )}
    </>
  );
}

interface SimConfiguratorProps {
  characterRole?: string;
  characterClassId?: number;
  mode: UpgradeMode;
  settings: SimSettings;
  catalyst?: CatalystOptions;
  tierAppearance?: TierAppearanceOptions;
  bagFodder?: BagFodderOptions;
  availableCatalystCharges?: number;
  simcAvailable: boolean;
  qeAvailable?: boolean;
  running: boolean;
  submitting?: boolean;
  disabled?: boolean;
  error?: string | null;
  onModeChange: (mode: UpgradeMode) => void;
  onSettingsChange: (next: SimSettings) => void;
  onCatalystChange?: (next: CatalystOptions) => void;
  onTierAppearanceChange?: (next: TierAppearanceOptions) => void;
  onBagFodderChange?: (next: BagFodderOptions) => void;
  onRunSim: () => void;
}

const DEFAULT_CATALYST: CatalystOptions = {
  enabled: false,
  minTrack: 'Hero',
  maxCharges: 0,
  allowedSlots: [1, 3, 5, 10, 7],
};

const DEFAULT_TIER_APPEARANCE: TierAppearanceOptions = {
  enabled: false,
  tracks: ['Hero'],
  catalyzeForAppearances: false,
};

const DEFAULT_BAG_FODDER: BagFodderOptions = {
  mode: 'off',
  proactiveLeftovers: false,
  holdFullPriceUntilAll9: false,
};

const UPGRADE_TRACK_OPTIONS: UpgradeTrackName[] = [
  'Adventurer',
  'Veteran',
  'Champion',
  'Hero',
  'Myth',
];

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
  characterClassId,
  mode,
  settings,
  catalyst = DEFAULT_CATALYST,
  tierAppearance = DEFAULT_TIER_APPEARANCE,
  bagFodder = DEFAULT_BAG_FODDER,
  availableCatalystCharges = 0,
  simcAvailable,
  qeAvailable = false,
  running,
  submitting = false,
  disabled = false,
  error = null,
  onModeChange,
  onSettingsChange,
  onCatalystChange,
  onTierAppearanceChange,
  onBagFodderChange,
  onRunSim,
}: SimConfiguratorProps) {
  const update = <K extends keyof SimSettings>(key: K, value: SimSettings[K]) => {
    onSettingsChange({ ...settings, [key]: value });
  };
  const updateCatalyst = (patch: Partial<CatalystOptions>) => {
    if (!onCatalystChange) return;
    onCatalystChange({ ...catalyst, ...patch });
  };
  const activeTierAppearanceTracks: UpgradeTrackName[] =
    tierAppearance.tracks.length > 0 ? tierAppearance.tracks : ['Hero'];
  const updateTierAppearance = (patch: Partial<TierAppearanceOptions>) => {
    if (!onTierAppearanceChange) return;
    onTierAppearanceChange({ ...tierAppearance, ...patch });
  };
  const updateBagFodder = (patch: Partial<BagFodderOptions>) => {
    if (!onBagFodderChange) return;
    const nextMode: BagFodderMode = patch.mode ?? bagFodder.mode;
    onBagFodderChange({
      mode: nextMode,
      proactiveLeftovers:
        nextMode === 'off'
          ? false
          : nextMode === 'proactive'
            ? true
            : patch.proactiveLeftovers ?? Boolean(bagFodder.proactiveLeftovers),
      holdFullPriceUntilAll9:
        nextMode === 'strict'
          ? patch.holdFullPriceUntilAll9 ?? Boolean(bagFodder.holdFullPriceUntilAll9)
          : false,
    });
  };
  const enableCatalystIfNeeded = () => {
    if (onCatalystChange && !catalyst.enabled) {
      updateCatalyst({
        enabled: true,
        maxCharges:
          catalyst.maxCharges > 0
            ? catalyst.maxCharges
            : Math.max(1, availableCatalystCharges),
      });
    }
  };
  const applyStrategyPreset = (preset: 'dps' | 'appearances' | 'appearances-fodder' | 'save-crests') => {
    if (preset === 'dps') {
      onTierAppearanceChange?.({
        enabled: false,
        tracks: activeTierAppearanceTracks,
        catalyzeForAppearances: false,
      });
      onBagFodderChange?.({
        mode: 'off',
        proactiveLeftovers: false,
        holdFullPriceUntilAll9: false,
      });
      return;
    }
    if (preset === 'appearances') {
      onTierAppearanceChange?.({
        enabled: true,
        tracks: ['Hero'],
        catalyzeForAppearances: true,
      });
      onBagFodderChange?.({
        mode: 'off',
        proactiveLeftovers: false,
        holdFullPriceUntilAll9: false,
      });
      enableCatalystIfNeeded();
      return;
    }
    if (preset === 'appearances-fodder') {
      onTierAppearanceChange?.({
        enabled: true,
        tracks: ['Hero'],
        catalyzeForAppearances: true,
      });
      onBagFodderChange?.({
        mode: 'strict',
        proactiveLeftovers: false,
        holdFullPriceUntilAll9: true,
      });
      enableCatalystIfNeeded();
      return;
    }
    onTierAppearanceChange?.({
      enabled: false,
      tracks: activeTierAppearanceTracks,
      catalyzeForAppearances: false,
    });
    onBagFodderChange?.({
      mode: 'strict',
      proactiveLeftovers: true,
      holdFullPriceUntilAll9: false,
    });
  };

  const isHeroOnlyTracks =
    activeTierAppearanceTracks.length === 1 && activeTierAppearanceTracks[0] === 'Hero';
  const activeStrategyPreset: 'dps' | 'appearances' | 'appearances-fodder' | 'save-crests' | null =
    !tierAppearance.enabled && bagFodder.mode === 'off'
      ? 'dps'
      : tierAppearance.enabled &&
          isHeroOnlyTracks &&
          Boolean(tierAppearance.catalyzeForAppearances) &&
          bagFodder.mode === 'off'
        ? 'appearances'
        : tierAppearance.enabled &&
            isHeroOnlyTracks &&
            Boolean(tierAppearance.catalyzeForAppearances) &&
            bagFodder.mode === 'strict' &&
            Boolean(bagFodder.holdFullPriceUntilAll9) &&
            !bagFodder.proactiveLeftovers
          ? 'appearances-fodder'
          : !tierAppearance.enabled &&
              bagFodder.mode === 'strict' &&
              Boolean(bagFodder.proactiveLeftovers)
            ? 'save-crests'
            : null;

  const strategySummaryParts: string[] = [];
  if (tierAppearance.enabled) {
    strategySummaryParts.push(
      `Crests focus on ${activeTierAppearanceTracks.join('/')} armor (9 slots to 6/6) before weapons & jewelry`
    );
  }
  if (bagFodder.mode === 'strict') {
    if (tierAppearance.enabled && bagFodder.holdFullPriceUntilAll9) {
      strategySummaryParts.push(
        'only upgrades fodder-discounted or capped slots unless all 9/9 can finish'
      );
    } else {
      strategySummaryParts.push(
        'upgrades fodder-discounted & capped slots before full-price slots'
      );
    }
  } else if (bagFodder.mode === 'prefer-savings') {
    strategySummaryParts.push('maximizes higher-tier crests saved via bag/2H fodder, then DPS/HPS');
  } else if (bagFodder.mode === 'proactive') {
    strategySummaryParts.push('spends leftover lower-tier crests on bag fodder for future drops');
  }
  if ((bagFodder.mode === 'strict' || bagFodder.mode === 'prefer-savings') && bagFodder.proactiveLeftovers) {
    strategySummaryParts.push('spends leftover lower crests proactively on bag fodder');
  }
  if (tierAppearance.enabled && tierAppearance.catalyzeForAppearances) {
    strategySummaryParts.push('catalyzes leftover charges for missing appearances after 4-piece');
  }
  const strategySummary =
    strategySummaryParts.length > 0
      ? `${strategySummaryParts.join('; ')}.`
      : 'Spends crests freely across all slots for maximum DPS/HPS (automatically uses bag fodder when it helps).';
  const toggleTierAppearanceTrack = (track: UpgradeTrackName) => {
    if (!onTierAppearanceChange) return;
    const exists = activeTierAppearanceTracks.includes(track);
    const next = exists
      ? activeTierAppearanceTracks.filter((t) => t !== track)
      : UPGRADE_TRACK_OPTIONS.filter((t) => activeTierAppearanceTracks.includes(t) || t === track);
    if (next.length === 0) return; // Keep at least one track selected.
    onTierAppearanceChange({ ...tierAppearance, tracks: next });
  };
  const activeCatalystSlots =
    catalyst.allowedSlots.length > 0 ? catalyst.allowedSlots : [1, 3, 5, 10, 7];
  const toggleCatalystSlot = (slot: number) => {
    if (!onCatalystChange) return;
    const exists = activeCatalystSlots.includes(slot);
    const next = exists
      ? activeCatalystSlots.filter((s) => s !== slot)
      : [...activeCatalystSlots, slot];
    if (next.length === 0) return; // At least one slot must remain checked.
    onCatalystChange({ ...catalyst, allowedSlots: next });
  };

  // Keep displayed and submitted maxCharges aligned whenever Catalyst is enabled.
  const effectiveMaxCharges =
    catalyst.maxCharges > 0 ? catalyst.maxCharges : Math.max(1, availableCatalystCharges);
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
  const unsupportedTankDungeonSlice = !isQE && characterRole === 'tank' && isDungeonSlice;
  const isDemonHunterDungeonSlice = !isQE && characterRole !== 'tank' && characterClassId === 12 && isDungeonSlice;
  const blockedDemonHunterDungeonSlice = isDemonHunterDungeonSlice && !settings.enableDungeonSlice;
  const engineReady = isQE ? qeAvailable : simcAvailable;

  const activeBuffCount = [
    settings.bloodlust,
    settings.arcaneIntellect,
    settings.battleShout,
    settings.fortitude,
    settings.markOfTheWild,
    settings.chaosBrand,
    settings.mysticTouch,
    settings.skyfury,
    settings.huntersMark,
    settings.bleeding,
    settings.augmentRune,
  ].filter(Boolean).length;

  return (
    <section className="card" aria-labelledby="sim-configurator-heading">
      <h2 id="sim-configurator-heading">Option B: Run Local SimulationCraft Optimization</h2>

      <h3 id="upgrade-mode-heading">Upgrade Mode</h3>
      <div className="mode-cards" role="radiogroup" aria-labelledby="upgrade-mode-heading">
        <label className={`mode-card ${mode === 'existing' ? 'active' : ''}`}>
          <input
            type="radio"
            name="upgrade-mode"
            value="existing"
            checked={mode === 'existing'}
            disabled={disabled}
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
            disabled={disabled}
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
            disabled={disabled}
            onChange={() => onModeChange('all-currency')}
          />
          <strong>Upgrade Using All Currency</strong>
          <span>Shared multi-slot crest + gold budget with crest up-conversion &amp; 50% Warband discounts.</span>
        </label>
      </div>

      {(onTierAppearanceChange || onBagFodderChange) && mode === 'all-currency' && (
        <div className="strategy-panel">
          <h3>Crest Spending Strategy</h3>

          {onTierAppearanceChange && onBagFodderChange && (
            <div className="preset-strip" role="group" aria-label="Crest spending presets">
              <button
                type="button"
                className={`preset-btn ${activeStrategyPreset === 'dps' ? 'active' : ''}`}
                aria-pressed={activeStrategyPreset === 'dps'}
                disabled={disabled}
                onClick={() => applyStrategyPreset('dps')}
              >
                Max DPS / HPS
              </button>
              <button
                type="button"
                className={`preset-btn ${activeStrategyPreset === 'appearances' ? 'active' : ''}`}
                aria-pressed={activeStrategyPreset === 'appearances'}
                disabled={disabled}
                onClick={() => applyStrategyPreset('appearances')}
              >
                Hero Appearances
              </button>
              <button
                type="button"
                className={`preset-btn ${activeStrategyPreset === 'appearances-fodder' ? 'active' : ''}`}
                aria-pressed={activeStrategyPreset === 'appearances-fodder'}
                disabled={disabled}
                onClick={() => applyStrategyPreset('appearances-fodder')}
              >
                Hero Appearances + Fodder First
              </button>
              <button
                type="button"
                className={`preset-btn ${activeStrategyPreset === 'save-crests' ? 'active' : ''}`}
                aria-pressed={activeStrategyPreset === 'save-crests'}
                disabled={disabled}
                onClick={() => applyStrategyPreset('save-crests')}
              >
                Save Crests (Bag Fodder)
              </button>
            </div>
          )}

          {onTierAppearanceChange && (
            <div>
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={tierAppearance.enabled}
                  disabled={disabled}
                  onChange={(e) => {
                    updateTierAppearance({
                      enabled: e.target.checked,
                      tracks: activeTierAppearanceTracks,
                    });
                  }}
                />
                <span>
                  Tier appearances first{' '}
                  <span className="small-muted">(9 armor slots to 6/6 before weapons &amp; jewelry)</span>
                </span>
              </label>

              {tierAppearance.enabled && (
                <div className="strategy-suboptions">
                  <fieldset className="strategy-track-row" style={{ border: 0, padding: 0, margin: 0 }}>
                    <legend className="small-muted" style={{ fontWeight: 600, float: 'left', marginRight: 6, padding: 0 }}>
                      Tracks:
                    </legend>
                    {UPGRADE_TRACK_OPTIONS.map((track) => {
                      const isChecked = activeTierAppearanceTracks.includes(track);
                      const isLastChecked = isChecked && activeTierAppearanceTracks.length === 1;
                      return (
                        <label key={track} className="checkbox-label">
                          <input
                            type="checkbox"
                            checked={isChecked}
                            disabled={disabled || isLastChecked}
                            onChange={() => toggleTierAppearanceTrack(track)}
                          />
                          {track}
                        </label>
                      );
                    })}
                  </fieldset>

                  <label className="checkbox-label">
                    <input
                      type="checkbox"
                      checked={Boolean(tierAppearance.catalyzeForAppearances)}
                      disabled={disabled}
                      onChange={(e) => {
                        const checked = e.target.checked;
                        updateTierAppearance({ catalyzeForAppearances: checked });
                        if (checked) {
                          enableCatalystIfNeeded();
                        }
                      }}
                    />
                    <span>Catalyze leftover charges for missing appearances (after 4-piece)</span>
                  </label>

                  {onBagFodderChange && (
                    <label className="checkbox-label">
                      <input
                        type="checkbox"
                        checked={bagFodder.mode === 'strict' && Boolean(bagFodder.holdFullPriceUntilAll9)}
                        disabled={disabled}
                        onChange={(e) => {
                          const checked = e.target.checked;
                          updateBagFodder({
                            mode: checked ? 'strict' : bagFodder.mode,
                            holdFullPriceUntilAll9: checked,
                          });
                        }}
                      />
                      <span>Hold full-price upgrades (without bag fodder) until all 9/9 can finish</span>
                    </label>
                  )}
                </div>
              )}
            </div>
          )}

          {onBagFodderChange && (
            <div className={onTierAppearanceChange ? 'strategy-group' : undefined}>
              <div className="form-row" style={{ alignItems: 'center' }}>
                <div className="field" style={{ flex: '1 1 240px' }}>
                  <label htmlFor="bag-fodder-mode">Bag Fodder Priority</label>
                  <select
                    id="bag-fodder-mode"
                    value={bagFodder.mode}
                    disabled={disabled}
                    onChange={(e) =>
                      updateBagFodder({ mode: e.target.value as BagFodderMode })
                    }
                  >
                    <option value="off">Auto (DPS/HPS)</option>
                    <option value="strict">Fodder &amp; Capped Slots First</option>
                    <option value="prefer-savings">Maximize Higher-Tier Crests Saved</option>
                    <option value="proactive">Proactive Leftovers Only</option>
                  </select>
                </div>
              </div>

              {(bagFodder.mode === 'strict' || bagFodder.mode === 'prefer-savings') && (
                <label className="checkbox-label" style={{ marginTop: 6 }}>
                  <input
                    type="checkbox"
                    checked={Boolean(bagFodder.proactiveLeftovers)}
                    disabled={disabled}
                    onChange={(e) =>
                      updateBagFodder({ proactiveLeftovers: e.target.checked })
                    }
                  />
                  <span>Also spend leftover lower-tier crests on bag fodder (for future drops)</span>
                </label>
              )}
            </div>
          )}

          <p className="strategy-summary">
            <strong>Active rule:</strong> {strategySummary}
          </p>
        </div>
      )}

      {onCatalystChange && (
        <div style={{ marginTop: 14 }}>
          <h3>Matrix Catalyst (Tier Set Conversion)</h3>
          <label className="checkbox-label" style={{ marginBottom: 8 }}>
            <input
              type="checkbox"
              checked={catalyst.enabled}
              disabled={disabled}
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
                    disabled={disabled}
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
                    disabled={disabled}
                    value={effectiveMaxCharges}
                    fallback={Math.max(1, availableCatalystCharges)}
                    onCommit={(next) => updateCatalyst({ maxCharges: next })}
                  />
                  {effectiveMaxCharges > availableCatalystCharges && (
                    <span className="small-muted" role="status">
                      What-if mode: exceeds your current {availableCatalystCharges} charge
                      {availableCatalystCharges === 1 ? '' : 's'}.
                    </span>
                  )}
                </div>

                <fieldset className="field" style={{ border: 0, padding: 0, margin: 0 }}>
                  <legend style={{ fontSize: '0.82rem', color: 'var(--muted)', fontWeight: 600, padding: 0 }}>
                    Eligible Tier Slots (min 1)
                  </legend>
                  <div className="checkbox-grid" style={{ marginTop: 4 }}>
                    {CATALYST_SLOTS.map(({ slot, label }) => {
                      const isChecked = activeCatalystSlots.includes(slot);
                      const isLastChecked = isChecked && activeCatalystSlots.length === 1;
                      return (
                        <label key={slot} className="checkbox-label">
                          <input
                            type="checkbox"
                            checked={isChecked}
                            disabled={disabled || isLastChecked}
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
          <h3 id="sim-engine-heading">Healing vs Damage Engine</h3>
          <div className="mode-cards" role="radiogroup" aria-labelledby="sim-engine-heading">
            <label className={`mode-card ${isQE ? 'active' : ''}`}>
              <input
                type="radio"
                name="sim-engine"
                value="qe-live"
                checked={isQE}
                disabled={disabled}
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
                disabled={disabled}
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
                disabled={disabled}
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
                disabled={disabled}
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
                disabled={disabled || isDungeonSlice}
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
                disabled={disabled}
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
                disabled={disabled}
                value={settings.targetError}
                fallback={0.2}
                onCommit={(next) => update('targetError', next)}
              />
            </div>
          </div>

          {isDungeonSlice && !unsupportedTankDungeonSlice && !isDemonHunterDungeonSlice && (
            <div className="banner info" style={{ marginTop: 10 }}>
              <strong>DungeonSlice runtime note:</strong> Multi-pull dungeon routes have higher
              variance than Patchwerk and can take 10–30 minutes locally at 0.2% target error
              (raising Target Error to 0.3–0.4% speeds up screening considerably).
            </div>
          )}

          <details className="disclosure">
            <summary>
              Advanced: Raid Buffs &amp; Consumables ({activeBuffCount}/11 buffs active
              {settings.flask || settings.food ? ' · custom consumables' : ''})
            </summary>
            <div className="disclosure-body">
              <div className="grid-2" style={{ marginBottom: 10 }}>
                <div className="field">
                  <label htmlFor="sim-flask">Flask (optional SimC token)</label>
                  <input
                    id="sim-flask"
                    type="text"
                    placeholder="e.g. tempered_mastery"
                    value={settings.flask}
                    disabled={disabled}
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
                    disabled={disabled}
                    onChange={(e) => update('food', e.target.value)}
                  />
                </div>
              </div>

              <fieldset style={{ border: 0, padding: 0, margin: 0 }}>
                <legend style={{ fontSize: '0.82rem', color: 'var(--muted)', fontWeight: 600, padding: 0 }}>
                  Raid Buffs &amp; Augment Rune
                </legend>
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
                        disabled={disabled}
                        onChange={(e) => update(key, e.target.checked)}
                      />
                      {label}
                    </label>
                  ))}
                </div>
              </fieldset>
            </div>
          </details>
        </>
      )}

      {unsupportedTankDungeonSlice && (
        <div className="banner warn">
          <p role="status" style={{ margin: '0 0 8px' }}>
            SimulationCraft does not support <strong>DungeonSlice</strong> for Tank specs (results are
            inaccurate and can crash <code>simc</code>).
          </p>
          <div className="actions-bar" style={{ marginBottom: 0 }}>
            <button
              type="button"
              style={{ padding: '4px 10px' }}
              onClick={() => handleFightStyleChange('HecticAddCleave')}
            >
              Switch to HecticAddCleave (M+ AoE)
            </button>
            <button
              type="button"
              style={{ padding: '4px 10px' }}
              onClick={() => handleFightStyleChange('Patchwerk')}
            >
              Switch to Patchwerk
            </button>
          </div>
        </div>
      )}

      {isDemonHunterDungeonSlice && (
        <div className="banner warn">
          <p role="status" style={{ margin: '0 0 8px' }}>
            SimulationCraft disables <strong>DungeonSlice</strong> by default for Demon Hunter (the DH
            APL is not tuned for it, so results may be inaccurate).
          </p>
          <div className="actions-bar" style={{ marginBottom: 8 }}>
            <button
              type="button"
              style={{ padding: '4px 10px' }}
              onClick={() => handleFightStyleChange('HecticAddCleave')}
            >
              Switch to HecticAddCleave (M+ AoE)
            </button>
            <button
              type="button"
              style={{ padding: '4px 10px' }}
              onClick={() => handleFightStyleChange('Patchwerk')}
            >
              Switch to Patchwerk
            </button>
          </div>
          <label className="checkbox-label">
            <input
              type="checkbox"
              disabled={disabled}
              checked={Boolean(settings.enableDungeonSlice)}
              onChange={(e) => update('enableDungeonSlice', e.target.checked)}
            />
            Force enable DungeonSlice anyway (<code>enable_dungeon_slice=1</code>)
          </label>
        </div>
      )}

      {isQE && !qeAvailable && (
        <div id="sim-engine-warn" className="banner warn" role="status">
          Local QE Live healing engine is unavailable on the backend. Run{' '}
          <code>docker compose up --build</code> to bundle QE Live automatically.
        </div>
      )}

      {!isQE && !simcAvailable && (
        <div id="sim-engine-warn" className="banner warn" role="status">
          Local SimulationCraft binary is unavailable on the backend. Run via{' '}
          <code>docker compose up --build</code> to bundle <code>simc</code> automatically.
        </div>
      )}

      {error && (
        <div id="sim-run-error" className="banner error" role="alert">
          {error}
        </div>
      )}

      <div className="actions-bar" style={{ marginTop: 14 }}>
        <button
          type="button"
          className="primary"
          disabled={disabled || running || !engineReady || unsupportedTankDungeonSlice || blockedDemonHunterDungeonSlice}
          aria-describedby={error ? 'sim-run-error' : !engineReady ? 'sim-engine-warn' : undefined}
          onClick={onRunSim}
        >
          {submitting
            ? 'Starting Simulation…'
            : running
            ? 'Simulation Running…'
            : isQE
            ? 'Find Best Healing Gear (QE Live)'
            : 'Find Best Gear Locally'}
        </button>
      </div>
    </section>
  );
}
