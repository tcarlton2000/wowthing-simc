/**
 * Headless Node.js runner wrapping Questionably Epic Live's official Retail TopGearEngine.
 *
 * Reads a JSON request from stdin (or a JSON file path passed as argv[2]):
 * {
 *   "characterName": "Ninjanda",
 *   "specId": 270,
 *   "specName": "Mistweaver",
 *   "heroTreeName": "Conduit of the Celestials",
 *   "race": "Void Elf",
 *   "region": "US",
 *   "realm": "Thunderhorn",
 *   "contentType": "Raid" | "Dungeon",
 *   "baseline": ["head=,id=...", ...],
 *   "candidates": [{ "id": "c_1", "lines": ["head=,id=...", ...] }, ...]
 * }
 *
 * Evaluates baseline + every candidate loadout using QE Live's real SimC item parser,
 * CastModels, Trinket/Tier/Embellishment EffectEngine, and TopGearEngine, then prints
 * JSON results to stdout.
 */
import * as fs from "fs";
import Player from "General/Modules/Player/Player";
import { processItem } from "General/Items/GearImport/SimCImportEngine";
import { runTopGear } from "General/Modules/TopGear/Engine/TopGearEngine";
import Item from "General/Items/Item";
import SPEC from "General/Engine/SPECS";

interface CandidateInput {
  id: string;
  lines: string[];
}

interface RunnerRequest {
  characterName: string;
  specId: number;
  specName?: string;
  heroTreeName?: string;
  race?: string;
  region?: string;
  realm?: string;
  contentType?: "Raid" | "Dungeon";
  baseline: string[];
  candidates: CandidateInput[];
}

interface RunnerResponse {
  engine: "qe-live";
  metric: "hps";
  contentType: "Raid" | "Dungeon";
  modelName: string;
  baselineScore: number;
  candidateScores: Record<string, number>;
  warnings?: string[];
}

const SPEC_ID_TO_QE: Record<number, string> = {
  105: SPEC.RESTODRUID,
  1468: SPEC.PRESEVOKER,
  270: SPEC.MISTWEAVERMONK,
  264: SPEC.RESTOSHAMAN,
  257: SPEC.HOLYPRIEST,
  256: SPEC.DISCPRIEST,
  65: SPEC.HOLYPALADIN,
};

const DEFAULT_SETTINGS: QESettingsMap = {
  groupBuffValuation: { value: 75, options: [], category: "trinkets", type: "entry", gameType: "Retail" },
  dpsFlag: { value: false, options: [true, false], category: "trinkets", type: "selector", gameType: "Retail" },
  delayOnUseTrinkets: { value: true, options: [true, false], category: "trinkets", type: "selector", gameType: "Retail" },
  enchantItems: { value: true, options: [true, false], category: "topGear", type: "selector", gameType: "Retail" },
  catalystLimit: { value: 4, options: [1, 2, 3, 4], category: "topGear", type: "selector", gameType: "Retail" },
  upgradeFinderMetric: { value: "Show % Upgrade", options: ["Show % Upgrade", "Show HPS"], category: "upgradeFinder", type: "selector", gameType: "Retail" },
  topGearAutoGem: { value: false, options: [true, false], category: "topGear", type: "selector", gameType: "Retail" },
  cosmicCrescendoUsage: { value: 75, options: [], category: "trinkets", type: "Entry", gameType: "Retail" },
  rubyWhelpShell: { value: "Untrained", options: ["Untrained", "AoE Heal", "ST Heal", "Haste", "Crit"], category: "trinkets", type: "selector", gameType: "Retail" },
  averageRaidHealth: { value: 90, options: [], category: "trinkets", type: "Entry", gameType: "Retail" },
  crucibleUpgrades: { value: "Fully Upgraded", options: ["Fully Upgraded", "Not Upgraded"], category: "trinkets", type: "selector", gameType: "Retail" },
  calculateEmbellishments: { value: true, options: [true, false], category: "embellishments", type: "selector", gameType: "Retail" },
  darkmoonHuntStat: { value: "Mastery", options: ["Mastery", "Versatility", "Crit", "Haste"], category: "embellishments", type: "selector", gameType: "Retail" },
  flaskChoice: { value: "Automatic", options: ["Automatic", "Crit", "Mastery", "Versatility", "Haste"], category: "topGear", type: "selector", gameType: "Retail" },
  liningUptime: { value: 60, options: [], category: "embellishments", type: "Entry", gameType: "Retail" },
  masteryEffectivenessShaman: { value: 20, options: [], category: "specSpecific", type: "Entry", gameType: "Retail", spec: "Restoration Shaman" },
  fightLengthShaman: { value: "Long", options: ["Long", "Short"], category: "specSpecific", type: "selector", gameType: "Retail", spec: "Restoration Shaman" },
  innervateCountShaman: { value: 0, options: [], category: "specSpecific", type: "Entry", gameType: "Retail", spec: "Restoration Shaman" },
};

const REQUIRED_SINGLE_SLOTS = [
  "Head",
  "Neck",
  "Shoulder",
  "Back",
  "Chest",
  "Wrist",
  "Hands",
  "Waist",
  "Legs",
  "Feet",
];

const SIMC_SLOT_TO_QE: Record<string, string> = {
  head: "Head",
  neck: "Neck",
  shoulder: "Shoulder",
  back: "Back",
  chest: "Chest",
  wrist: "Wrist",
  hands: "Hands",
  waist: "Waist",
  legs: "Legs",
  feet: "Feet",
  finger1: "Finger",
  finger2: "Finger",
  trinket1: "Trinket",
  trinket2: "Trinket",
  main_hand: "2H Weapon",
  off_hand: "Offhand",
};

function selectCastModel(
  player: QEPlayer,
  contentType: "Raid" | "Dungeon",
  heroTreeName?: string
): QECastModel | undefined {
  const models: QECastModel[] = player.castModels || [];
  const matchingContent = models.filter((m) => m && m.contentType === contentType);
  if (heroTreeName && matchingContent.length > 0) {
    const lowerHero = heroTreeName.toLowerCase();
    const byHero = matchingContent.find(
      (m) =>
        (m.heroTree && String(m.heroTree).toLowerCase().includes(lowerHero)) ||
        (m.modelName && String(m.modelName).toLowerCase().includes(lowerHero))
    );
    if (byHero) {
      player.setModelID(byHero.arrayID, contentType);
      return byHero;
    }
  }
  return player.getActiveModel(contentType) || matchingContent[0] || models[0];
}

function makePlaceholderItem(slot: string, idSuffix: number): QEItem {
  const item = new Item(999000 + idSuffix, `Empty ${slot}`, slot, false, "", 0, 1, "", "0");
  item.stats = { intellect: 0, haste: 0, crit: 0, mastery: 0, versatility: 0, leech: 0, stamina: 0 };
  item.softScore = 0;
  item.active = true;
  return item;
}

function cloneItem(it: QEItem): QEItem {
  const cloned: QEItem = Object.assign(Object.create(Object.getPrototypeOf(it)), it);
  if (it.stats && typeof it.stats === "object") {
    cloned.stats = { ...it.stats };
  }
  return cloned;
}

function buildLoadoutParts(
  lines: string[],
  parseLine: (line: string) => QEItem | null
): { nonWeapons: QEItem[]; wepCombo: QEItem[] } {
  const nonWeapons: QEItem[] = [];
  let mainHand: QEItem | null = null;
  let offHand: QEItem | null = null;

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line || !line.includes("id=")) continue;
    const parsed = parseLine(line);
    if (!parsed) continue;
    const item = cloneItem(parsed);

    const slotPrefix = line.split("=")[0].trim().toLowerCase();
    if (slotPrefix === "off_hand") {
      offHand = item;
    } else if (slotPrefix === "main_hand") {
      mainHand = item;
    } else if (item.slot === "Offhand" || item.slot === "Shield") {
      offHand = item;
    } else if (item.slot === "1H Weapon" || item.slot === "2H Weapon") {
      mainHand = item;
    } else {
      nonWeapons.push(item);
    }
  }

  // If an unknown main_hand item defaulted to "2H Weapon" while paired with an off-hand, coerce it to "1H Weapon".
  if (mainHand && offHand && mainHand.slot === "2H Weapon") {
    mainHand.slot = "1H Weapon";
  }

  // Ensure every slot required by QE TopGearEngine.createSets has at least one entry
  // so partial profiles (or brand-new items missing from QE's ItemDB) still score cleanly.
  const presentSlots = new Map<string, number>();
  for (const it of nonWeapons) {
    presentSlots.set(it.slot, (presentSlots.get(it.slot) || 0) + 1);
  }
  let placeholderSeq = 1;
  for (const reqSlot of REQUIRED_SINGLE_SLOTS) {
    if (!presentSlots.get(reqSlot)) {
      nonWeapons.push(makePlaceholderItem(reqSlot, placeholderSeq++));
    }
  }
  while ((presentSlots.get("Finger") || 0) < 2) {
    nonWeapons.push(makePlaceholderItem("Finger", placeholderSeq++));
    presentSlots.set("Finger", (presentSlots.get("Finger") || 0) + 1);
  }
  while ((presentSlots.get("Trinket") || 0) < 2) {
    nonWeapons.push(makePlaceholderItem("Trinket", placeholderSeq++));
    presentSlots.set("Trinket", (presentSlots.get("Trinket") || 0) + 1);
  }

  // Assign unique IDs for any identical placeholder rings/trinkets so createSets accepts them.
  const wepCombo: QEItem[] = [];
  if (mainHand && offHand) {
    wepCombo.push(mainHand, offHand);
  } else if (mainHand) {
    wepCombo.push(mainHand);
  } else {
    wepCombo.push(makePlaceholderItem("2H Weapon", placeholderSeq++));
  }

  return { nonWeapons, wepCombo };
}

function evaluateLoadout(
  lines: string[],
  parseLine: (line: string) => QEItem | null,
  player: QEPlayer,
  contentType: "Raid" | "Dungeon",
  baseHPS: number,
  castModel: QECastModel | undefined
): { score: number; rawHps: number } | null {
  const { nonWeapons, wepCombo } = buildLoadoutParts(lines, parseLine);
  const res = runTopGear(
    nonWeapons,
    [wepCombo],
    player,
    contentType,
    baseHPS,
    DEFAULT_SETTINGS,
    castModel,
    { flask: [] }
  );
  if (!res || !res.itemSet) {
    return null;
  }
  const hardScore = Number(res.itemSet.hardScore) || 0;
  const rawHps = Number(res.itemSet.setStats?.hps) || 0;
  return { score: hardScore, rawHps };
}

function main() {
  if (process.argv.includes("--version")) {
    process.stdout.write("qe-live-runner 1.0 (Questionably Epic Live Retail Engine)\n");
    return;
  }

  // Silence QE Live's internal console.log/warn noise so stdout stays strictly valid JSON.
  const origLog = console.log;
  const origWarn = console.warn;
  console.log = () => {};
  console.warn = () => {};

  try {
    const inputPath = process.argv[2];
    const rawInput = inputPath ? fs.readFileSync(inputPath, "utf8") : fs.readFileSync(0, "utf8");
    const req: RunnerRequest = JSON.parse(rawInput);

    const qeSpec = SPEC_ID_TO_QE[req.specId];
    if (!qeSpec) {
      throw new Error(`Spec ID ${req.specId} (${req.specName || "unknown"}) is not a supported QE Live healing specialization.`);
    }

    const contentType: "Raid" | "Dungeon" = req.contentType === "Dungeon" ? "Dungeon" : "Raid";
    const player = new Player(
      req.characterName || "Healer",
      qeSpec,
      1,
      (req.region || "US").toUpperCase(),
      req.realm || "Default",
      req.race || "Default",
      "default",
      "Retail"
    );

    const castModel = selectCastModel(player, contentType, req.heroTreeName);
    const warnings: string[] = [];
    const unknownItemIDs = new Set<string>();

    // Memoize parsed SimC lines across all candidates (250 loadouts usually share ~25-40 unique items).
    const itemCache = new Map<string, QEItem | null>();
    const parseLine = (line: string): QEItem | null => {
      if (itemCache.has(line)) {
        return itemCache.get(line) ?? null;
      }
      let parsed: QEItem | null = null;
      try {
        parsed = processItem(line, player, contentType, "Regular", DEFAULT_SETTINGS, false, false);
      } catch {
        parsed = null;
      }
      if (!parsed) {
        const idMatch = line.match(/id=(\d+)/);
        if (idMatch && !unknownItemIDs.has(idMatch[1])) {
          unknownItemIDs.add(idMatch[1]);
        }
        const slotPrefix = line.split("=")[0].trim().toLowerCase();
        const qeSlot = SIMC_SLOT_TO_QE[slotPrefix];
        if (qeSlot && idMatch) {
          parsed = new Item(Number(idMatch[1]), `Item #${idMatch[1]}`, qeSlot, false, "", 0, 292, "", "0");
          parsed.stats = { intellect: 0, haste: 0, crit: 0, mastery: 0, versatility: 0, leech: 0, stamina: 0 };
          parsed.softScore = 0;
        }
      }
      if (parsed) {
        parsed.active = true;
      }
      itemCache.set(line, parsed);
      return parsed;
    };

    // Populate player's baseline activeItems & activeStats using cloned items so itemCache is never mutated.
    player.activeItems = [];
    for (const line of req.baseline || []) {
      const it = parseLine(line.trim());
      if (it) {
        const equippedCopy = cloneItem(it);
        equippedCopy.isEquipped = true;
        player.addActiveItem(equippedCopy);
      }
    }
    player.updatePlayerStats();

    const baseHPS = player.getHPS(contentType) || castModel?.fightInfo?.hps || 350000;
    const baseEval = evaluateLoadout(req.baseline || [], parseLine, player, contentType, baseHPS, castModel);
    if (!baseEval || baseEval.score <= 0) {
      throw new Error("QE Live engine could not evaluate baseline gear loadout.");
    }

    // Use QE's native CastModel HPS when available (CastModel / Sequences), or convert hardScore into
    // equivalent HPS scaled to the spec's model baseline so percentage gains match QE Live identically!
    const useRawHps = baseEval.rawHps > 1000 && castModel?.modelType?.[contentType] === "CastModel";
    const scaleScore = (ev: { score: number; rawHps: number }): number => {
      if (useRawHps && baseEval.score > 0) {
        // Combine full hardScore ratio (which includes mana, ally buffs, leech, and dungeon DPS)
        // anchored at the CastModel's realistic HPS magnitude without mixing units.
        return (ev.score / baseEval.score) * baseEval.rawHps;
      }
      return ev.score;
    };

    const baselineScore = scaleScore(baseEval);
    const candidateScores: Record<string, number> = {};
    let failedCandidates = 0;

    for (const cand of req.candidates || []) {
      try {
        const ev = evaluateLoadout(cand.lines || [], parseLine, player, contentType, baseHPS, castModel);
        if (ev && ev.score > 0) {
          candidateScores[cand.id] = scaleScore(ev);
        }
      } catch {
        failedCandidates++;
      }
    }

    if (failedCandidates > 0) {
      warnings.push(`Skipped ${failedCandidates} candidate loadout(s) that raised an error in QE Live.`);
    }

    if (unknownItemIDs.size > 0) {
      warnings.push(
        `QE Live's item database did not recognize ${unknownItemIDs.size} item ID(s) (${Array.from(unknownItemIDs).slice(0, 5).join(", ")}); scored with placeholder stats.`
      );
    }

    const resp: RunnerResponse = {
      engine: "qe-live",
      metric: "hps",
      contentType,
      modelName: `${qeSpec}${castModel?.modelName ? ` (${castModel.modelName})` : ""}`,
      baselineScore,
      candidateScores,
      warnings: warnings.length > 0 ? warnings : undefined,
    };

    console.log = origLog;
    console.warn = origWarn;
    process.stdout.write(JSON.stringify(resp));
  } catch (err: unknown) {
    console.log = origLog;
    console.warn = origWarn;
    const msg = err instanceof Error && err.stack ? err.stack : String(err);
    process.stderr.write(msg);
    process.exit(1);
  }
}

main();

