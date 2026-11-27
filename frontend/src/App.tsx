import { useEffect, useRef, useState } from 'react';
import { api, ApiClientError } from './api/client';
import { CharacterOverview } from './components/CharacterOverview';
import { ProfileLoader } from './components/ProfileLoader';
import { RaidbotsExport } from './components/RaidbotsExport';
import { SimConfigurator } from './components/SimConfigurator';
import { SimResults } from './components/SimResults';
import type {
  CatalystOptions,
  CharacterProfile,
  HealthResponse,
  OptimizationResult,
  SeasonRules,
  SimJob,
  SimSettings,
  UpgradeMode,
  UserCharactersResponse,
} from './types/api';

const DEFAULT_CATALYST: CatalystOptions = {
  enabled: false,
  minTrack: 'Hero',
  maxCharges: 0,
  allowedSlots: [1, 3, 5, 10, 7],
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

export function App() {
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [rules, setRules] = useState<SeasonRules | null>(null);

  const [loadingUser, setLoadingUser] = useState(false);
  const [userError, setUserError] = useState<string | null>(null);
  const [userData, setUserData] = useState<UserCharactersResponse | null>(null);

  const [selectedChar, setSelectedChar] = useState<CharacterProfile | null>(null);
  const [switchingSpec, setSwitchingSpec] = useState(false);
  const [prepareError, setPrepareError] = useState<string | null>(null);
  const [rawSimc, setRawSimc] = useState('');
  const [warbandDiscounts, setWarbandDiscounts] = useState<Record<string, boolean>>({});
  const [excludedIds, setExcludedIds] = useState<Set<string>>(new Set());

  const [upgradeMode, setUpgradeMode] = useState<UpgradeMode>('existing');
  const [simSettings, setSimSettings] = useState<SimSettings>(DEFAULT_SETTINGS);
  const [catalystOptions, setCatalystOptions] = useState<CatalystOptions>(DEFAULT_CATALYST);
  const [availableCatalystCharges, setAvailableCatalystCharges] = useState<number>(0);

  const [submittingSim, setSubmittingSim] = useState(false);
  const [simError, setSimError] = useState<string | null>(null);
  const [activeJob, setActiveJob] = useState<SimJob | null>(null);
  const [activeResult, setActiveResult] = useState<OptimizationResult | null>(null);
  const [history, setHistory] = useState<SimJob[]>([]);

  const prepareAbortRef = useRef<AbortController | null>(null);
  const prepareSeqRef = useRef(0);
  const historyAbortRef = useRef<AbortController | null>(null);
  const historySeqRef = useRef(0);

  useEffect(() => {
    api.getHealth().then(setHealth).catch(() => setHealth({ status: 'degraded', dbOk: false, simcOk: false }));
    api.getUpgradeRules().then(setRules).catch(() => {});
    api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
    return () => {
      prepareAbortRef.current?.abort();
      historyAbortRef.current?.abort();
    };
  }, []);

  // Poll active simulation job sequentially while queued or running so overlapping requests
  // can never overwrite a completed status with a stale "running" response.
  const activeJobId = activeJob?.id ?? null;
  const activeJobStatus = activeJob?.status ?? null;

  useEffect(() => {
    if (!activeJobId || (activeJobStatus !== 'queued' && activeJobStatus !== 'running')) {
      return;
    }

    let cancelled = false;
    let timerId: number | null = null;

    const poll = async () => {
      try {
        const detail = await api.getSim(activeJobId);
        if (cancelled) return;

        setActiveJob((prev) => {
          if (prev && prev.id === detail.job.id) {
            const prevDone = prev.status !== 'queued' && prev.status !== 'running';
            const nextRunning = detail.job.status === 'queued' || detail.job.status === 'running';
            if (prevDone && nextRunning) {
              return prev;
            }
          }
          return detail.job;
        });

        setHistory((prev) => {
          const exists = prev.some((h) => h.id === detail.job.id);
          if (!exists) return [detail.job, ...prev];
          return prev.map((h) => (h.id === detail.job.id ? detail.job : h));
        });

        if (detail.result) {
          setActiveResult(detail.result);
        }

        if (detail.job.status !== 'queued' && detail.job.status !== 'running') {
          api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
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
  }, [activeJobId, activeJobStatus]);

  const isAbortError = (err: unknown): boolean =>
    err instanceof DOMException && err.name === 'AbortError';

  const handleFetchUser = async (username: string, sessionCookie: string) => {
    prepareAbortRef.current?.abort();
    prepareSeqRef.current += 1;
    setLoadingUser(true);
    setUserError(null);
    setPrepareError(null);
    setSimError(null);
    setSelectedChar(null);
    setRawSimc('');
    try {
      const resp = await api.fetchWowthingUser(username, sessionCookie);
      setUserData(resp);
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
      // Reset maxCharges to the newly selected character's live balance so alt switches never leak what-if charges.
      setCatalystOptions((prev) => ({
        ...prev,
        maxCharges: charges,
      }));
      setSimSettings((prev) => ({
        ...prev,
        engine: prepared.character.role === 'heal' ? 'qe-live' : 'simc',
      }));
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

  const isRunning = activeJob !== null && (activeJob.status === 'queued' || activeJob.status === 'running');

  const handleRunSim = async () => {
    if (!selectedChar || submittingSim || isRunning) return;
    setSubmittingSim(true);
    setSimError(null);
    try {
      const { job } = await api.createSim({
        character: selectedChar,
        mode: upgradeMode,
        settings: simSettings,
        catalyst: catalystOptions,
        excludedInstanceIds: Array.from(excludedIds),
      });
      setActiveJob(job);
      setActiveResult(null);
      api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
    } catch (err) {
      setSimError(err instanceof ApiClientError ? err.message : 'Failed to start simulation.');
    } finally {
      setSubmittingSim(false);
    }
  };

  const handleCancelSim = async (id: string) => {
    try {
      await api.cancelSim(id);
      const detail = await api.getSim(id);
      setActiveJob(detail.job);
      api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
    } catch {
      // Ignore cancel race if already completed.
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
      setHistory((prev) => prev.map((h) => (h.id === detail.job.id ? detail.job : h)));
    } catch (err) {
      if (isAbortError(err)) return;
      // Ignore missing history record.
    }
  };

  return (
    <div className="app-shell">
      <header className="app-header">
        <div className="brand">
          <h1>WoWthing SimC</h1>
          <p>Export raw .simc for Raidbots or optimize gear &amp; upgrades locally with SimulationCraft</p>
        </div>
        <div className="health-pills">
          <span className={`pill ${health?.dbOk ? 'ok' : 'err'}`}>
            SQLite: {health ? (health.dbOk ? 'Connected' : 'Error') : '…'}
          </span>
          <span className={`pill ${health?.simcOk ? 'ok' : 'warn'}`} title={health?.simcVersion || health?.simcError}>
            SimC: {health ? (health.simcOk ? 'Ready' : 'Not Installed') : '…'}
          </span>
          <span
            className={`pill ${health?.qeOk ? 'ok' : 'warn'}`}
            title={health?.qeVersion || 'QE Live healing engine is bundled in Docker'}
          >
            QE Live: {health ? (health.qeOk ? 'Ready' : 'Unavailable') : '…'}
          </span>
          <span
            className={`pill ${health?.armoryOk ? 'ok' : 'warn'}`}
            title={
              health?.armoryOk
                ? 'Live WoW Armory API connected (preferred talent source)'
                : 'Set BNET_CLIENT_ID and BNET_CLIENT_SECRET in .env to fetch live talents directly from WoW Armory'
            }
          >
            Armory: {health ? (health.armoryOk ? 'Connected' : 'Optional') : '…'}
          </span>
        </div>
      </header>

      <ProfileLoader
        loading={loadingUser}
        error={userError}
        userData={userData}
        selectedCharId={selectedChar?.id ?? null}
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
            <RaidbotsExport characterName={selectedChar.name} rawSimc={rawSimc} />

            <SimConfigurator
              characterRole={selectedChar.role}
              mode={upgradeMode}
              settings={simSettings}
              catalyst={catalystOptions}
              availableCatalystCharges={availableCatalystCharges}
              simcAvailable={Boolean(health?.simcOk)}
              qeAvailable={Boolean(health?.qeOk)}
              running={isRunning || submittingSim}
              error={simError}
              onModeChange={setUpgradeMode}
              onSettingsChange={setSimSettings}
              onCatalystChange={setCatalystOptions}
              onRunSim={handleRunSim}
            />
          </div>
        </>
      )}

      {(activeJob || history.length > 0) && (
        <SimResults
          job={activeJob}
          result={activeResult}
          history={history}
          onCancel={handleCancelSim}
          onSelectHistory={handleSelectHistory}
        />
      )}
    </div>
  );
}

