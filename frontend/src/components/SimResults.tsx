import type React from 'react';
import { useEffect, useRef, useState } from 'react';
import type { CharacterProfile, GearSwap, OptimizationResult, RankedLoadout, SimJob } from '../types/api';
import { formatShortDateTime } from '../utils/time';

const UNIQUE_SPEC_TO_CLASS_ID: Record<string, number> = {
  arms: 1,
  fury: 1,
  retribution: 2,
  'beast mastery': 3,
  marksmanship: 3,
  survival: 3,
  assassination: 4,
  outlaw: 4,
  subtlety: 4,
  discipline: 5,
  shadow: 5,
  blood: 6,
  unholy: 6,
  elemental: 7,
  enhancement: 7,
  arcane: 8,
  fire: 8,
  affliction: 9,
  demonology: 9,
  destruction: 9,
  brewmaster: 10,
  mistweaver: 10,
  windwalker: 10,
  balance: 11,
  feral: 11,
  guardian: 11,
  havoc: 12,
  vengeance: 12,
  devourer: 12,
  devastation: 13,
  preservation: 13,
  augmentation: 13,
};

function resolveJobClassId(job: SimJob, characters: CharacterProfile[]): number | null {
  const name = job.characterName.toLowerCase();
  const realm = job.realmSlug.toLowerCase();
  const region = job.region.toLowerCase();
  const exact = characters.find(
    (c) =>
      c.name.toLowerCase() === name &&
      c.realmSlug.toLowerCase() === realm &&
      c.region.toLowerCase() === region
  );
  if (exact && exact.classId > 0) return exact.classId;
  const byName = characters.find((c) => c.name.toLowerCase() === name);
  if (byName && byName.classId > 0) return byName.classId;
  const specClass = UNIQUE_SPEC_TO_CLASS_ID[job.specName.trim().toLowerCase()];
  return specClass ?? null;
}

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

function formatDurationSeconds(totalSec: number): string {
  const sec = Math.max(0, Math.floor(totalSec));
  const mins = Math.floor(sec / 60);
  const rem = sec % 60;
  if (mins === 0) return `${rem}s`;
  return `${mins}m ${String(rem).padStart(2, '0')}s`;
}

interface SimResultsProps {
  sectionRef?: React.RefObject<HTMLElement | null>;
  job: SimJob | null;
  result: OptimizationResult | null;
  history: SimJob[];
  historyPage?: number;
  historyPageSize?: number;
  historyTotal?: number;
  historyLoading?: boolean;
  characters?: CharacterProfile[];
  runningJobId?: string | null;
  cancelling?: boolean;
  onCancel: (id: string) => void;
  onSelectHistory: (id: string) => void;
  onHistoryPageChange?: (page: number) => void;
  onHistoryPageSizeChange?: (pageSize: number) => void;
}

const HISTORY_PAGE_SIZE_OPTIONS = [10, 25, 50];

export function SimResults({
  sectionRef,
  job,
  result,
  history,
  historyPage = 1,
  historyPageSize = 10,
  historyTotal,
  historyLoading = false,
  characters = [],
  runningJobId = null,
  cancelling = false,
  onCancel,
  onSelectHistory,
  onHistoryPageChange,
  onHistoryPageSizeChange,
}: SimResultsProps) {
  const [copyFeedback, setCopyFeedback] = useState<{ kind: 'success' | 'error'; text: string } | null>(null);
  const [nowSec, setNowSec] = useState<number>(() => Math.floor(Date.now() / 1000));
  const [localPage, setLocalPage] = useState(1);
  const [localPageSize, setLocalPageSize] = useState(10);
  const copyTimerRef = useRef<number | null>(null);

  const isActive = Boolean(job && (job.status === 'queued' || job.status === 'running'));
  const hasOtherRunningJob = Boolean(runningJobId && job?.id !== runningJobId);

  const serverPaged = typeof onHistoryPageChange === 'function' && historyTotal !== undefined;
  const effectivePageSize = serverPaged ? historyPageSize : localPageSize;
  const totalHistoryCount = serverPaged ? historyTotal : history.length;
  const totalPages = Math.max(1, Math.ceil(totalHistoryCount / effectivePageSize));
  const currentPage = Math.min(Math.max(1, serverPaged ? historyPage : localPage), totalPages);
  const displayedHistory = serverPaged
    ? history
    : history.slice((currentPage - 1) * effectivePageSize, currentPage * effectivePageSize);
  const rangeStart = totalHistoryCount === 0 ? 0 : (currentPage - 1) * effectivePageSize + 1;
  const rangeEnd = Math.min(totalHistoryCount, (currentPage - 1) * effectivePageSize + displayedHistory.length);

  const goToPage = (nextPage: number) => {
    const clamped = Math.min(Math.max(1, nextPage), totalPages);
    if (serverPaged) {
      onHistoryPageChange(clamped);
    } else {
      setLocalPage(clamped);
    }
  };

  const changePageSize = (nextSize: number) => {
    if (serverPaged && onHistoryPageSizeChange) {
      onHistoryPageSizeChange(nextSize);
    } else {
      setLocalPageSize(nextSize);
      setLocalPage(1);
    }
  };

  useEffect(() => {
    setCopyFeedback(null);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
      copyTimerRef.current = null;
    }
  }, [job?.id, result?.winning?.winningSimc]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (!isActive) return;
    setNowSec(Math.floor(Date.now() / 1000));
    const interval = window.setInterval(() => {
      setNowSec(Math.floor(Date.now() / 1000));
    }, 1000);
    return () => window.clearInterval(interval);
  }, [isActive, job?.id]);

  const isHealing = result?.metric === 'hps' || result?.engine === 'qe-live';
  const metricLabel = isHealing ? 'HPS' : 'DPS';
  const swaps = result?.winning?.swaps ?? [];
  const budgetSteps = result?.winning?.budget?.steps ?? [];
  const budgetConversions = result?.winning?.budget?.conversions ?? [];
  const bagCleanup = result?.bagCleanup ?? [];
  const bagCleanupCrossCheckedSpecs = result?.bagCleanupCrossCheckedSpecs ?? [];
  const formatCleanupCategory = (cat: string): string => {
    switch (cat) {
      case 'not-equippable':
        return 'Not Equippable';
      case 'duplicate':
        return 'Lower Duplicate';
      case 'obsolete':
        return 'Prior-Season / Low ilvl';
      case 'outscaled':
        return 'Outscaled Track';
      default:
        return cat;
    }
  };
  const catalystSteps = result?.winning?.budget?.catalystSteps ?? [];
  const catalystChargesSpent = result?.winning?.budget?.catalystChargesSpent ?? 0;
  const topCandidates = result?.topCandidates ?? [];

  const copyWinningSimc = async () => {
    if (!result?.winning.winningSimc) return;
    try {
      if (!navigator.clipboard?.writeText) {
        setCopyFeedback({
          kind: 'error',
          text: 'Clipboard API unavailable. Select and copy from the winning .simc box below.',
        });
        return;
      }
      await navigator.clipboard.writeText(result.winning.winningSimc);
      setCopyFeedback({
        kind: 'success',
        text: 'Copied winning loadout .simc to clipboard.',
      });
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      copyTimerRef.current = window.setTimeout(() => setCopyFeedback(null), 3000);
    } catch {
      setCopyFeedback({
        kind: 'error',
        text: 'Clipboard write was blocked. Select and copy from the winning .simc box below.',
      });
    }
  };

  return (
    <section ref={sectionRef} className="card" aria-labelledby="sim-results-heading">
      <h2 id="sim-results-heading">Local Simulation Results</h2>

      {hasOtherRunningJob && runningJobId && (
        <div className="banner info" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
          <span>A simulation is currently running in the background while you view a past result.</span>
          <button type="button" onClick={() => onSelectHistory(runningJobId)}>
            Return to Running Simulation
          </button>
        </div>
      )}

      {job && (
        <div>
          <div className="actions-bar" style={{ justifyContent: 'space-between' }}>
            <div>
              <strong>
                {(() => {
                  const classId = resolveJobClassId(job, characters);
                  return (
                    <span className={classId ? `class-${classId}` : undefined}>
                      {job.characterName}
                    </span>
                  );
                })()}{' '}
                ({job.specName}) — {job.upgradeMode}
              </strong>{' '}
              <span className={`pill ${job.status === 'completed' ? 'ok' : job.status === 'failed' || job.status === 'cancelled' ? 'err' : 'warn'}`}>
                {job.status}
              </span>
            </div>
            {isActive && (
              <button
                type="button"
                className="danger"
                disabled={cancelling}
                onClick={() => onCancel(job.id)}
              >
                {cancelling ? 'Cancelling…' : 'Cancel Simulation'}
              </button>
            )}
          </div>

          {isActive && (
            <div>
              <div className="small-muted">
                Stage: {job.stage || 'starting'} ({job.progressPct}%)
                {job.totalCombinations > 0 ? ` · ${job.totalCombinations} combinations` : ''}
                {job.createdAt > 0 ? ` · Elapsed: ${formatDurationSeconds(nowSec - job.createdAt)}` : ''}
              </div>
              <div
                className="progress-bar"
                role="progressbar"
                aria-label="Simulation progress"
                aria-valuenow={job.progressPct}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuetext={`${job.stage || 'starting'}, ${job.progressPct}%`}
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

          {result.warnings && result.warnings.length > 0 && (
            <div role="status" aria-live="polite">
              {result.warnings.map((w, i) => (
                <div key={i} className="banner warn">
                  {w}
                </div>
              ))}
            </div>
          )}

          <dl className="stat-strip">
            <div className="stat-box">
              <dt className="label">Baseline {metricLabel}</dt>
              <dd className="value">{Math.round(result.baselineDps).toLocaleString()}</dd>
            </div>
            <div className="stat-box">
              <dt className="label">Best Loadout {metricLabel}</dt>
              <dd className="value">{Math.round(result.winning.meanDps).toLocaleString()}</dd>
            </div>
            <div className="stat-box">
              <dt className="label">{metricLabel} Gain</dt>
              <dd className={`value ${result.winning.dpsDelta >= 0 ? 'delta-pos' : 'delta-neg'}`}>
                {result.winning.dpsDelta >= 0 ? '+' : ''}
                {Math.round(result.winning.dpsDelta).toLocaleString()} (
                {result.winning.dpsDeltaPct >= 0 ? '+' : ''}
                {result.winning.dpsDeltaPct.toFixed(2)}%)
              </dd>
            </div>
            <div className="stat-box">
              <dt className="label">Upgrade Gold Cost</dt>
              <dd className="value">{result.winning.budget.totalGoldCost.toLocaleString()}g</dd>
            </div>
            {catalystChargesSpent > 0 && (
              <div className="stat-box">
                <dt className="label">Catalyst Charges</dt>
                <dd className="value">{catalystChargesSpent}</dd>
              </div>
            )}
            <div className="stat-box">
              <dt className="label">Simulated Combos</dt>
              <dd className="value">{result.totalCombinations}</dd>
            </div>
            {result.durationMs > 0 && (
              <div className="stat-box">
                <dt className="label">Runtime</dt>
                <dd className="value">
                  {result.durationMs < 1000
                    ? `${result.durationMs}ms`
                    : formatDurationSeconds(result.durationMs / 1000)}
                </dd>
              </div>
            )}
          </dl>

          <h3 id="recommended-swaps-heading">Recommended Gear Swaps &amp; Upgrades</h3>
          {swaps.length === 0 ? (
            <p className="small-muted">Your currently equipped gear is already optimal for this mode!</p>
          ) : (
            <div className="table-wrap" tabIndex={0} role="region" aria-labelledby="recommended-swaps-heading">
              <table>
                <caption className="sr-only">Recommended gear swaps and upgrades</caption>
                <thead>
                  <tr>
                    <th scope="col">Slot</th>
                    <th scope="col">Current</th>
                    <th scope="col">Recommended</th>
                    <th scope="col">Action</th>
                  </tr>
                </thead>
                <tbody>
                  {swaps.map((sw, idx) => (
                    <tr key={`${sw.slotName}-${idx}`}>
                      <th scope="row" style={{ fontWeight: 600, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                        {sw.slotName}
                      </th>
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
              <h3 id="catalyst-steps-heading">
                Matrix Catalyst Conversions ({catalystSteps.length} charge{catalystSteps.length === 1 ? '' : 's'})
              </h3>
              <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
                Midnight Season 2 Matrix Catalyst preserves the original item&apos;s secondary stats,
                tertiary stats, gems, and enchants.
              </p>
              <div className="table-wrap" tabIndex={0} role="region" aria-labelledby="catalyst-steps-heading">
                <table>
                  <caption className="sr-only">Matrix Catalyst conversions</caption>
                  <thead>
                    <tr>
                      <th scope="col">Slot</th>
                      <th scope="col">Source Item</th>
                      <th scope="col">Resulting Tier Piece</th>
                      <th scope="col">Track</th>
                      <th scope="col">ilvl</th>
                    </tr>
                  </thead>
                  <tbody>
                    {catalystSteps.map((cs, idx) => (
                      <tr key={`${cs.instanceId}-${idx}`}>
                        <th scope="row" style={{ fontWeight: 600, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                          {cs.slotName}
                        </th>
                        <td>{cs.fromItemName}</td>
                        <td>
                          <strong>{cs.toItemName}</strong>
                          {cs.forAppearance && (
                            <div className="small-muted">
                              {cs.inBags
                                ? 'Tier appearance in bags (after 4-piece)'
                                : 'Tier appearance (after 4-piece)'}
                            </div>
                          )}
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
              <h3 id="upgrade-list-heading">Upgrade Shopping List</h3>
              {(result.winning.budget?.fodderCrestsSaved ?? 0) > 0 && (
                <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
                  Saved <strong>{result.winning.budget.fodderCrestsSaved}</strong> higher-tier crests via bag/2H fodder.
                </p>
              )}
              <div className="table-wrap" tabIndex={0} role="region" aria-labelledby="upgrade-list-heading">
                <table>
                  <caption className="sr-only">Upgrade shopping list</caption>
                  <thead>
                    <tr>
                      <th scope="col">Slot</th>
                      <th scope="col">Item</th>
                      <th scope="col">Track</th>
                      <th scope="col">ilvl</th>
                      <th scope="col">Crests</th>
                      <th scope="col">Gold</th>
                    </tr>
                  </thead>
                  <tbody>
                    {budgetSteps.map((st, idx) => (
                      <tr key={`${st.instanceId}-${idx}`}>
                        <th scope="row" style={{ fontWeight: 600, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                          {st.slotName}
                          {st.isAppearance ? (
                            <div className="small-muted">(tier appearance)</div>
                          ) : st.isProactiveFodder ? (
                            <div className="small-muted">(proactive fodder)</div>
                          ) : st.isBootstrap ? (
                            <div className="small-muted">(bag fodder)</div>
                          ) : null}
                        </th>
                        <td>
                          {st.itemName}
                          {st.isAppearance ? (
                            <div className="small-muted">
                              Upgrade in bags for tier appearance &amp; {st.toItemLevel} slot discount (not equipped)
                            </div>
                          ) : st.isProactiveFodder ? (
                            <div className="small-muted">
                              Upgrade in bags to raise slot discount to {st.toItemLevel} for future drops (not equipped)
                            </div>
                          ) : st.isBootstrap ? (
                            <div className="small-muted">
                              Upgrade first to unlock {st.toItemLevel} slot discount (not equipped)
                            </div>
                          ) : null}
                        </td>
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
              <h3 id="top-loadouts-heading">Top Simulated Loadouts ({topCandidates.length})</h3>
              <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
                {isHealing
                  ? 'Runner-up loadouts close in HPS may be cheaper in gold, crests, or Catalyst charges.'
                  : 'Runner-up combinations within your target error (~0.2%) are statistically tied and may be cheaper in gold, crests, or Catalyst charges.'}
              </p>
              <div className="table-wrap" tabIndex={0} role="region" aria-labelledby="top-loadouts-heading">
                <table>
                  <caption className="sr-only">Top simulated loadouts comparison</caption>
                  <thead>
                    <tr>
                      <th scope="col">Rank</th>
                      <th scope="col">{metricLabel}</th>
                      <th scope="col">vs Baseline</th>
                      <th scope="col">vs #1</th>
                      <th scope="col">Cost</th>
                      <th scope="col">Changes vs Equipped</th>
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
                          <th scope="row" style={{ fontWeight: 700, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                            #{idx + 1}
                            {cand.candidateId === 'baseline' && (
                              <div className="small-muted">Baseline</div>
                            )}
                          </th>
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

          {bagCleanup.length > 0 && (
            <details className="disclosure" style={{ marginTop: 14 }}>
              <summary>
                Bag Cleanup — Safe to Vendor / Disenchant ({bagCleanup.length} item
                {bagCleanup.length === 1 ? '' : 's'})
              </summary>
              <div className="disclosure-body">
                <p className="small-muted" style={{ marginTop: 0, marginBottom: 8 }}>
                  Complete the Upgrade Shopping List &amp; Catalyst steps above first. Automatically
                  protects all top-10 loadouts, needed bag/2H fodder, missing Hero/Mythic tier
                  appearances, 4-piece pivot pieces, and weapons, trinkets &amp; stat-flex jewelry for{' '}
                  <strong>all specs of your class</strong>.
                  {bagCleanupCrossCheckedSpecs.length > 0 && (
                    <>
                      {' '}
                      Also cross-checked against recent sims:{' '}
                      <strong>{bagCleanupCrossCheckedSpecs.join(', ')}</strong>.
                    </>
                  )}
                </p>
                <div className="table-wrap" tabIndex={0} role="region" aria-label="Bag cleanup recommendations">
                  <table>
                    <caption className="sr-only">Bag items safe to clear</caption>
                    <thead>
                      <tr>
                        <th scope="col">Slot</th>
                        <th scope="col">Item</th>
                        <th scope="col">ilvl / Track</th>
                        <th scope="col">Category</th>
                        <th scope="col">Why Safe to Clear</th>
                      </tr>
                    </thead>
                    <tbody>
                      {bagCleanup.map((item, idx) => (
                        <tr key={`${item.instanceId}-${idx}`}>
                          <th scope="row" style={{ fontWeight: 600, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                            {item.slotName}
                          </th>
                          <td>{item.itemName}</td>
                          <td>
                            {item.itemLevel}
                            {item.trackName ? ` (${item.trackName})` : ''}
                          </td>
                          <td>
                            <span className="pill warn">{formatCleanupCategory(item.category)}</span>
                          </td>
                          <td className="small-muted">{item.reason}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            </details>
          )}

          {result.winning.winningSimc && (
            <div style={{ marginTop: 14 }}>
              <div className="actions-bar">
                <button type="button" onClick={copyWinningSimc}>
                  {copyFeedback?.kind === 'success' ? 'Copied Winning .simc!' : 'Copy Winning Loadout .simc'}
                </button>
              </div>
              {copyFeedback && (
                <div
                  className={`banner ${copyFeedback.kind === 'error' ? 'error' : 'success'}`}
                  role={copyFeedback.kind === 'error' ? 'alert' : 'status'}
                >
                  {copyFeedback.text}
                </div>
              )}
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

      {(totalHistoryCount > 0 || history.length > 0) && (
        <div style={{ marginTop: 18 }}>
          <h3 id="sim-history-heading">Recent Local Simulations</h3>
          <div
            className="table-wrap"
            tabIndex={0}
            role="region"
            aria-labelledby="sim-history-heading"
            aria-busy={historyLoading}
          >
            <table>
              <caption className="sr-only">Recent local simulations</caption>
              <thead>
                <tr>
                  <th scope="col">Character</th>
                  <th scope="col">Mode</th>
                  <th scope="col">Status</th>
                  <th scope="col">Combos</th>
                  <th scope="col">Date</th>
                  <th scope="col">
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {displayedHistory.map((h) => {
                  const isViewed = job?.id === h.id;
                  const shortId = h.id.slice(0, 6);
                  const classId = resolveJobClassId(h, characters);
                  const runTimestamp = h.completedAt && h.completedAt > 0 ? h.completedAt : h.createdAt;
                  return (
                    <tr
                      key={h.id}
                      className={isViewed ? 'history-active' : undefined}
                      aria-current={isViewed ? 'true' : undefined}
                    >
                      <th scope="row" style={{ fontWeight: 600, color: 'var(--text)', textTransform: 'none', fontSize: '0.86rem' }}>
                        <span className={classId ? `class-${classId}` : undefined}>
                          {h.characterName}
                        </span>
                        -{h.realmSlug} ({h.specName})
                      </th>
                      <td>{h.upgradeMode}</td>
                      <td>{h.status}</td>
                      <td>{h.totalCombinations}</td>
                      <td style={{ whiteSpace: 'nowrap' }}>
                        {runTimestamp > 0 ? (
                          <time
                            dateTime={new Date(runTimestamp * 1000).toISOString()}
                            title={new Date(runTimestamp * 1000).toLocaleString()}
                          >
                            {formatShortDateTime(runTimestamp)}
                          </time>
                        ) : (
                          '—'
                        )}
                      </td>
                      <td>
                        <button
                          type="button"
                          aria-label={`View ${h.upgradeMode} simulation for ${h.characterName} (${h.specName}, #${shortId})`}
                          onClick={() => onSelectHistory(h.id)}
                        >
                          {isViewed ? 'Viewing' : 'View'}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          <nav className="pagination-bar" aria-label="Recent local simulations pagination">
            <span className="small-muted" role="status" aria-live="polite">
              Showing <strong>{rangeStart}–{rangeEnd}</strong> of <strong>{totalHistoryCount}</strong>
              {historyLoading ? ' · Loading…' : ''}
            </span>
            <div className="pagination-controls">
              <label htmlFor="sim-history-page-size" className="small-muted">
                Per page
              </label>
              <select
                id="sim-history-page-size"
                value={effectivePageSize}
                disabled={historyLoading}
                onChange={(e) => changePageSize(Number(e.target.value))}
              >
                {HISTORY_PAGE_SIZE_OPTIONS.map((size) => (
                  <option key={size} value={size}>
                    {size}
                  </option>
                ))}
              </select>
              <button
                type="button"
                disabled={historyLoading || currentPage <= 1}
                onClick={() => goToPage(currentPage - 1)}
              >
                Previous
              </button>
              <span className="small-muted">
                Page <strong>{currentPage}</strong> of <strong>{totalPages}</strong>
              </span>
              <button
                type="button"
                disabled={historyLoading || currentPage >= totalPages}
                onClick={() => goToPage(currentPage + 1)}
              >
                Next
              </button>
            </div>
          </nav>
        </div>
      )}
    </section>
  );
}
