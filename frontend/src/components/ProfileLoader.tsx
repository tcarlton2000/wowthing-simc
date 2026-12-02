import React, { useEffect, useState } from 'react';
import type { CharacterProfile, UserCharactersResponse } from '../types/api';

const STORAGE_USERNAME_KEY = 'wowthing-simc.username';
const STORAGE_COOKIE_KEY = 'wowthing-simc.sessionCookie';
const STORAGE_PERSIST_COOKIE_KEY = 'wowthing-simc.persistCookie';

function readStorage(storage: Storage | undefined, key: string): string {
  try {
    return storage?.getItem(key) ?? '';
  } catch {
    return '';
  }
}

function writeStorage(storage: Storage | undefined, key: string, value: string): void {
  try {
    if (!storage) return;
    if (value) {
      storage.setItem(key, value);
    } else {
      storage.removeItem(key);
    }
  } catch {
    // Ignore storage errors (e.g. private browsing restrictions).
  }
}

function removeStorage(storage: Storage | undefined, key: string): void {
  try {
    storage?.removeItem(key);
  } catch {
    // Ignore storage errors.
  }
}

function loadInitialCookie(): string {
  const fromSession = readStorage(window.sessionStorage, STORAGE_COOKIE_KEY);
  if (fromSession) return fromSession;
  if (readStorage(window.localStorage, STORAGE_PERSIST_COOKIE_KEY) === '1') {
    return readStorage(window.localStorage, STORAGE_COOKIE_KEY);
  }
  return '';
}

interface ProfileLoaderProps {
  loading: boolean;
  error: string | null;
  userData: UserCharactersResponse | null;
  selectedCharId: number | null;
  pendingCharId?: number | null;
  onFetchUser: (username: string, sessionCookie: string) => void;
  onSelectCharacter: (char: CharacterProfile) => void;
}

export function ProfileLoader({
  loading,
  error,
  userData,
  selectedCharId,
  pendingCharId = null,
  onFetchUser,
  onSelectCharacter,
}: ProfileLoaderProps) {
  const [persistCookie, setPersistCookie] = useState<boolean>(
    () => readStorage(window.localStorage, STORAGE_PERSIST_COOKIE_KEY) === '1'
  );
  const [username, setUsername] = useState<string>(() => readStorage(window.localStorage, STORAGE_USERNAME_KEY));
  const [sessionCookie, setSessionCookie] = useState<string>(() => loadInitialCookie());
  const [showPrivate, setShowPrivate] = useState<boolean>(() => Boolean(loadInitialCookie()));
  const [revealCookie, setRevealCookie] = useState(false);
  const [filter, setFilter] = useState('');

  useEffect(() => {
    writeStorage(window.localStorage, STORAGE_USERNAME_KEY, username);
    // Keep cookie in sessionStorage by default so page refreshes preserve it without persisting on disk.
    writeStorage(window.sessionStorage, STORAGE_COOKIE_KEY, sessionCookie);
    if (persistCookie) {
      writeStorage(window.localStorage, STORAGE_PERSIST_COOKIE_KEY, '1');
      writeStorage(window.localStorage, STORAGE_COOKIE_KEY, sessionCookie);
    } else {
      removeStorage(window.localStorage, STORAGE_PERSIST_COOKIE_KEY);
      removeStorage(window.localStorage, STORAGE_COOKIE_KEY);
    }
  }, [persistCookie, username, sessionCookie]);

  const handleClearSaved = () => {
    setUsername('');
    setSessionCookie('');
    setPersistCookie(false);
    setShowPrivate(false);
    setRevealCookie(false);
    removeStorage(window.localStorage, STORAGE_USERNAME_KEY);
    removeStorage(window.localStorage, STORAGE_COOKIE_KEY);
    removeStorage(window.localStorage, STORAGE_PERSIST_COOKIE_KEY);
    removeStorage(window.sessionStorage, STORAGE_COOKIE_KEY);
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim() || loading) return;
    onFetchUser(username.trim(), sessionCookie.trim());
  };

  const totalChars = userData?.characters.length ?? 0;
  const filteredChars = (userData?.characters ?? []).filter((ch) => {
    if (!filter.trim()) return true;
    const q = filter.toLowerCase();
    return (
      ch.name.toLowerCase().includes(q) ||
      ch.realmName.toLowerCase().includes(q) ||
      ch.className.toLowerCase().includes(q) ||
      ch.specName.toLowerCase().includes(q)
    );
  });

  return (
    <section className="card" aria-labelledby="profile-loader-heading">
      <h2 id="profile-loader-heading">1. Load Character from wowthing.org</h2>
      <form onSubmit={handleSubmit}>
        <div className="form-row">
          <div className="field">
            <label htmlFor="wt-username">WoWthing Username or Profile URL</label>
            <input
              id="wt-username"
              type="text"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              placeholder="e.g. myusername or https://wowthing.org/user/myusername"
              value={username}
              aria-invalid={Boolean(error)}
              aria-describedby={error ? 'wt-user-error' : undefined}
              onChange={(e) => setUsername(e.target.value)}
              required
            />
          </div>

          <button type="submit" className="primary" disabled={loading || !username.trim()}>
            {loading ? 'Loading…' : 'Load Profile'}
          </button>

          <button
            type="button"
            onClick={() => setShowPrivate((v) => !v)}
            aria-expanded={showPrivate}
            aria-controls="wt-private-cookie-panel"
          >
            {showPrivate
              ? 'Hide Private Cookie'
              : sessionCookie.trim()
              ? persistCookie
                ? 'Private Cookie (Saved)'
                : 'Private Cookie (This Tab)'
              : 'Private Access (Bags & Gold)'}
          </button>

          {(username || sessionCookie) && (
            <button type="button" onClick={handleClearSaved}>
              Clear Saved
            </button>
          )}
        </div>

        {showPrivate && (
          <div id="wt-private-cookie-panel" className="field" style={{ marginTop: 12 }}>
            <label htmlFor="wt-cookie">
              wowthing.org Session Cookie (optional — unlocks bag gear, gold &amp; private profiles)
            </label>
            <div className="form-row" style={{ alignItems: 'center' }}>
              <input
                id="wt-cookie"
                type={revealCookie ? 'text' : 'password'}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                placeholder="Paste .AspNetCore.Identity.Application cookie value"
                value={sessionCookie}
                aria-describedby="wt-cookie-hint"
                onChange={(e) => setSessionCookie(e.target.value)}
                style={{ flex: 1, minWidth: 'min(220px, 100%)' }}
              />
              <button
                type="button"
                aria-pressed={revealCookie}
                onClick={() => setRevealCookie((v) => !v)}
              >
                {revealCookie ? 'Hide' : 'Show'}
              </button>
            </div>

            <label className="checkbox-label" style={{ marginTop: 4 }}>
              <input
                type="checkbox"
                checked={persistCookie}
                onChange={(e) => setPersistCookie(e.target.checked)}
              />
              Also persist session cookie across browser restarts (localStorage)
            </label>

            <span id="wt-cookie-hint" className="small-muted">
              Note: wowthing.org strips bag items and character gold from unauthenticated public endpoints.
              By default, your cookie stays in this tab&apos;s sessionStorage (survives page refresh and clears when
              you close the tab) and is forwarded per-request over HTTPS to wowthing.org (never logged or saved to
              SQLite on the server).
            </span>

            <details className="disclosure" style={{ marginTop: 6 }}>
              <summary>How to copy your wowthing.org cookie</summary>
              <ol className="disclosure-body small-muted" style={{ margin: '6px 0 0', paddingLeft: 18 }}>
                <li>Open wowthing.org while signed in and open browser DevTools (F12).</li>
                <li>Go to Application (Chrome/Edge) or Storage (Firefox) → Cookies → https://wowthing.org.</li>
                <li>Copy the value of <code>.AspNetCore.Identity.Application</code> and paste it above.</li>
              </ol>
            </details>
          </div>
        )}
      </form>

      {error && (
        <div id="wt-user-error" className="banner error" role="alert">
          {error}
        </div>
      )}

      {userData?.notices && userData.notices.length > 0 && (
        <div role="status" aria-live="polite">
          {userData.notices.map((n, i) => (
            <div key={i} className="banner warn">
              {n}
            </div>
          ))}
        </div>
      )}

      {userData && (
        <div style={{ marginTop: 14 }}>
          <div className="form-row" style={{ justifyContent: 'space-between', alignItems: 'flex-end' }}>
            <span className="small-muted" role="status" aria-live="polite">
              {filter.trim() ? (
                <>
                  Showing <strong>{filteredChars.length}</strong> of <strong>{totalChars}</strong> characters for{' '}
                  <strong>{userData.username}</strong> ({userData.publicMode ? 'Public' : 'Private'})
                </>
              ) : (
                <>
                  Loaded <strong>{totalChars}</strong> characters for{' '}
                  <strong>{userData.username}</strong> ({userData.publicMode ? 'Public' : 'Private'})
                </>
              )}
            </span>
            <div className="field" style={{ maxWidth: 260, flex: '0 1 260px' }}>
              <label htmlFor="wt-char-filter">Filter characters</label>
              <input
                id="wt-char-filter"
                type="text"
                placeholder="Name, realm, class, or spec…"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
            </div>
          </div>

          {filteredChars.length === 0 ? (
            <p className="small-muted" role="status" style={{ marginTop: 12 }}>
              No characters match &ldquo;{filter}&rdquo;.
            </p>
          ) : (
            <div className="char-list">
              {filteredChars.map((ch) => {
                const isSelected = selectedCharId === ch.id;
                const isPending = pendingCharId === ch.id;
                return (
                  <button
                    key={ch.id}
                    type="button"
                    className={`char-card ${isSelected ? 'selected' : ''} ${isPending ? 'pending' : ''}`}
                    aria-pressed={isSelected}
                    aria-busy={isPending}
                    onClick={() => onSelectCharacter(ch)}
                  >
                    <div className="char-name">
                      <span className={`class-${ch.classId}`}>{ch.name}</span>{' '}
                      <span className="small-muted">
                        (ilvl {ch.equippedItemLevel})
                      </span>
                      {isPending && <span className="small-muted"> · Loading…</span>}
                    </div>
                    <div className="char-meta">
                      Lv {ch.level} {ch.specName} {ch.className}
                    </div>
                    <div className="char-meta">
                      {ch.realmName} ({ch.region.toUpperCase()}) · {ch.bagItems.length} bag items
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
