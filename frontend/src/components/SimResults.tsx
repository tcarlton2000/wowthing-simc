import { useState } from 'react';
import type { OptimizationResult, SimJob } from '../types/api';

interface SimResultsProps {
  job: SimJob | null;
  result: OptimizationResult | null;
  history: SimJob[];
  onCancel: (id: string) => void;
  onSelectHistory: (id: string) => void;
}

export function SimResults({
  job,
  result,
  history,
  onCancel,
  onSelectHistory,
}: SimResultsProps) {
  const [copiedWinner, setCopiedWinner] = useState(false);

  const isActive = job && (job.status === 'queued' || job.status === 'running');
  const isHealing = result?.metric === 'hps' || result?.engine === 'qe-live';
  const metricLabel = isHealing ? 'HPS' : 'DPS';
  const swaps = result?.winning?.swaps ?? [];
  const budgetSteps = result?.winning?.budget?.steps ?? [];
  const budgetConversions = result?.winning?.budget?.conversions ?? [];

  const copyWinningSimc = async () => {
    if (!result?.winning.winningSimc) return;
    try {
      await navigator.clipboard.writeText(result.winning.winningSimc);
      setCopiedWinner(true);
      setTimeout(() => setCopiedWinner(false), 3000);
    } catch {
      setCopiedWinner(false);
    }
  };

  return (
    <section className="card" aria-label="Simulation Results">
      <h2>Local Simulation Results</h2>

      {job && (
        <div>
          <div className="actions-bar" style={{ justifyContent: 'space-between' }}>
            <div>
              <strong>
                {job.characterName} ({job.specName}) — {job.upgradeMode}
              </strong>{' '}
              <span className={`pill ${job.status === 'completed' ? 'ok' : job.status === 'failed' || job.status === 'cancelled' ? 'err' : 'warn'}`}>
                {job.status}
              </span>
            </div>
            {isActive && (
              <button type="button" className="danger" onClick={() => onCancel(job.id)}>
                Cancel Simulation
              </button>
            )}
          </div>

          {isActive && (
            <div>
              <div className="small-muted">
                Stage: {job.stage || 'starting'} ({job.progressPct}%)
                {job.totalCombinations > 0 ? ` · ${job.totalCombinations} combinations` : ''}
              </div>
              <div className="progress-bar" role="progressbar" aria-valuenow={job.progressPct} aria-valuemin={0} aria-valuemax={100}>
                <div className="progress-fill" style={{ width: `${job.progressPct}%` }} />
              </div>
            </div>
          )}

          {job.errorMessage && (
            <div className="banner error" role="alert">
              {job.errorMessage}
            </div>
          )}
        </div>
      )}

      {result && (
        <div style={{ marginTop: 14 }}>
          {isHealing && (
            <div className="banner info">
              Evaluated with <strong>QE Live Healing Engine</strong>
              {result.contentType ? ` · ${result.contentType}` : ''}
              {result.modelName ? ` · ${result.modelName}` : ''}
            </div>
          )}

          {result.pruned && result.pruneExplanation && (
            <div className="banner info">{result.pruneExplanation}</div>
          )}

          {result.warnings?.map((w, i) => (
            <div key={i} className="banner warn" role="status">
              {w}
            </div>
          ))}

          <div className="stat-strip">
            <div className="stat-box">
              <div className="label">Baseline {metricLabel}</div>
              <div className="value">{Math.round(result.baselineDps).toLocaleString()}</div>
            </div>
            <div className="stat-box">
              <div className="label">Best Loadout {metricLabel}</div>
              <div className="value">{Math.round(result.winning.meanDps).toLocaleString()}</div>
            </div>
            <div className="stat-box">
              <div className="label">{metricLabel} Gain</div>
              <div className={`value ${result.winning.dpsDelta >= 0 ? 'delta-pos' : 'delta-neg'}`}>
                {result.winning.dpsDelta >= 0 ? '+' : ''}
                {Math.round(result.winning.dpsDelta).toLocaleString()} (
                {result.winning.dpsDeltaPct >= 0 ? '+' : ''}
                {result.winning.dpsDeltaPct.toFixed(2)}%)
              </div>
            </div>
            <div className="stat-box">
              <div className="label">Upgrade Gold Cost</div>
              <div className="value">{result.winning.budget.totalGoldCost.toLocaleString()}g</div>
            </div>
            <div className="stat-box">
              <div className="label">Simulated Combos</div>
              <div className="value">{result.totalCombinations}</div>
            </div>
          </div>

          <h3>Recommended Gear Swaps &amp; Upgrades</h3>
          {swaps.length === 0 ? (
            <p className="small-muted">Your currently equipped gear is already optimal for this mode!</p>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Slot</th>
                    <th>Current</th>
                    <th>Recommended</th>
                    <th>Action</th>
                  </tr>
                </thead>
                <tbody>
                  {swaps.map((sw, idx) => (
                    <tr key={`${sw.slotName}-${idx}`}>
                      <td>{sw.slotName}</td>
                      <td>
                        {sw.fromItemName
                          ? `${sw.fromItemName} (${sw.fromItemLevel})`
                          : 'Empty'}
                      </td>
                      <td>
                        <strong>{sw.toItemName}</strong> ({sw.toItemLevel})
                      </td>
                      <td>
                        {sw.isItemSwap && sw.isUpgraded
                          ? `Equip + Upgrade from ${sw.upgradedFromIlvl}`
                          : sw.isItemSwap
                          ? 'Equip from Bags'
                          : `Upgrade (${sw.upgradedFromIlvl} → ${sw.toItemLevel})`}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {budgetSteps.length > 0 && (
            <>
              <h3>Upgrade Shopping List</h3>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Slot</th>
                      <th>Item</th>
                      <th>Track</th>
                      <th>ilvl</th>
                      <th>Crests</th>
                      <th>Gold</th>
                    </tr>
                  </thead>
                  <tbody>
                    {budgetSteps.map((st, idx) => (
                      <tr key={`${st.instanceId}-${idx}`}>
                        <td>{st.slotName}</td>
                        <td>{st.itemName}</td>
                        <td>
                          {st.trackName} {st.fromRank} → {st.toRank}
                        </td>
                        <td>
                          {st.fromItemLevel} → {st.toItemLevel}
                        </td>
                        <td>
                          {st.crestCost > 0 ? `${st.crestCost} ${st.crestName ?? ''}` : '0 (Gold-only)'}
                        </td>
                        <td>{st.goldCost.toLocaleString()}g</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}

          {budgetConversions.length > 0 && (
            <>
              <h3>Crest Up-Conversions Required</h3>
              <ul>
                {budgetConversions.map((c, idx) => (
                  <li key={idx}>
                    Convert <strong>{c.fromSpent} {c.fromName}</strong> →{' '}
                    <strong>{c.toReceived} {c.toName}</strong>
                  </li>
                ))}
              </ul>
            </>
          )}

          {result.winning.winningSimc && (
            <div style={{ marginTop: 14 }}>
              <div className="actions-bar">
                <button type="button" onClick={copyWinningSimc}>
                  {copiedWinner ? 'Copied Winning .simc!' : 'Copy Winning Loadout .simc'}
                </button>
              </div>
              <textarea
                className="mono"
                readOnly
                aria-label="Winning loadout SimC"
                value={result.winning.winningSimc}
                style={{ minHeight: 150 }}
              />
            </div>
          )}
        </div>
      )}

      {history.length > 0 && (
        <div style={{ marginTop: 18 }}>
          <h3>Recent Local Simulations</h3>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Character</th>
                  <th>Mode</th>
                  <th>Status</th>
                  <th>Combos</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {history.map((h) => (
                  <tr key={h.id}>
                    <td>
                      {h.characterName}-{h.realmSlug} ({h.specName})
                    </td>
                    <td>{h.upgradeMode}</td>
                    <td>{h.status}</td>
                    <td>{h.totalCombinations}</td>
                    <td>
                      <button type="button" onClick={() => onSelectHistory(h.id)}>
                        View
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </section>
  );
}

