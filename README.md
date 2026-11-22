# WoWthing SimC

A local Dockerized web application that reads a World of Warcraft character from [wowthing.org](https://wowthing.org), generates a raw SimulationCraft (`.simc`) profile ready for [raidbots.com](https://www.raidbots.com), or runs local SimulationCraft gear optimization to find the highest-DPS legal loadout and upgrade plan.

## Features

- **WoWthing Profile Ingestion (Public & Private):** Reads characters, active talents, equipped items, bag items, currencies, gold, `HighestItemLevel` slot marks, and Warband achievements from `wowthing.org` (caching static/item metadata in SQLite by hash).
  - *Note on `wowthing.org` privacy:* `wowthing.org` strips bag items and character gold from unauthenticated public endpoints. Supplying your `wowthing.org` session cookie (`.AspNetCore.Identity.Application`) unlocks full bag gear, gold, and private profiles (forwarded per-request over HTTPS and never logged or saved to SQLite).
- **Automatic Talent & High-Water Fallbacks:** Falls back automatically to Raider.IO (and optionally Blizzard Battle.net Armory API via `BNET_CLIENT_ID` / `BNET_CLIENT_SECRET`) when `wowthing.org` lacks a talent `loadoutCode`, and infers slot high-water ilvl from equipped + bag items if `HighestItemLevel` is absent.
- **One-Click Raidbots `.simc` Export:** Copies or downloads raw current-item-level `.simc` (equipped gear, active talents, and `### Gear from Bags`) without applying local upgrade adjustments.
- **Local SimulationCraft Gear Optimizer:** Bundled directly with `simulationcraftorg/simc` in Docker, supporting three upgrade modes:
  - **Existing Item Level** — no upgrades.
  - **Upgrade with Gold Only** — 0-crest upgrades up to each slot's unlocked high-water item level within available gold.
  - **Upgrade Using All Currency** — shared multi-slot crest + gold budget optimization with **crest up-conversion** and **50% Warband crest discounts**.
- **Configurable Encounters:** Choose fight style (`Patchwerk`, `DungeonSlice`, `HecticAddCleave`, `CleaveAdd`, `LightMovement`, `HeavyMovement`), target count, duration, target error, raid buffs, and consumables.
- **SQLite Persistence:** Stores cached `wowthing.org` metadata, patch-configurable upgrade rules (seeded with live *Midnight* Season 2 Mistcrest tracks), and simulation job history.

## Quick Start (Docker Compose)

1. *(Recommended for live WoW Armory talents)* Copy `.env.example` to `.env` and add free Blizzard Battle.net API credentials from [develop.battle.net/access/clients](https://develop.battle.net/access/clients):

```bash
cp .env.example .env
# Edit .env and set BNET_CLIENT_ID and BNET_CLIENT_SECRET
```

When configured, the backend pulls live talents directly from Blizzard's WoW Armory API first (shown as **Armory: Connected** in the header) instead of relying on `wowthing.org`'s cached talent string.

2. Build and start:

```bash
docker compose up --build
```

Then open **http://127.0.0.1:8080** in your browser.

Health check endpoint (verifies SQLite + bundled `simc`):

```bash
curl http://127.0.0.1:8080/api/health
```

## Local Development

### Backend (Go + SQLite)

```bash
cd backend
go test -v -race ./...
go run ./cmd/server
```

### Frontend (TypeScript / React + Vite)

```bash
cd frontend
npm install
npm test
npm run dev
```

The Vite dev server proxies `/api/*` to `http://127.0.0.1:8080`.

