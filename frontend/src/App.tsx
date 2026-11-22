import { useEffect, useState } from 'react';
import { api, ApiClientError } from './api/client';
import { CharacterOverview } from './components/CharacterOverview';
import { ProfileLoader } from './components/ProfileLoader';
import { RaidbotsExport } from './components/RaidbotsExport';
import { SimConfigurator } from './components/SimConfigurator';
import { SimResults } from './components/SimResults';
import type {
  CharacterProfile,
  HealthResponse,
  OptimizationResult,
  SeasonRules,
  SimJob,
  SimSettings,
  UpgradeMode,
  UserCharactersResponse,
} from './types/api';

const DEFAULT_SETTINGS: SimSettings = {
  fightStyle: 'Patchwerk',
  targets: 1,
  durationSec: 300,
  targetError: 0.25,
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
  const [rawSimc, setRawSimc] = useState('');
  const [warbandDiscounts, setWarbandDiscounts] = useState<Record<string, boolean>>({});
  const [excludedIds, setExcludedIds] = useState<Set<string>>(new Set());

  const [upgradeMode, setUpgradeMode] = useState<UpgradeMode>('existing');
  const [simSettings, setSimSettings] = useState<SimSettings>(DEFAULT_SETTINGS);

  const [activeJob, setActiveJob] = useState<SimJob | null>(null);
  const [activeResult, setActiveResult] = useState<OptimizationResult | null>(null);
  const [history, setHistory] = useState<SimJob[]>([]);

  useEffect(() => {
    api.getHealth().then(setHealth).catch(() => setHealth({ status: 'degraded', dbOk: false, simcOk: false }));
    api.getUpgradeRules().then(setRules).catch(() => {});
    api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
  }, []);

  // Poll active simulation job while queued or running.
  useEffect(() => {
    if (!activeJob || (activeJob.status !== 'queued' && activeJob.status !== 'running')) {
      return;
    }
    const timer = window.setInterval(async () => {
      try {
        const detail = await api.getSim(activeJob.id);
        setActiveJob(detail.job);
        if (detail.result) {
          setActiveResult(detail.result);
        }
        if (detail.job.status !== 'queued' && detail.job.status !== 'running') {
          api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
        }
      } catch {
        // Keep polling transiently if backend is busy.
      }
    }, 1000);
    return () => window.clearInterval(timer);
  }, [activeJob]);

  const handleFetchUser = async (username: string, sessionCookie: string) => {
    setLoadingUser(true);
    setUserError(null);
    setSelectedChar(null);
    setRawSimc('');
    try {
      const resp = await api.fetchWowthingUser(username, sessionCookie);
      setUserData(resp);
      if (resp.characters.length === 1) {
        await handleSelectCharacter(resp.characters[0]);
      }
    } catch (err) {
      setUserData(null);
      setUserError(err instanceof ApiClientError ? err.message : 'Failed to fetch wowthing.org profile.');
    } finally {
      setLoadingUser(false);
    }
  };

  const handleSelectCharacter = async (char: CharacterProfile) => {
    setExcludedIds(new Set());
    setUserError(null);
    try {
      const prepared = await api.prepareCharacter(char);
      setSelectedChar(prepared.character);
      setRawSimc(prepared.rawSimc);
      setWarbandDiscounts(prepared.warbandDiscounts);
    } catch (err) {
      setUserError(err instanceof ApiClientError ? err.message : 'Failed to prepare character SimC.');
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

  const handleRunSim = async () => {
    if (!selectedChar) return;
    setActiveResult(null);
    try {
      const { job } = await api.createSim({
        character: selectedChar,
        mode: upgradeMode,
        settings: simSettings,
        excludedInstanceIds: Array.from(excludedIds),
      });
      setActiveJob(job);
      api.listSims().then((r) => setHistory(r.jobs)).catch(() => {});
    } catch (err) {
      setUserError(err instanceof ApiClientError ? err.message : 'Failed to start simulation.');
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
    try {
      const detail = await api.getSim(id);
      setActiveJob(detail.job);
      setActiveResult(detail.result ?? null);
    } catch {
      // Ignore missing history record.
    }
  };

  const isRunning = activeJob !== null && (activeJob.status === 'queued' || activeJob.status === 'running');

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
          <CharacterOverview
            character={selectedChar}
            rules={rules}
            warbandDiscounts={warbandDiscounts}
            excludedIds={excludedIds}
            onToggleBagItem={handleToggleBagItem}
          />

          <div className="grid-2">
            <RaidbotsExport characterName={selectedChar.name} rawSimc={rawSimc} />

            <SimConfigurator
              characterRole={selectedChar.role}
              mode={upgradeMode}
              settings={simSettings}
              simcAvailable={Boolean(health?.simcOk)}
              running={isRunning}
              onModeChange={setUpgradeMode}
              onSettingsChange={setSimSettings}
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

