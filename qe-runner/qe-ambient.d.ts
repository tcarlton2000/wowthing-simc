declare const process: {
  argv: string[];
  stdout: { write(chunk: string): boolean };
  stderr: { write(chunk: string): boolean };
  exit(code?: number): never;
};

declare const console: {
  log(...args: unknown[]): void;
  warn(...args: unknown[]): void;
};

interface QEItemStats {
  intellect: number;
  haste: number;
  crit: number;
  mastery: number;
  versatility: number;
  leech: number;
  stamina: number;
  [stat: string]: number;
}

interface QEItem {
  id: number;
  name: string;
  slot: string;
  stats: QEItemStats;
  softScore: number;
  active: boolean;
  isEquipped?: boolean;
}

interface QECastModel {
  arrayID: number;
  contentType: "Raid" | "Dungeon" | string;
  heroTree?: string;
  modelName?: string;
  modelType?: Record<string, string>;
  fightInfo?: { hps?: number };
}

interface QESettingEntry {
  value: number | boolean | string;
  options: Array<number | boolean | string>;
  category: string;
  type: string;
  gameType: string;
  spec?: string;
}

type QESettingsMap = Record<string, QESettingEntry>;

interface QEPlayer {
  castModels?: QECastModel[];
  activeItems: QEItem[];
  setModelID(arrayID: number, contentType: "Raid" | "Dungeon"): void;
  getActiveModel(contentType: "Raid" | "Dungeon"): QECastModel | undefined;
  addActiveItem(item: QEItem): void;
  updatePlayerStats(): void;
  getHPS(contentType: "Raid" | "Dungeon"): number;
}

interface QETopGearResult {
  itemSet?: {
    hardScore?: number;
    setStats?: { hps?: number };
  };
}

declare module "fs" {
  export function readFileSync(path: string | number, encoding: "utf8"): string;
}

declare module "General/Engine/SPECS" {
  const SPEC: {
    RESTODRUID: string;
    PRESEVOKER: string;
    MISTWEAVERMONK: string;
    RESTOSHAMAN: string;
    HOLYPRIEST: string;
    DISCPRIEST: string;
    HOLYPALADIN: string;
  };
  export default SPEC;
}

declare module "General/Items/Item" {
  class Item implements QEItem {
    id: number;
    name: string;
    slot: string;
    stats: QEItemStats;
    softScore: number;
    active: boolean;
    isEquipped?: boolean;
    constructor(
      id: number,
      name: string,
      slot: string,
      socket: boolean,
      tertiary: string,
      softScore: number,
      level: number,
      bonusIDs: string,
      uniqueEquip: string
    );
  }
  export default Item;
}

declare module "General/Modules/Player/Player" {
  class Player implements QEPlayer {
    castModels?: QECastModel[];
    activeItems: QEItem[];
    constructor(
      name: string,
      spec: string,
      charID: number,
      region: string,
      realm: string,
      race: string,
      statWeights: string,
      gameType: string
    );
    setModelID(arrayID: number, contentType: "Raid" | "Dungeon"): void;
    getActiveModel(contentType: "Raid" | "Dungeon"): QECastModel | undefined;
    addActiveItem(item: QEItem): void;
    updatePlayerStats(): void;
    getHPS(contentType: "Raid" | "Dungeon"): number;
  }
  export default Player;
}

declare module "General/Items/GearImport/SimCImportEngine" {
  export function processItem(
    line: string,
    player: QEPlayer,
    contentType: "Raid" | "Dungeon",
    itemType: string,
    settings: QESettingsMap,
    vault: boolean,
    catalyst: boolean
  ): QEItem | null;
}

declare module "General/Modules/TopGear/Engine/TopGearEngine" {
  export function runTopGear(
    itemList: QEItem[],
    wepCombos: QEItem[][],
    player: QEPlayer,
    contentType: "Raid" | "Dungeon",
    baseHPS: number,
    settings: QESettingsMap,
    castModel: QECastModel | undefined,
    extra: { flask: string[] }
  ): QETopGearResult | null;
}
