# Acceptance Brief: WoWthing-to-SimC & Local Gear Optimizer

**Status:** Implemented (Automated & Docker Verified; live wowthing.org/Raidbots manual spot-checks ready for user)
**Revision:** 4
**Prepared for:** User
**Approval required before risky work:** No — all blocking decisions resolved and tech stack confirmed.

## Revision Log

| Rev | Date | Changed criteria | Reason |
| --- | --- | --- | --- |
| 1 | 2026-11-21 | — | Initial draft |
| 2 | 2026-11-21 | AC-001, AC-002, AC-004, AC-005, AC-006, AC-007, AC-008, AC-009 | Incorporated user decisions and verified exact `ThingEngineering/wowthing-again` API/schema contracts from source |
| 3 | 2026-11-21 | — | Approved; recorded confirmed tech stack (TypeScript/React + Vite frontend, Go backend, SQLite database, Docker with `simc`) |
| 4 | 2026-11-21 | Verification Plan | Implemented full stack and verified Go `-race` tests, Vitest + Vite build, and live Docker Compose + real SimulationCraft 12.1.5 execution |

## Goal

Provide a Dockerized local web application (TypeScript/React + Vite frontend, Go backend, SQLite database, and bundled SimulationCraft) where a World of Warcraft player loads a character from `wowthing.org`, copies a raw Raidbots-ready `.simc` export, or runs configurable local SimulationCraft gear optimization across `existing`, `gold-only`, and `all-currency` upgrade modes to find the highest-DPS legal loadout and upgrade plan.

## Scope

**In scope**
- Dockerized stack (`docker compose`) containing the Go backend + bundled SimulationCraft (`simc`), TypeScript/React + Vite frontend, and SQLite datastore (caching `wowthing.org` static/item metadata, upgrade tables, and simulation job history/state).
- Loading characters from `wowthing.org` via either **public** user URLs or **private** authenticated requests (user-supplied `wowthing.org` session cookie).
- Automatic talent fallback to Raider.IO / Blizzard Battle.net Armory API if `wowthing.org` lacks a character's `loadoutCode` (no manual talent paste workflow).
- Slot high-water item level resolution using `wowthing.org`'s `HighestItemLevel` map (`ItemRedundancySlot`), falling back to inferring max item level per slot from equipped + bag items when absent.
- One-click **Copy `.simc` for Raidbots** producing a raw current-item-level SimulationCraft profile (equipped gear, active talents, and `### Gear from Bags`).
- **Local SimulationCraft Top Gear optimization** with user-configurable fight settings (fight style, target count, duration, raid buffs, consumables, precision) and three upgrade modes:
  1. `existing` — current item levels only.
  2. `gold-only` — 0-crest upgrades up to each slot's unlocked high-water item level, bounded by item track cap and available gold.
  3. `all-currency` — shared crest + gold budget optimization across all slots simultaneously, including **crest up-conversion** and **Warband 50% crest discounts**.

**Out of scope**
- Writing or uploading data back to `wowthing.org`.
- Submitting simulations to `raidbots.com` APIs or automating the Raidbots browser UI.
- Crafting new gear from scratch (Sparks/reagents), Catalyst conversions, Great Vault hypothetical picks, or bank/warband-bank gear (unless explicitly added later).
- Talent build search/optimization beyond the character's loaded specialization loadout.
- Manual talent string entry/editing UI.

## Context

**Discovered facts** (verified from local environment and `ThingEngineering/wowthing-again` source)
- Local environment has `go`, `node` v25.2 / `npm` 11.6, and Docker `29.1.3`.
- **`wowthing.org` user data endpoint (`apps/web/Controllers/ApiController.cs`):**
  - `GET /api/user/{username}/{public|private}-{modified}.json` (passing `0` for `modified` redirects `302` to the current timestamp).
  - Characters are serialized as positional JSON arrays (`ApiUserCharacterConverter.cs`):
    - Equipped items (`index 30`): `context, craftedQuality, itemId, itemLevel, quality, bonusIds[], enchantmentIds[], gemIds[]`.
    - `HighestItemLevel` (`index 33`): `Dictionary<int, int>` keyed by WoW `ItemRedundancySlot`.
    - `RawCurrencies` (`index 49`): `[currencyId, quantity, max, totalQuantity, isMovingMax, isWeekly, weekQuantity, weekMax]`.
    - `RawItems` (`index 50`): `[location, bagId, slot, itemId, count, context, craftedQuality, enchantId, itemLevel, quality, suffix, bonusIds[], gemIds[]]` where `ItemLocation.Bags == 1` and `slot > 0` are items inside bags (`slot == 0` are bag containers).
    - `RawSpecializations` (`index 52`): `{ [specId]: { loadouts: [{ active, heroTreeId, loadoutCode, talents }] } }` — Blizzard talent export string (`loadoutCode`) is already stored by WoWthing.
- **Critical `public` vs `private` API constraint verified in `ApiController.cs`, `ApiUserCharacter.cs`, `UserService.cs`, and `UploadController.cs`:**
  - `wowthing.org`'s `ApiKey` only authenticates `POST /api/upload`; reading `/api/user/{username}/private-...json` requires the authenticated ASP.NET Identity session cookie.
  - On unauthenticated `public` requests, `wowthing.org` strips bag items (`slot > 0`), zeroes `Gold` (`0`), and omits `RawCurrencies` unless `PublicCurrencies` is enabled.
  - Public URLs work for equipped-gear `.simc` export and equipped-gear sims (plus crests if `PublicCurrencies` is on); private (cookie-authenticated) requests unlock full bag gear and gold.
- **Static, Item & Achievement metadata endpoints (`CachedDataController.cs`, `UserAchievementController.cs`, `constants.ts`, `currencies.ts`):**
  - `GET /api/static-enUS.<hash>.json` (realms, classes, races, specs, currencies) and `GET /api/item-enUS.<hash>.json` (items, `itemBonuses`, `itemBonusListGroups`, `itemBonusToUpgrade`, `limitCategories`, `inventoryType`, `subclassId`, `primaryStat`) redirect automatically on outdated hash.
  - `GET /api/user/{username}/achievements-0.json` exposes account-wide achievements (for detecting Warband 50% crest discount achievements).
  - Live data in `constants.ts` / `currencies.ts` reflects *Midnight* Season 2 (level cap 90; 6-rank tracks Adventurer `266-282`, Veteran `279-295`, Champion `292-308`, Hero `305-321`, Myth `318-334`; Mistcrest currency IDs `3442`-`3446`).

**Product/business constraints** (supplied by user)
- Stack: TypeScript/React + Vite frontend, Go backend, SQLite database, Docker Compose packaging including `simc`.
- `wowthing.org` access: Support both public and private profiles.
- Fallback policy: Auto-fallback to Raider.IO / Blizzard Armory API for missing talents; no manual talent paste; infer slot high-water ilvl from equipped + bag items if missing.
- Raidbots `.simc` export: Always emit raw current-ilvl `.simc` without applying `all-currency` or `gold-only` adjustments.
- Local `all-currency` optimization: Enforce shared crest + gold budget across all slots simultaneously, including crest up-conversion and Warband 50% crest discounts.
- Simulation configuration: User chooses fight style, target count, duration, buffs/consumables in the UI.

**Assumptions**
- Single-user / trusted local Docker deployment bound to `127.0.0.1` by default; optional Blizzard Battle.net client credentials (if used alongside Raider.IO for talent fallback) are configured via environment variables, never hardcoded.
- `wowthing.org` session cookie (when used for private access) is sent over HTTPS to `wowthing.org` only, held per-request / ephemeral in memory, and never written to logs, SQLite plaintext, `.simc` exports, or URLs.
- Upgrade cost tables (crests per rank, up-conversion ratio, gold cost per track, seasonal currency IDs, and Warband discount achievement IDs) are stored as structured, patch-updatable configuration seeded into SQLite (starting with live *Midnight* Season 2 values).

**Dependencies and constraints**
- `wowthing.org` internal JSON array indices (`ApiUserCharacterConverter.cs`) can shift on upstream deployments; the parser must validate payload arity/shape and fail explicitly on schema drift.
- Docker image packages SimulationCraft (`simc`) binary alongside the Go backend and serves the built React/Vite frontend (or runs frontend/backend services via Compose).

## Risk Review

| Risk area | Applies? | Required handling |
| --- | --- | --- |
| Security/privacy | Yes | Never log, expose in error messages, or write user `wowthing.org` session cookies or Blizzard API secrets into `.simc` files, SQLite, or git. Invoke `simc` via `exec.CommandContext` with argument slices and isolated temp files (never shell interpolation). Bind Docker ports to `127.0.0.1`. |
| Persistent data/migration | Yes | SQLite migrations run idempotently on backend startup (with WAL mode enabled); static `wowthing.org` cache tables can be refreshed/rebuilt without losing sim job history. |
| External effects/cost | Yes | Automated tests run strictly against recorded/synthetic fixtures (no live `wowthing.org`, Raider.IO, or Battle.net traffic in CI). Cache `wowthing.org` static/item JSON by hash in SQLite. Cap `simc` CPU threads and combination counts. |
| Compatibility/API | Yes | Generated `.simc` must parse cleanly in both bundled `simc` and `raidbots.com` Top Gear; `wowthing.org` positional-array parser must detect schema length/type mismatches explicitly. |
| UX/accessibility | Yes | Clearly surface when a `public` `wowthing.org` fetch is missing bag gear/gold, show live progress and cancellation for local sims, support keyboard navigation, and render a clear gear-swap + upgrade-shopping diff. |

## Acceptance Criteria

### AC-001: Character, metadata, and fallback ingestion from `wowthing.org`
- **Scenario:** User provides a `wowthing.org` username (public or with a valid session cookie for private access) and selects a character; static/item metadata is fetched and cached in SQLite.
- **Action:** Load the character in the webapp.
- **Expected:**
  - Parses positional `ApiUserCharacter` fields (identity, class, spec, race, level, equipped items with `bonusIds`/`enchantmentIds`/`gemIds`, `HighestItemLevel`, currencies, and `RawSpecializations` `loadoutCode`), plus bag items (`location == Bags`, `slot > 0`) and `Gold` when authenticated via `private`.
  - If `public` mode is used, displays an explicit notice stating that `wowthing.org` omits bag gear and gold on public endpoints (and omits currencies unless `PublicCurrencies` is enabled) while still loading available equipped data.
  - If `loadoutCode` is absent/empty, automatically fetches active talents via Raider.IO / Blizzard Armory fallback without prompting for manual paste.
  - Loads account achievements (`/api/user/{username}/achievements-0.json`) to detect Warband 50% crest discount eligibility.
- **Must not:** Log or leak session cookies/API credentials, crash on unrecognized bonus IDs without a warning, or re-fetch unchanged hashed `static`/`item` JSON when already cached in SQLite.
- **Verification:** Automated Go unit/integration tests against synthetic `wowthing-again`-exact positional JSON fixtures (public + private + missing-talent fallback + cache hit) and one manual verification against `wowthing.org`.
- **Environment/safety:** Offline fixtures with synthetic/redacted tokens for all automated tests.
- **Priority:** Required

### AC-002: Validation, auth errors, and schema-drift diagnostics
- **Scenario:** User enters an invalid username/URL, selects a private profile with an invalid/expired cookie, encounters upstream HTTP errors/timeouts, or receives a `wowthing.org` array whose length/types differ from the expected converter layout.
- **Action:** Submit the load request in the webapp.
- **Expected:** API returns a structured error (4xx/5xx with machine-readable code and user-friendly message) distinguishing invalid input, private/expired auth, upstream unavailability, talent-fallback failure, and schema mismatch; UI renders the message cleanly without crashing.
- **Must not:** Emit a partial/broken `.simc` export, start a local simulation, or echo raw session cookies back in responses or logs.
- **Verification:** Automated negative integration tests across invalid input, mocked HTTP 401/403/404/500/timeout, failed talent fallback, and truncated positional arrays.
- **Environment/safety:** Offline mocked HTTP server.
- **Priority:** Required

### AC-003: Raw SimC generation for Raidbots (current item levels)
- **Scenario:** A loaded character with equipped gear, bag gear (when available), and resolved talents.
- **Action:** Generate the `.simc` profile.
- **Expected:** Output contains valid SimulationCraft header fields (`<class>="<name>"`, `level=`, `race=`, `region=`, `server=`, `role=`, `spec=`, `talents=`), active equipped gear lines preserving `id`, `bonus_id`, `enchant_id`, `gem_id`, and `crafted_stats`, and all equippable bag items as commented lines under `### Gear from Bags` at their exact current item levels. Executing bundled `simc <file> iterations=1` exits with code `0` and zero syntax errors.
- **Must not:** Modify item levels or upgrade bonus IDs in the Raidbots `.simc` export regardless of which local upgrade mode is currently selected in the UI.
- **Verification:** Automated snapshot tests + bundled `simc iterations=1` parse check + manual paste check into `raidbots.com` Top Gear.
- **Environment/safety:** Synthetic/redacted character fixtures inside Docker container.
- **Priority:** Required

### AC-004: Upgrade calculation in `gold-only` mode
- **Scenario:** A loaded character with upgradeable items (equipped and/or in bags), `HighestItemLevel` data (or fallback slot maxima inferred from equipped + bag items), and a gold balance; local sim mode set to `gold-only`.
- **Action:** Compute candidate upgraded item states and upgrade costs.
- **Expected:**
  - Slot high-water ilvl is taken from `max(wowthing.HighestItemLevel[redundancySlot], inferredMaxOwnedIlvlInSlot)` (falling back to inferred max when `HighestItemLevel` is absent).
  - Each upgradeable item is only eligible for 0-crest upgrades up to `min(item_track_max_ilvl, slot_high_water_ilvl)`.
  - Every candidate loadout's total upgrade gold cost is `<= availableGold` (and `crestCost == 0` across all tiers).
  - Handles dual-slot high-water rules (rings, trinkets, 1H/2H/off-hand weapons).
- **Must not:** Spend any crests, exceed any item's track cap, or exceed available gold.
- **Verification:** Automated Go unit tests covering `HighestItemLevel` present vs absent (inferred fallback), track cap boundary, insufficient gold, dual-wield/2H/ring/trinket rules, and non-upgradeable items.
- **Priority:** Required

### AC-005: Upgrade calculation in `all-currency` mode (shared budget, up-conversion, Warband discounts)
- **Scenario:** A loaded character with upgradeable items across multiple tracks, finite balances of track crests (e.g., Midnight Season 2 Mistcrests `3442`-`3446`) and gold, slot high-water marks, and Warband discount achievement state; local sim mode set to `all-currency`.
- **Action:** Compute feasible multi-slot upgrade plans across candidate loadouts.
- **Expected:**
  - Each upgrade rank deducts the track-matching crest type and gold cost, applying `0` crests up to the character's slot high-water mark and the **Warband 50% crest discount** where eligible.
  - Supports **crest up-conversion** (converting surplus lower-tier crests upward at the configured patch conversion ratio) when evaluating whether a combined loadout is affordable.
  - Enforces the **shared crest + gold budget simultaneously across all slots** in each candidate loadout and reports the exact upgrade steps, crest conversions, and total crests + gold spent.
- **Must not:** Double-spend the same crests across multiple slots, convert crests downward, exceed item track caps, or exceed total available crests/gold.
- **Verification:** Automated Go unit tests verifying shared multi-slot budget invariants, Warband 50% discount math, chained crest up-conversion, and zero-overdraft assertions.
- **Priority:** Required

### AC-006: One-click Raidbots `.simc` copy/export in webapp
- **Scenario:** A character is loaded in the webapp.
- **Action:** Click "Copy `.simc` for Raidbots" (or "Download `.simc`").
- **Expected:** Copies the raw current-ilvl `.simc` string to the browser clipboard with visible confirmation toast (and provides a readable/selectable text area + `.simc` download fallback if Clipboard API is unavailable), without triggering any local `simc` job.
- **Must not:** Include `all-currency` or `gold-only` hypothetical upgrades in the copied `.simc`, invoke `simc`, or expose auth cookies in the exported text.
- **Verification:** Automated frontend test verifying clipboard/download behavior and zero sim API calls + manual paste into `raidbots.com` Top Gear.
- **Priority:** Required

### AC-007: Configurable local SimulationCraft Top Gear optimization
- **Scenario:** User selects an upgrade mode (`existing`, `gold-only`, or `all-currency`), chooses simulation settings in the UI (fight style such as `Patchwerk`, `DungeonSlice`, `HecticAddCleave`; target count; fight duration; raid buffs/consumables; precision/iterations), and starts a local sim.
- **Action:** Submit the local simulation job.
- **Expected:**
  - Backend generates only legal equipment combinations (armor/weapon proficiency, 2H vs MH+OH exclusivity, unique-equipped limits including 2-embellishment cap and unique-equipped items/rings/trinkets, and currency/gold budget feasibility).
  - Executes bundled `simc` asynchronously, persists job status and results in SQLite, and streams/polls progress to the UI.
  - Displays the winning gear loadout (clearly marking swaps from equipped gear), mean DPS and absolute/% DPS delta vs currently equipped baseline, exact item-by-item upgrade steps + crest conversions + total currency/gold cost, and the winning loadout's `.simc` string.
- **Must not:** Recommend an illegal or over-budget gear combination, invoke `simc` via shell interpolation, or block web API request handling while a simulation runs.
- **Verification:** Automated Go unit tests for legal-loadout + budget solver + Dockerized end-to-end integration test executing real bundled `simc` (low iterations, fixed seed) verifying SQLite persistence, settings forwarding, DPS ranking, and upgrade cost breakdown.
- **Environment/safety:** Bounded iterations/threads inside Docker container; isolated temp workspace per job.
- **Priority:** Required

### AC-008: Combinatorial scaling, cancellation, and subprocess safety
- **Scenario:** A character's bag gear + upgrade variants exceed direct single-pass combination limits (e.g., >500 combinations), OR the user cancels an active simulation job in the UI, OR `simc` exits non-zero / times out.
- **Action:** Run and/or cancel a local simulation job.
- **Expected:**
  - Uses deterministic multi-stage pruning (fast low-iteration screening rounds narrowing to high-precision final round, plus optional user slot/item pinning/exclusion) with real-time stage/progress updates in the UI.
  - Clicking "Cancel" cancels the Go `context.Context`, terminates the child `simc` process group within 2 seconds, updates job status to `cancelled` in SQLite, and deletes job temp files.
  - Non-zero `simc` exits or timeouts mark the job `failed` with captured stderr diagnostics and clean up temp files.
- **Must not:** Leave orphaned `simc` processes running in the container or crash the backend server.
- **Verification:** Automated Go tests for multi-stage pruning bounds, context-cancellation process cleanup, timeout handling, and non-zero `simc` exit handling.
- **Priority:** Important

### AC-009: Single-command Docker Compose deployment
- **Scenario:** Clean checkout on a host with Docker and Docker Compose installed.
- **Action:** Run `docker compose up --build` (with no host-installed `simc` required).
- **Expected:** All services start healthy, run SQLite migrations automatically, serve the webapp on `127.0.0.1`, and pass a `/api/health` endpoint verifying SQLite connectivity and `simc --version` availability.
- **Must not:** Require host-installed `simc`, expose services publicly beyond localhost by default, or fail on fresh volumes.
- **Verification:** Automated Docker Compose smoke check (`docker compose up -d --build` + `/api/health` assertion + `docker compose down`).
- **Environment/safety:** Local Docker daemon with isolated project network/volumes.
- **Priority:** Required

## Verification Plan

| Criterion | Verification evidence | Status |
| --- | --- | --- |
| AC-001 | Fixture-based parser + fallback + SQLite cache tests (`go test -race ./internal/wowthing`) passed; manual live `wowthing.org` check ready | Automated Passed (Manual Pending) |
| AC-002 | Mocked HTTP error, auth error, cookie non-leak, and schema-drift negative tests passed (`internal/wowthing`, `internal/api`) | Passed |
| AC-003 | Raw `.simc` snapshot tests passed + real `simc` 12.1.5 execution in Docker passed; manual Raidbots paste ready | Automated Passed (Manual Pending) |
| AC-004 | Automated Go unit tests for `gold-only`, `HighestItemLevel` inferred fallback, dual-slot & 2H cross-slot rules (`internal/upgrades`) | Passed |
| AC-005 | Automated Go unit tests for shared crest+gold budget, chained up-conversion, and Warband 50% discount (`internal/upgrades`) | Passed |
| AC-006 | Vitest clipboard copy + zero-sim-call test (`frontend/src/__tests__/App.test.tsx`) passed; manual Raidbots paste ready | Automated Passed (Manual Pending) |
| AC-007 | Legal-loadout constraint-solver tests + live Dockerized real `SimulationCraft 1210-01` E2E run passed | Passed |
| AC-008 | Multi-stage pruning, <2s process-group cancellation cleanup, and non-zero `simc` stderr tests (`internal/simc`) | Passed |
| AC-009 | `docker compose build` + `docker compose up -d` + `/api/health` (`dbOk: true, simcOk: true`) + SPA `/` + `docker compose down -v` | Passed |

