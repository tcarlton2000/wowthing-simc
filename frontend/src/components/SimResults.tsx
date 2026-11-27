import { useEffect, useRef, useState } from 'react';
import type { GearSwap, OptimizationResult, RankedLoadout, SimJob } from '../types/api';

function formatSwapAction(sw: GearSwap): string {
  const actions: string[] = [];
  if (sw.isItemSwap) actions.push('Equip');
  if (sw.isCatalyzed) actions.push('Catalyze');
  if (sw.isUpgraded) {
    actions.push(`Upgrade ${sw.upgradedFromIlvl}→${sw.toItemLevel}`);
  }
  return actions.join(' + ');
}

function formatCandidateCost(cand: RankedLoadout): string {
  const parts: string[] = [];
  const gold = cand.budget?.totalGoldCost ?? 0;
  if (gold > 0) {
    parts.push(`${gold.toLocaleString()}g`);
  }
  const cat = cand.budget?.catalystChargesSpent ?? 0;
  if (cat > 0) {
    parts.push(`${cat} Catalyst`);
  }
  const crestsMap = cand.budget?.crestsSpent ?? {};
  const totalCrests = Object.values(crestsMap).reduce((sum, n) => sum + (n || 0), 0);
  if (totalCrests > 0) {
    parts.push(`${totalCrests} Crests`);
  }
  return parts.length > 0 ? parts.join(' · ') : 'Free';
}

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
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const isActive = job && (job.status === 'queued' || job.status === 'running');
  const isHealing = result?.metric === 'hps' || result?.engine === 'qe-live';
  const metricLabel = isHealing ? 'HPS' : 'DPS';
  const swaps = result?.winning?.swaps ?? [];
  const budgetSteps = result?.winning?.budget?.steps ?? [];
  const budgetConversions = result?.winning?.budget?.conversions ?? [];
  const catalystSteps = result?.winning?.budget?.catalystSteps ?? [];
  const catalystChargesSpent = result?.winning?.budget?.catalystChargesSpent ?? 0;
  const topCandidates = result?.topCandidates ?? [];

  const copyWinningSimc = async () => {
    if (!result?.winning.winningSimc) return;
    try {
      if (!navigator.clipboard?.writeText) {
        setCopiedWinner(false);
        return;
      }
      await navigator.clipboard.writeText(result.winning.winningSimc);
      setCopiedWinner(true);
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      copyTimerRef.current = window.setTimeout(() => setCopiedWinner(false), 3000);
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
              <div
                className="progress-bar"
                role="progressbar"
                aria-label="Simulation progress"
                aria-valuenow={job.progressPct}
                aria-valuemin={0}
                aria-valuemax={100}
              >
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
            {catalystChargesSpent > 0 && (
              <div className="stat-box">
                <div className="label">Catalyst Charges</div>
                <div className="value">{catalystChargesSpent}</div>
              </div>
            )}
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
                        {sw.isCatalyzed && sw.catalyzedFromName && (
                          <div className="small-muted">Catalyzed from {sw.catalyzedFromName}</div>
                        )}
                      </td>
                      <td>
                        {(() => {
                          const actions: string[] = [];
                          if (sw.isItemSwap) actions.push('Equip from Bags');
                          if (sw.isCatalyzed) actions.push('Catalyze');
                          if (sw.isUpgraded) {
                            actions.push(`Upgrade (${sw.upgradedFromIlvl} → ${sw.toItemLevel})`);
                          }
                          return actions.join(' + ');
                        })()}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {catalystSteps.length > 0 && (
            <>
              <h3>Matrix Catalyst Conversions ({catalystSteps.length} charge{catalystSteps.length === 1 ? '' : 's'})</h3>
              <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
                Midnight Season 2 Matrix Catalyst preserves the original item&apos;s secondary stats,
                tertiary stats, gems, and enchants.
              </p>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Slot</th>
                      <th>Source Item</th>
                      <th>Resulting Tier Piece</th>
                      <th>Track</th>
                      <th>ilvl</th>
                    </tr>
                  </thead>
                  <tbody>
                    {catalystSteps.map((cs, idx) => (
                      <tr key={`${cs.instanceId}-${idx}`}>
                        <td>{cs.slotName}</td>
                        <td>{cs.fromItemName}</td>
                        <td>
                          <strong>{cs.toItemName}</strong>
                        </td>
                        <td>{cs.trackName || '—'}</td>
                        <td>{cs.itemLevel}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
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

          {topCandidates.length > 1 && (
            <div style={{ marginTop: 14 }}>
              <h3>Top Simulated Loadouts ({topCandidates.length})</h3>
              <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
                {isHealing
                  ? 'Runner-up loadouts close in HPS may be cheaper in gold, crests, or Catalyst charges.'
                  : 'Runner-up combinations within your target error (~0.2%) are statistically tied and may be cheaper in gold, crests, or Catalyst charges.'}
              </p>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Rank</th>
                      <th>{metricLabel}</th>
                      <th>vs Baseline</th>
                      <th>vs #1</th>
                      <th>Cost</th>
                      <th>Changes vs Equipped</th>
                    </tr>
                  </thead>
                  <tbody>
                    {topCandidates.map((cand, idx) => {
                      const diffVsWinner = cand.meanDps - result.winning.meanDps;
                      const diffVsWinnerPct =
                        result.winning.meanDps > 0
                          ? (diffVsWinner / result.winning.meanDps) * 100
                          : 0;
                      const candSwaps = cand.swaps ?? [];
                      return (
                        <tr key={`${cand.candidateId}-${idx}`}>
                          <td>
                            <strong>#{idx + 1}</strong>
                            {cand.candidateId === 'baseline' && (
                              <div className="small-muted">Baseline</div>
                            )}
                          </td>
                          <td>{Math.round(cand.meanDps).toLocaleString()}</td>
                          <td className={cand.dpsDelta >= 0 ? 'delta-pos' : 'delta-neg'}>
                            {cand.dpsDelta >= 0 ? '+' : ''}
                            {Math.round(cand.dpsDelta).toLocaleString()} (
                            {cand.dpsDeltaPct >= 0 ? '+' : ''}
                            {cand.dpsDeltaPct.toFixed(2)}%)
                          </td>
                          <td>
                            {idx === 0 ? (
                              <span className="pill ok">Best</span>
                            ) : (
                              <span className="small-muted">
                                {Math.round(diffVsWinner).toLocaleString()} (
                                {diffVsWinnerPct.toFixed(2)}%)
                              </span>
                            )}
                          </td>
                          <td>{formatCandidateCost(cand)}</td>
                          <td>
                            {candSwaps.length === 0 ? (
                              <span className="small-muted">Currently equipped gear</span>
                            ) : (
                              <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                                {candSwaps.map((sw, sIdx) => (
                                  <span key={`${sw.slotName}-${sIdx}`}>
                                    <strong>{sw.slotName}:</strong> {sw.toItemName} ({sw.toItemLevel}){' '}
                                    <span className="small-muted">[{formatSwapAction(sw)}]</span>
                                  </span>
                                ))}
                              </div>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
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
                      <button
                        type="button"
                        aria-label={`View simulation for ${h.characterName} (${h.specName})`}
                        onClick={() => onSelectHistory(h.id)}
                      >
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

