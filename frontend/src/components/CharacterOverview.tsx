import type { CharacterProfile, GearItem, SeasonRules } from '../types/api';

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
  onToggleBagItem: (instanceId: string) => void;
}

export function CharacterOverview({
  character,
  rules,
  warbandDiscounts,
  excludedIds,
  onToggleBagItem,
}: CharacterOverviewProps) {
  const equippedList: Array<[number, GearItem]> = Object.entries(character.equippedItems)
    .map(([slot, item]) => [Number(slot), item] as [number, GearItem])
    .sort((a, b) => a[0] - b[0]);

  return (
    <section className="card" aria-label="Character Overview">
      <h2>
        2. {character.name} — {character.specName} {character.className} ({character.realmName}-
        {character.region.toUpperCase()})
      </h2>

      {character.warnings?.map((w, i) => (
        <div key={i} className="banner warn" role="status">
          {w}
        </div>
      ))}

      <div className="stat-strip">
        <div className="stat-box">
          <div className="label">Equipped ilvl</div>
          <div className="value">{character.equippedItemLevel}</div>
        </div>
        <div className="stat-box">
          <div className="label">Gold</div>
          <div className="value">{character.gold.toLocaleString()}g</div>
        </div>
        <div className="stat-box">
          <div className="label">Talents</div>
          <div className="value" style={{ fontSize: '0.95rem' }}>
            {character.talentLoadoutCode || character.fallbackClassTalents || character.fallbackSpecTalents
              ? `Loaded (${character.talentSource})`
              : character.talentSource === 'default'
              ? 'Default (simc)'
              : 'Missing'}
          </div>
        </div>
        {rules?.tracks.map((track) => {
          const bal = character.currencies[String(track.crestCurrencyId)];
          const hasDisc = warbandDiscounts[String(track.trackId)];
          return (
            <div key={track.trackId} className="stat-box">
              <div className="label">
                {track.name} Crests {hasDisc ? '(50% Warband)' : ''}
              </div>
              <div className="value">{bal ? bal.quantity : 0}</div>
            </div>
          );
        })}
      </div>

      <div className="grid-2">
        <div>
          <h3>Equipped Gear ({equippedList.length})</h3>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Slot</th>
                  <th>Item</th>
                  <th>ilvl</th>
                  <th>Track</th>
                </tr>
              </thead>
              <tbody>
                {equippedList.map(([slot, item]) => (
                  <tr key={item.instanceId}>
                    <td>{SLOT_LABELS[slot] ?? `Slot ${slot}`}</td>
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
          <h3>Equippable Bag Gear ({character.bagItems.length})</h3>
          {character.bagItems.length === 0 ? (
            <p className="small-muted">
              No equippable bag items loaded.
              {character.publicMode
                ? ' Switch to Private Access with your wowthing.org session cookie to include bag items.'
                : ''}
            </p>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Include</th>
                    <th>Item</th>
                    <th>ilvl</th>
                    <th>Track</th>
                  </tr>
                </thead>
                <tbody>
                  {character.bagItems.map((item) => {
                    const included = !excludedIds.has(item.instanceId);
                    return (
                      <tr key={item.instanceId}>
                        <td>
                          <input
                            type="checkbox"
                            aria-label={`Include ${item.name} in local simulation`}
                            checked={included}
                            onChange={() => onToggleBagItem(item.instanceId)}
                          />
                        </td>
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

