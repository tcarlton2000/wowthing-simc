import React, { useEffect, useState } from 'react';
import type { CharacterProfile, UserCharactersResponse } from '../types/api';

const STORAGE_USERNAME_KEY = 'wowthing-simc.username';
const STORAGE_COOKIE_KEY = 'wowthing-simc.sessionCookie';
const STORAGE_REMEMBER_KEY = 'wowthing-simc.remember';

function readStorage(key: string): string {
  try {
    return window.localStorage.getItem(key) ?? '';
  } catch {
    return '';
  }
}

function writeStorage(key: string, value: string): void {
  try {
    if (value) {
      window.localStorage.setItem(key, value);
    } else {
      window.localStorage.removeItem(key);
    }
  } catch {
    // Ignore storage errors (e.g. private browsing restrictions).
  }
}

function removeStorage(key: string): void {
  try {
    window.localStorage.removeItem(key);
  } catch {
    // Ignore storage errors.
  }
}

interface ProfileLoaderProps {
  loading: boolean;
  error: string | null;
  userData: UserCharactersResponse | null;
  selectedCharId: number | null;
  onFetchUser: (username: string, sessionCookie: string) => void;
  onSelectCharacter: (char: CharacterProfile) => void;
}

export function ProfileLoader({
  loading,
  error,
  userData,
  selectedCharId,
  onFetchUser,
  onSelectCharacter,
}: ProfileLoaderProps) {
  const [remember, setRemember] = useState<boolean>(() => readStorage(STORAGE_REMEMBER_KEY) !== '0');
  const [username, setUsername] = useState<string>(() => readStorage(STORAGE_USERNAME_KEY));
  const [sessionCookie, setSessionCookie] = useState<string>(() => readStorage(STORAGE_COOKIE_KEY));
  const [showPrivate, setShowPrivate] = useState<boolean>(() => Boolean(readStorage(STORAGE_COOKIE_KEY)));
  const [filter, setFilter] = useState('');

  useEffect(() => {
    writeStorage(STORAGE_REMEMBER_KEY, remember ? '1' : '0');
    if (remember) {
      writeStorage(STORAGE_USERNAME_KEY, username);
      writeStorage(STORAGE_COOKIE_KEY, sessionCookie);
    } else {
      removeStorage(STORAGE_USERNAME_KEY);
      removeStorage(STORAGE_COOKIE_KEY);
    }
  }, [remember, username, sessionCookie]);

  const handleClearSaved = () => {
    setUsername('');
    setSessionCookie('');
    setShowPrivate(false);
    removeStorage(STORAGE_USERNAME_KEY);
    removeStorage(STORAGE_COOKIE_KEY);
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim()) return;
    onFetchUser(username.trim(), sessionCookie.trim());
  };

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
    <section className="card" aria-label="Load WoWthing Profile">
      <h2>1. Load Character from wowthing.org</h2>
      <form onSubmit={handleSubmit}>
        <div className="form-row">
          <div className="field">
            <label htmlFor="wt-username">WoWthing Username or Profile URL</label>
            <input
              id="wt-username"
              type="text"
              placeholder="e.g. myusername or https://wowthing.org/user/myusername"
              value={username}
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
          >
            {showPrivate
              ? 'Hide Private Cookie'
              : sessionCookie.trim()
              ? 'Private Cookie (Saved)'
              : 'Private Access (Bags & Gold)'}
          </button>
        </div>

        <div className="form-row" style={{ marginTop: 8, alignItems: 'center', justifyContent: 'space-between' }}>
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={remember}
              onChange={(e) => setRemember(e.target.checked)}
            />
            Remember WoWthing link &amp; cookie in this browser
          </label>

          {(username || sessionCookie) && (
            <button type="button" onClick={handleClearSaved}>
              Clear Saved
            </button>
          )}
        </div>

        {showPrivate && (
          <div className="field" style={{ marginTop: 12 }}>
            <label htmlFor="wt-cookie">
              wowthing.org Session Cookie (optional — unlocks bag gear, gold &amp; private profiles)
            </label>
            <input
              id="wt-cookie"
              type="password"
              autoComplete="off"
              placeholder="Paste .AspNetCore.Identity.Application cookie value"
              value={sessionCookie}
              onChange={(e) => setSessionCookie(e.target.value)}
            />
            <span className="small-muted">
              Note: wowthing.org strips bag items and character gold from unauthenticated public endpoints.
              When remembered, your link &amp; cookie are stored only in this browser&apos;s localStorage and
              forwarded per-request over HTTPS to wowthing.org (never logged or saved to SQLite on the server).
            </span>
          </div>
        )}
      </form>

      {error && (
        <div className="banner error" role="alert">
          {error}
        </div>
      )}

      {userData?.notices?.map((n, i) => (
        <div key={i} className="banner warn" role="status">
          {n}
        </div>
      ))}

      {userData && (
        <div style={{ marginTop: 14 }}>
          <div className="form-row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
            <span className="small-muted">
              Loaded <strong>{userData.characters.length}</strong> characters for{' '}
              <strong>{userData.username}</strong> ({userData.publicMode ? 'Public' : 'Private'})
            </span>
            <input
              type="text"
              aria-label="Filter characters"
              placeholder="Filter characters…"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              style={{ maxWidth: 240 }}
            />
          </div>

          <div className="char-list">
            {filteredChars.map((ch) => (
              <button
                key={ch.id}
                type="button"
                className={`char-card ${selectedCharId === ch.id ? 'selected' : ''}`}
                onClick={() => onSelectCharacter(ch)}
              >
                <div className="char-name">
                  {ch.name} <span className="small-muted">({ch.equippedItemLevel})</span>
                </div>
                <div className="char-meta">
                  Lv {ch.level} {ch.specName} {ch.className}
                </div>
                <div className="char-meta">
                  {ch.realmName} ({ch.region.toUpperCase()}) · {ch.bagItems.length} bag items
                </div>
              </button>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}

