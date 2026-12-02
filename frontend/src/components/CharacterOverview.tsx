import type { CharacterProfile, GearItem, SeasonRules } from '../types/api';
import {
  formatCharacterUpdateTooltip,
  formatRelativeTime,
  getCharacterLastUpdated,
} from '../utils/time';

const SLOT_LABELS: Record<number, string> = {
  1: 'Head',
  2: 'Neck',
  3: 'Shoulders',
  5: 'Chest',
  6: 'Waist',
  7: 'Legs',
  8: 'Feet',
  9: 'Wrist',
  10: 'Hands',
  11: 'Ring 1',
  12: 'Ring 2',
  13: 'Trinket 1',
  14: 'Trinket 2',
  15: 'Back',
  16: 'Main Hand',
  17: 'Off Hand',
};

interface CharacterOverviewProps {
  character: CharacterProfile;
  rules: SeasonRules | null;
  warbandDiscounts: Record<string, boolean>;
  excludedIds: Set<string>;
  switchingSpec?: boolean;
  onToggleBagItem: (instanceId: string) => void;
  onSelectSpec: (specId: number) => void;
}

export function CharacterOverview({
  character,
  rules,
  warbandDiscounts,
  excludedIds,
  switchingSpec,
  onToggleBagItem,
  onSelectSpec,
}: CharacterOverviewProps) {
  const equippedList: Array<[number, GearItem]> = Object.entries(character.equippedItems)
    .map(([slot, item]) => [Number(slot), item] as [number, GearItem])
    .sort((a, b) => a[0] - b[0]);

  const availableSpecs = character.availableSpecs ?? [];
  const lastUpdatedSec = getCharacterLastUpdated(character);
  const updateTooltip = formatCharacterUpdateTooltip(character);

  return (
    <section className="card" aria-labelledby="char-overview-heading" aria-busy={Boolean(switchingSpec)}>
      <div className="form-row" style={{ justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
        <div>
          <h2 id="char-overview-heading" style={{ margin: 0 }}>
            2. <span className={`class-${character.classId}`}>{character.name}</span> — {character.specName}{' '}
            {character.className} ({character.realmName}-{character.region.toUpperCase()})
          </h2>
          {lastUpdatedSec > 0 && (
            <div className="small-muted" style={{ marginTop: 4 }} title={updateTooltip}>
              WoWthing data updated {formatRelativeTime(lastUpdatedSec)}
            </div>
          )}
        </div>

        {availableSpecs.length > 0 && (
          <div className="field" style={{ maxWidth: 340, flex: '0 1 340px' }}>
            <label htmlFor="spec-build-select">Spec &amp; Hero Talent Build</label>
            <select
              id="spec-build-select"
              value={character.activeSpecId}
              disabled={switchingSpec}
              onChange={(e) => onSelectSpec(Number(e.target.value))}
            >
              {availableSpecs.map((sp) => {
                const heroLabel = sp.heroTreeName ? ` — ${sp.heroTreeName}` : '';
                const activeTag = sp.isActive ? ' (Active)' : '';
                return (
                  <option key={sp.specId} value={sp.specId}>
                    {sp.specName}
                    {heroLabel}
                    {activeTag}
                  </option>
                );
              })}
            </select>
          </div>
        )}
      </div>

      {character.warnings && character.warnings.length > 0 && (
        <div role="status" aria-live="polite">
          {character.warnings.map((w, i) => (
            <div key={i} className="banner warn">
              {w}
            </div>
          ))}
        </div>
      )}

      <dl className="stat-strip">
        <div className="stat-box">
          <dt className="label">Equipped ilvl</dt>
          <dd className="value">{character.equippedItemLevel}</dd>
        </div>
        <div className="stat-box">
          <dt className="label">Gold</dt>
          <dd className="value">{character.gold.toLocaleString()}g</dd>
        </div>
        <div className="stat-box">
          <dt className="label">Talents</dt>
          <dd className="value" style={{ fontSize: '0.95rem' }}>
            {character.talentLoadoutCode || character.fallbackClassTalents || character.fallbackSpecTalents
              ? `Loaded (${character.talentSource})`
              : character.talentSource === 'default'
              ? 'Default (simc)'
              : 'Missing'}
          </dd>
        </div>
        <div className="stat-box">
          <dt className="label">{rules?.catalystCurrencyName || 'Catalyst Charges'}</dt>
          <dd className="value">
            {character.currencies[String(rules?.catalystCurrencyId ?? 3465)]?.quantity ?? 0}
          </dd>
        </div>
        {rules?.tracks.map((track) => {
          const bal = character.currencies[String(track.crestCurrencyId)];
          const hasDisc = warbandDiscounts[String(track.trackId)];
          return (
            <div key={track.trackId} className="stat-box">
              <dt className="label">
                {track.name} Crests {hasDisc ? '(50% Warband)' : ''}
              </dt>
              <dd className="value">{bal ? bal.quantity : 0}</dd>
            </div>
          );
        })}
      </dl>

      <div className="grid-2">
        <div>
          <h3 id="equipped-gear-heading">Equipped Gear ({equippedList.length})</h3>
          <div className="table-wrap" tabIndex={0} role="region" aria-labelledby="equipped-gear-heading">
            <table>
              <caption className="sr-only">Equipped gear for {character.name}</caption>
              <thead>
                <tr>
                  <th scope="col">Slot</th>
                  <th scope="col">Item</th>
                  <th scope="col">ilvl</th>
                  <th scope="col">Track</th>
                </tr>
              </thead>
              <tbody>
                {equippedList.map(([slot, item]) => (
                  <tr key={item.instanceId}>
                    <th scope="row" style={{ fontWeight: 600, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                      {SLOT_LABELS[slot] ?? `Slot ${slot}`}
                    </th>
                    <td className={`quality-${item.quality}`}>
                      {item.name}
                      {item.isEmbellished ? ' [Embellished]' : ''}
                    </td>
                    <td>{item.itemLevel}</td>
                    <td>
                      {item.upgrade
                        ? `${item.upgrade.trackName} ${item.upgrade.currentRank}/${item.upgrade.maxRank}`
                        : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        <div>
          <h3 id="bag-gear-heading">Equippable Bag Gear ({character.bagItems.length})</h3>
          {character.bagItems.length === 0 ? (
            <p className="small-muted">
              No equippable bag items loaded.
              {character.publicMode
                ? ' Switch to Private Access with your wowthing.org session cookie to include bag items.'
                : ''}
            </p>
          ) : (
            <div className="table-wrap" tabIndex={0} role="region" aria-labelledby="bag-gear-heading">
              <table>
                <caption className="sr-only">Equippable bag gear for {character.name}</caption>
                <thead>
                  <tr>
                    <th scope="col">Include</th>
                    <th scope="col">Item</th>
                    <th scope="col">ilvl</th>
                    <th scope="col">Track</th>
                  </tr>
                </thead>
                <tbody>
                  {character.bagItems.map((item) => {
                    const included = !excludedIds.has(item.instanceId);
                    const cbId = `bag-inc-${item.instanceId}`;
                    return (
                      <tr key={item.instanceId}>
                        <td>
                          <label htmlFor={cbId} className="bag-check-label">
                            <input
                              id={cbId}
                              type="checkbox"
                              checked={included}
                              onChange={() => onToggleBagItem(item.instanceId)}
                            />
                            <span className="sr-only">
                              Include {item.name} (ilvl {item.itemLevel}) in local simulation
                            </span>
                          </label>
                        </td>
                        <td className={`quality-${item.quality}`}>
                          <label htmlFor={cbId} style={{ cursor: 'pointer' }}>
                            {item.name}
                            {item.isEmbellished ? ' [Embellished]' : ''}
                          </label>
                        </td>
                        <td>{item.itemLevel}</td>
                        <td>
                          {item.upgrade
                            ? `${item.upgrade.trackName} ${item.upgrade.currentRank}/${item.upgrade.maxRank}`
                            : '—'}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
