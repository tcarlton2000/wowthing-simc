import type { CharacterProfile, UserCharactersResponse } from '../types/api';

/**
 * Returns the most recent known Unix timestamp (seconds) for a character from
 * wowthing.org (either WoWthing_Collector addon scan or Blizzard Armory update).
 */
export function getCharacterLastUpdated(ch: CharacterProfile): number {
  const addon = ch.lastSeenAddon && ch.lastSeenAddon > 0 ? ch.lastSeenAddon : 0;
  const api = ch.lastApiModified && ch.lastApiModified > 0 ? ch.lastApiModified : 0;
  return Math.max(addon, api);
}

/**
 * Returns the most recent known Unix timestamp (seconds) for a loaded user profile.
 */
export function getProfileLastUpdated(userData: UserCharactersResponse): number {
  let latest = userData.lastModified && userData.lastModified > 0 ? userData.lastModified : 0;
  if (userData.lastApiCheck) {
    const parsedMs = Date.parse(userData.lastApiCheck);
    if (!Number.isNaN(parsedMs) && parsedMs > 0) {
      latest = Math.max(latest, Math.floor(parsedMs / 1000));
    }
  }
  for (const ch of userData.characters) {
    latest = Math.max(latest, getCharacterLastUpdated(ch));
  }
  return latest;
}

/**
 * Formats a Unix timestamp (seconds) as a compact relative duration (e.g. "12m ago", "3d ago").
 */
export function formatRelativeTime(unixSec: number, nowSec: number = Math.floor(Date.now() / 1000)): string {
  if (!unixSec || unixSec <= 0) return '';
  const diff = Math.max(0, nowSec - unixSec);
  if (diff < 60) return 'just now';
  const mins = Math.floor(diff / 60);
  if (mins < 60) return `${mins}m ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d ago`;
  const months = Math.floor(days / 30);
  if (months < 12) return `${months}mo ago`;
  const years = Math.floor(days / 365);
  return `${years}y ago`;
}

/**
 * Formats a Unix timestamp (seconds) as a compact local date and time (e.g. "Dec 23, 1:49 PM").
 */
export function formatShortDateTime(unixSec?: number): string {
  if (!unixSec || unixSec <= 0) return '—';
  return new Date(unixSec * 1000).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  });
}

/**
 * Builds a descriptive tooltip string with exact local date/time(s) for a character's sync sources.
 */
export function formatCharacterUpdateTooltip(ch: CharacterProfile): string | undefined {
  const parts: string[] = [];
  if (ch.lastSeenAddon && ch.lastSeenAddon > 0) {
    parts.push(`Addon sync: ${new Date(ch.lastSeenAddon * 1000).toLocaleString()}`);
  }
  if (ch.lastApiModified && ch.lastApiModified > 0) {
    parts.push(`Blizzard API: ${new Date(ch.lastApiModified * 1000).toLocaleString()}`);
  }
  return parts.length > 0 ? parts.join(' · ') : undefined;
}

