import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiClientError } from './api/client';
import { CharacterOverview } from './components/CharacterOverview';
import { ProfileLoader } from './components/ProfileLoader';
import { RaidbotsExport } from './components/RaidbotsExport';
import { SimConfigurator } from './components/SimConfigurator';
import { SimResults } from './components/SimResults';
import type {
  BagFodderOptions,
  CatalystOptions,
  CharacterProfile,
  HealthResponse,
  OptimizationResult,
  SeasonRules,
  SimJob,
  SimSettings,
  TierAppearanceOptions,
  UpgradeMode,
  UserCharactersResponse,
} from './types/api';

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

const DEFAULT_SETTINGS: SimSettings = {
  engine: 'simc',
  contentType: 'Raid',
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
};

function isJobActive(job: SimJob | null): boolean {
  return job !== null && (job.status === 'queued' || job.status === 'running');
}

export function App() {
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [rules, setRules] = useState<SeasonRules | null>(null);

  const [loadingUser, setLoadingUser] = useState(false);
  const [userError, setUserError] = useState<string | null>(null);
  const [userData, setUserData] = useState<UserCharactersResponse | null>(null);

  const [selectedChar, setSelectedChar] = useState<CharacterProfile | null>(null);
  const [pendingCharId, setPendingCharId] = useState<number | null>(null);
  const [switchingSpec, setSwitchingSpec] = useState(false);
  const [prepareError, setPrepareError] = useState<string | null>(null);
  const [rawSimc, setRawSimc] = useState('');
  const [warbandDiscounts, setWarbandDiscounts] = useState<Record<string, boolean>>({});
  const [excludedIds, setExcludedIds] = useState<Set<string>>(new Set());

  const [upgradeMode, setUpgradeMode] = useState<UpgradeMode>('existing');
  const [simSettings, setSimSettings] = useState<SimSettings>(DEFAULT_SETTINGS);
  const [catalystOptions, setCatalystOptions] = useState<CatalystOptions>(DEFAULT_CATALYST);
  const [tierAppearanceOptions, setTierAppearanceOptions] =
    useState<TierAppearanceOptions>(DEFAULT_TIER_APPEARANCE);
  const [bagFodderOptions, setBagFodderOptions] =
    useState<BagFodderOptions>(DEFAULT_BAG_FODDER);
  const [availableCatalystCharges, setAvailableCatalystCharges] = useState<number>(0);

  const [submittingSim, setSubmittingSim] = useState(false);
  const [cancellingJobId, setCancellingJobId] = useState<string | null>(null);
  const [simError, setSimError] = useState<string | null>(null);
  const [runningJobId, setRunningJobId] = useState<string | null>(null);
  const [activeJob, setActiveJob] = useState<SimJob | null>(null);
  const [activeResult, setActiveResult] = useState<OptimizationResult | null>(null);
  const [history, setHistory] = useState<SimJob[]>([]);
  const [historyPage, setHistoryPage] = useState(1);
  const [historyPageSize, setHistoryPageSize] = useState(10);
  const [historyTotal, setHistoryTotal] = useState<number | undefined>(undefined);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [statusAnnouncement, setStatusAnnouncement] = useState('');

  const prepareAbortRef = useRef<AbortController | null>(null);
  const prepareSeqRef = useRef(0);
  const historyAbortRef = useRef<AbortController | null>(null);
  const historySeqRef = useRef(0);
  const historyListAbortRef = useRef<AbortController | null>(null);
  const historyListSeqRef = useRef(0);
  const historyPageRef = useRef(1);
  const historyPageSizeRef = useRef(10);
  const resultsRef = useRef<HTMLElement | null>(null);
  const activeJobIdRef = useRef<string | null>(null);

  useEffect(() => {
    activeJobIdRef.current = activeJob?.id ?? null;
  }, [activeJob?.id]);

  useEffect(() => {
    historyPageRef.current = historyPage;
  }, [historyPage]);

  useEffect(() => {
    historyPageSizeRef.current = historyPageSize;
  }, [historyPageSize]);

  const loadHistoryPage = useCallback(async (page: number, pageSize: number, detectLive = false) => {
    historyListAbortRef.current?.abort();
    const controller = new AbortController();
    historyListAbortRef.current = controller;
    const seq = ++historyListSeqRef.current;

    setHistoryLoading(true);
    try {
      const r = await api.listSims({ page, pageSize, signal: controller.signal });
      if (seq !== historyListSeqRef.current) return;
      setHistory(r.jobs);
      setHistoryTotal(r.total);
      setHistoryPage(r.page ?? page);
      setHistoryPageSize(r.pageSize ?? pageSize);
      if (detectLive) {
        const live = r.jobs.find((j) => isJobActive(j));
        if (live) {
          setRunningJobId(live.id);
        }
      }
    } catch (err) {
      if (isAbortError(err)) return;
    } finally {
      if (seq === historyListSeqRef.current) {
        setHistoryLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    api.getHealth().then(setHealth).catch(() => setHealth({ status: 'degraded', dbOk: false, simcOk: false }));
    api.getUpgradeRules().then(setRules).catch(() => {});
    void loadHistoryPage(1, 10, true);
    return () => {
      prepareAbortRef.current?.abort();
      historyAbortRef.current?.abort();
      historyListAbortRef.current?.abort();
    };
  }, [loadHistoryPage]);

  // Poll the actively running simulation independently of whichever historical result the user is viewing,
  // so clicking "View" on an older simulation never detaches live progress tracking or unlocks duplicate sims.
  useEffect(() => {
    if (!runningJobId) {
      return;
    }

    let cancelled = false;
    let timerId: number | null = null;

    const poll = async () => {
      try {
        const detail = await api.getSim(runningJobId);
        if (cancelled) return;

        setHistory((prev) => {
          const exists = prev.some((h) => h.id === detail.job.id);
          if (exists) {
            return prev.map((h) => (h.id === detail.job.id ? detail.job : h));
          }
          if (historyPageRef.current === 1) {
            return [detail.job, ...prev].slice(0, historyPageSizeRef.current);
          }
          return prev;
        });

        if (activeJobIdRef.current === detail.job.id) {
          setActiveJob((prev) => {
            if (prev && prev.id === detail.job.id) {
              const prevDone = !isJobActive(prev);
              const nextRunning = isJobActive(detail.job);
              if (prevDone && nextRunning) {
                return prev;
              }
            }
            return detail.job;
          });
          if (detail.result) {
            setActiveResult(detail.result);
          }
        }

        if (!isJobActive(detail.job)) {
          setRunningJobId(null);
          setStatusAnnouncement(
            detail.job.status === 'completed'
              ? `Simulation completed for ${detail.job.characterName} (${detail.job.specName}).`
              : detail.job.status === 'cancelled'
              ? `Simulation cancelled for ${detail.job.characterName}.`
              : `Simulation failed for ${detail.job.characterName}: ${detail.job.errorMessage || 'unknown error'}.`
          );
          void loadHistoryPage(historyPageRef.current, historyPageSizeRef.current);
          return;
        }
      } catch {
        // Keep polling transiently if backend is busy.
      }

      if (!cancelled) {
        timerId = window.setTimeout(poll, 1000);
      }
    };

    timerId = window.setTimeout(poll, 1000);
    return () => {
      cancelled = true;
      if (timerId !== null) {
        window.clearTimeout(timerId);
      }
    };
  }, [runningJobId, loadHistoryPage]);

  const isAbortError = (err: unknown): boolean =>
    err instanceof DOMException && err.name === 'AbortError';

  const scrollToResults = () => {
    window.requestAnimationFrame(() => {
      resultsRef.current?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
    });
  };

  const handleFetchUser = async (username: string, sessionCookie: string) => {
    prepareAbortRef.current?.abort();
    prepareSeqRef.current += 1;
    setLoadingUser(true);
    setUserError(null);
    setPrepareError(null);
    setSimError(null);
    setSelectedChar(null);
    setPendingCharId(null);
    setRawSimc('');
    setExcludedIds(new Set());
    setWarbandDiscounts({});
    setAvailableCatalystCharges(0);
    setCatalystOptions(DEFAULT_CATALYST);
    try {
      const resp = await api.fetchWowthingUser(username, sessionCookie);
      setUserData(resp);
      setStatusAnnouncement(`Loaded ${resp.characters.length} characters for ${resp.username}.`);
      if (resp.characters.length === 1) {
        await handleSelectCharacter(resp.characters[0]);
      }
    } catch (err) {
      if (isAbortError(err)) return;
      setUserData(null);
      setUserError(err instanceof ApiClientError ? err.message : 'Failed to fetch wowthing.org profile.');
    } finally {
      setLoadingUser(false);
    }
  };

  const handleSelectCharacter = async (char: CharacterProfile) => {
    prepareAbortRef.current?.abort();
    const controller = new AbortController();
    prepareAbortRef.current = controller;
    const seq = ++prepareSeqRef.current;

    setExcludedIds(new Set());
    setPrepareError(null);
    setSimError(null);
    setPendingCharId(char.id);
    setSwitchingSpec(true);
    try {
      const prepared = await api.prepareCharacter(char, undefined, controller.signal);
      if (seq !== prepareSeqRef.current) return;
      setSelectedChar(prepared.character);
      setRawSimc(prepared.rawSimc);
      setWarbandDiscounts(prepared.warbandDiscounts);
      const charges =
        prepared.availableCatalystCharges ??
        prepared.character.currencies[String(rules?.catalystCurrencyId ?? 3465)]?.quantity ??
        0;
      setAvailableCatalystCharges(charges);
      // Reset maxCharges to the newly selected character's live balance, and disable Catalyst
      // automatically when switching onto a 0-charge alt so UI state and submitted charges stay in sync.
      setCatalystOptions((prev) => ({
        ...prev,
        enabled: charges > 0 ? prev.enabled : false,
        maxCharges: charges,
      }));
      setSimSettings((prev) => ({
        ...prev,
        engine: prepared.character.role === 'heal' ? 'qe-live' : 'simc',
      }));
      setStatusAnnouncement(
        `Prepared ${prepared.character.name} (${prepared.character.specName} ${prepared.character.className}).`
      );
    } catch (err) {
      if (isAbortError(err) || seq !== prepareSeqRef.current) return;
      const msg = err instanceof ApiClientError ? err.message : 'Failed to prepare character SimC.';
      if (selectedChar) {
        setPrepareError(msg);
      } else {
        setUserError(msg);
      }
    } finally {
      if (seq === prepareSeqRef.current) {
        setSwitchingSpec(false);
        setPendingCharId(null);
      }
    }
  };

  const handleSelectSpec = async (specId: number) => {
    if (!selectedChar || specId === selectedChar.activeSpecId) return;
    prepareAbortRef.current?.abort();
    const controller = new AbortController();
    prepareAbortRef.current = controller;
    const seq = ++prepareSeqRef.current;

    setPrepareError(null);
    setSimError(null);
    setSwitchingSpec(true);
    try {
      const prepared = await api.prepareCharacter(selectedChar, specId, controller.signal);
      if (seq !== prepareSeqRef.current) return;
      setSelectedChar(prepared.character);
      setRawSimc(prepared.rawSimc);
      setWarbandDiscounts(prepared.warbandDiscounts);
      const charges =
        prepared.availableCatalystCharges ??
        prepared.character.currencies[String(rules?.catalystCurrencyId ?? 3465)]?.quantity ??
        0;
      setAvailableCatalystCharges(charges);
      setSimSettings((prev) => ({
        ...prev,
        engine: prepared.character.role === 'heal' ? 'qe-live' : 'simc',
      }));
      setStatusAnnouncement(`Switched ${prepared.character.name} to ${prepared.character.specName}.`);
    } catch (err) {
      if (isAbortError(err) || seq !== prepareSeqRef.current) return;
      setPrepareError(err instanceof ApiClientError ? err.message : 'Failed to switch specialization build.');
    } finally {
      if (seq === prepareSeqRef.current) {
        setSwitchingSpec(false);
      }
    }
  };

  const handleToggleBagItem = (instanceId: string) => {
    setExcludedIds((prev) => {
      const next = new Set(prev);
      if (next.has(instanceId)) {
        next.delete(instanceId);
      } else {
        next.add(instanceId);
      }
      return next;
    });
  };

  const isRunning = runningJobId !== null || isJobActive(activeJob);

  const handleRunSim = async () => {
    if (!selectedChar || submittingSim || isRunning || switchingSpec) return;
    setSubmittingSim(true);
    setSimError(null);
    try {
      const { job } = await api.createSim({
        character: selectedChar,
        mode: upgradeMode,
        settings: simSettings,
        catalyst: catalystOptions,
        tierAppearance: tierAppearanceOptions,
        bagFodder: bagFodderOptions,
        excludedInstanceIds: Array.from(excludedIds),
      });
      setActiveJob(job);
      setActiveResult(null);
      if (isJobActive(job)) {
        setRunningJobId(job.id);
      }
      setStatusAnnouncement(`Started local simulation for ${job.characterName} (${job.specName}).`);
      scrollToResults();
      void loadHistoryPage(1, historyPageSizeRef.current);
    } catch (err) {
      setSimError(err instanceof ApiClientError ? err.message : 'Failed to start simulation.');
    } finally {
      setSubmittingSim(false);
    }
  };

  const handleCancelSim = async (id: string) => {
    setCancellingJobId(id);
    setSimError(null);
    try {
      await api.cancelSim(id);
      const detail = await api.getSim(id);
      if (activeJobIdRef.current === id) {
        setActiveJob(detail.job);
      }
      if (runningJobId === id && !isJobActive(detail.job)) {
        setRunningJobId(null);
      }
      setStatusAnnouncement(`Cancelled simulation for ${detail.job.characterName}.`);
      void loadHistoryPage(historyPageRef.current, historyPageSizeRef.current);
    } catch (err) {
      setSimError(err instanceof ApiClientError ? err.message : 'Failed to cancel simulation.');
    } finally {
      setCancellingJobId(null);
    }
  };

  const handleSelectHistory = async (id: string) => {
    historyAbortRef.current?.abort();
    const controller = new AbortController();
    historyAbortRef.current = controller;
    const seq = ++historySeqRef.current;

    try {
      const detail = await api.getSim(id, controller.signal);
      if (seq !== historySeqRef.current) return;
      setActiveJob(detail.job);
      setActiveResult(detail.result ?? null);
      if (isJobActive(detail.job)) {
        setRunningJobId(detail.job.id);
      }
      setHistory((prev) => prev.map((h) => (h.id === detail.job.id ? detail.job : h)));
      setStatusAnnouncement(
        `Viewing ${detail.job.status} simulation for ${detail.job.characterName} (${detail.job.specName}).`
      );
      scrollToResults();
    } catch (err) {
      if (isAbortError(err)) return;
      setSimError('Could not load selected simulation record.');
    }
  };

  const hasHeaderDiagnostics = Boolean(health && (!health.simcOk || !health.qeOk || !health.armoryOk || !health.dbOk));

  return (
    <div className="app-shell">
      <a href="#main-content" className="skip-link">
        Skip to main content
      </a>

      <div className="sr-only" role="status" aria-live="polite" aria-atomic="true">
        {statusAnnouncement}
      </div>

      <header className="app-header">
        <div className="brand">
          <h1>WoWthing SimC</h1>
          <p>Export raw .simc for Raidbots or optimize gear &amp; upgrades locally with SimulationCraft</p>
        </div>
        <div className="health-pills" aria-label="Backend engine status">
          <span className={`pill ${!health ? 'loading' : health.dbOk ? 'ok' : 'err'}`}>
            SQLite: {health ? (health.dbOk ? 'Connected' : 'Error') : 'Checking'}
          </span>
          <span
            className={`pill ${!health ? 'loading' : health.simcOk ? 'ok' : 'warn'}`}
            title={health?.simcVersion || health?.simcError}
          >
            SimC: {health ? (health.simcOk ? 'Ready' : 'Not Installed') : 'Checking'}
          </span>
          <span
            className={`pill ${!health ? 'loading' : health.qeOk ? 'ok' : 'warn'}`}
            title={health?.qeVersion || 'QE Live healing engine is bundled in Docker'}
          >
            QE Live: {health ? (health.qeOk ? 'Ready' : 'Unavailable') : 'Checking'}
          </span>
          <span
            className={`pill ${!health ? 'loading' : health.armoryOk ? 'ok' : 'warn'}`}
            title={
              health?.armoryOk
                ? 'Live WoW Armory API connected (preferred talent source)'
                : 'Set BNET_CLIENT_ID and BNET_CLIENT_SECRET in .env to fetch live talents directly from WoW Armory'
            }
          >
            Armory: {health ? (health.armoryOk ? 'Connected' : 'Optional') : 'Checking'}
          </span>
        </div>
      </header>

      {hasHeaderDiagnostics && (
        <details className="disclosure" style={{ marginTop: 0, marginBottom: 16 }}>
          <summary>Backend engine diagnostics &amp; setup tips</summary>
          <div className="disclosure-body small-muted">
            {health && !health.dbOk && <p>SQLite error: {health.dbError || 'database unavailable'}</p>}
            {health && !health.simcOk && (
              <p>SimulationCraft: {health.simcError || 'Run via docker compose up --build to bundle simc.'}</p>
            )}
            {health && !health.qeOk && (
              <p>QE Live healing engine: bundled automatically in Docker for healer specializations.</p>
            )}
            {health && !health.armoryOk && (
              <p>
                WoW Armory (optional): set <code>BNET_CLIENT_ID</code> and <code>BNET_CLIENT_SECRET</code> in{' '}
                <code>.env</code> to pull live character talents directly from Blizzard Armory.
              </p>
            )}
          </div>
        </details>
      )}

      <main id="main-content" tabIndex={-1}>
        <ProfileLoader
          loading={loadingUser}
          error={userError}
          userData={userData}
          selectedCharId={selectedChar?.id ?? null}
          pendingCharId={pendingCharId}
          onFetchUser={handleFetchUser}
          onSelectCharacter={handleSelectCharacter}
        />

        {selectedChar && (
          <>
            {prepareError && (
              <div className="banner error" role="alert">
                {prepareError}
              </div>
            )}

            <CharacterOverview
              character={selectedChar}
              rules={rules}
              warbandDiscounts={warbandDiscounts}
              excludedIds={excludedIds}
              switchingSpec={switchingSpec}
              onToggleBagItem={handleToggleBagItem}
              onSelectSpec={handleSelectSpec}
            />

            <div className="grid-2">
              <RaidbotsExport
                characterName={selectedChar.name}
                rawSimc={rawSimc}
                disabled={switchingSpec}
              />

              <SimConfigurator
                characterRole={selectedChar.role}
                characterClassId={selectedChar.classId}
                mode={upgradeMode}
                settings={simSettings}
                catalyst={catalystOptions}
                tierAppearance={tierAppearanceOptions}
                bagFodder={bagFodderOptions}
                availableCatalystCharges={availableCatalystCharges}
                simcAvailable={Boolean(health?.simcOk)}
                qeAvailable={Boolean(health?.qeOk)}
                running={isRunning || submittingSim}
                submitting={submittingSim}
                disabled={switchingSpec}
                error={simError}
                onModeChange={setUpgradeMode}
                onSettingsChange={setSimSettings}
                onCatalystChange={setCatalystOptions}
                onTierAppearanceChange={setTierAppearanceOptions}
                onBagFodderChange={setBagFodderOptions}
                onRunSim={handleRunSim}
              />
            </div>
          </>
        )}

        {(activeJob || history.length > 0 || (historyTotal ?? 0) > 0) && (
          <SimResults
            sectionRef={resultsRef}
            job={activeJob}
            result={activeResult}
            history={history}
            historyPage={historyPage}
            historyPageSize={historyPageSize}
            historyTotal={historyTotal}
            historyLoading={historyLoading}
            characters={userData?.characters}
            runningJobId={runningJobId}
            cancelling={Boolean(activeJob && cancellingJobId === activeJob.id)}
            onCancel={handleCancelSim}
            onSelectHistory={handleSelectHistory}
            onHistoryPageChange={(nextPage) => {
              void loadHistoryPage(nextPage, historyPageSizeRef.current);
            }}
            onHistoryPageSizeChange={(nextSize) => {
              void loadHistoryPage(1, nextSize);
            }}
          />
        )}
      </main>
    </div>
  );
}
