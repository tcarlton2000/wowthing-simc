export type UpgradeMode = 'existing' | 'gold-only' | 'all-currency';

export type UpgradeTrackName = 'Adventurer' | 'Veteran' | 'Champion' | 'Hero' | 'Myth';

export interface TierAppearanceOptions {
  enabled: boolean;
  tracks: UpgradeTrackName[];
  catalyzeForAppearances?: boolean;
}

export type BagFodderMode = 'off' | 'strict' | 'prefer-savings' | 'proactive';

export interface BagFodderOptions {
  mode: BagFodderMode;
  proactiveLeftovers?: boolean;
  holdFullPriceUntilAll9?: boolean;
}

export type CatalystMinTrack = 'Veteran' | 'Champion' | 'Hero' | 'Myth';

export interface CatalystOptions {
  enabled: boolean;
  minTrack: CatalystMinTrack;
  maxCharges: number;
  allowedSlots: number[];
}

export interface CatalystStep {
  instanceId: string;
  slotName: string;
  fromItemId: number;
  fromItemName: string;
  toItemId: number;
  toItemName: string;
  trackName: string;
  itemLevel: number;
  forAppearance?: boolean;
  inBags?: boolean;
}

export interface UpgradeInfo {
  trackId: number;
  trackName: string;
  currentRank: number;
  maxRank: number;
  bonusId: number;
  trackBonusIds: number[];
  currentSeason: boolean;
}

export interface GearItem {
  instanceId: string;
  source: 'equipped' | 'bag';
  slot: number;
  bagId?: number;
  itemId: number;
  name: string;
  itemLevel: number;
  quality: number;
  context?: number;
  craftedQuality?: number;
  inventoryType: number;
  classId: number;
  subclassId: number;
  primaryStat: number;
  limitCategory?: number;
  limitCount?: number;
  unique?: number;
  isEmbellished?: boolean;
  bonusIds?: number[];
  enchantmentIds?: number[];
  gemIds?: number[];
  craftedStats?: number[];
  upgrade?: UpgradeInfo;
}

export interface CurrencyBalance {
  currencyId: number;
  name: string;
  quantity: number;
  max: number;
  totalQuantity: number;
  weekQuantity: number;
  weekMax: number;
}

export interface TalentNode {
  nodeId: number;
  rank: number;
  spellId: number;
}

export interface SpecBuild {
  specId: number;
  specName: string;
  specSlug: string;
  role: string;
  heroTreeId?: number;
  heroTreeName?: string;
  loadoutCode: string;
  source: string;
  isActive: boolean;
  talentNodes?: TalentNode[];
}

export interface CharacterProfile {
  id: number;
  name: string;
  realmId: number;
  realmName: string;
  realmSlug: string;
  region: string;
  level: number;
  classId: number;
  className: string;
  classSlug: string;
  raceId: number;
  raceName: string;
  raceSlug: string;
  faction: number;
  activeSpecId: number;
  specName: string;
  specSlug: string;
  role: string;
  equippedItemLevel: number;
  gold: number;
  warbankGold: number;
  talentLoadoutCode: string;
  talentSource: string;
  talentNodes?: TalentNode[];
  availableSpecs?: SpecBuild[];
  fallbackClassTalents?: string;
  fallbackSpecTalents?: string;
  fallbackHeroTalents?: string;
  equippedItems: Record<string, GearItem>;
  bagItems: GearItem[];
  highestItemLevel: Record<string, number>;
  currencies: Record<string, CurrencyBalance>;
  completedAchievements?: Record<string, number>;
  publicMode: boolean;
  warnings?: string[];
  lastApiModified?: number;
  lastSeenAddon?: number;
  fetchedAt: string;
}

export interface UserCharactersResponse {
  username: string;
  publicMode: boolean;
  warbankGold: number;
  lastApiCheck?: string;
  lastModified?: number;
  characters: CharacterProfile[];
  notices?: string[];
}

export interface PrepareCharacterResponse {
  character: CharacterProfile;
  rawSimc: string;
  slotHighWater: Record<string, number>;
  warbandDiscounts: Record<string, boolean>;
  availableCatalystCharges?: number;
}

export interface TrackRule {
  trackId: number;
  name: string;
  tierOrder: number;
  crestCurrencyId: number;
  crestName: string;
  crestsPerRank: number;
  goldPerRank: number;
  itemLevels: number[];
}

export interface SeasonRules {
  seasonKey: string;
  displayName: string;
  catalystCurrencyId?: number;
  catalystCurrencyName?: string;
  upConversionCost: number;
  upConversionYield: number;
  warbandDiscountPct: number;
  tracks: TrackRule[];
}

export interface SimSettings {
  engine?: 'simc' | 'qe-live';
  contentType?: 'Raid' | 'Dungeon';
  fightStyle: string;
  enableDungeonSlice?: boolean;
  targets: number;
  durationSec: number;
  targetError: number;
  iterations: number;
  bloodlust: boolean;
  arcaneIntellect: boolean;
  battleShout: boolean;
  fortitude: boolean;
  markOfTheWild: boolean;
  chaosBrand: boolean;
  mysticTouch: boolean;
  skyfury: boolean;
  huntersMark: boolean;
  bleeding: boolean;
  flask: string;
  food: string;
  augmentRune: boolean;
  potion: string;
}

export interface HealthResponse {
  status: string;
  dbOk: boolean;
  simcOk: boolean;
  qeOk?: boolean;
  armoryOk?: boolean;
  simcVersion?: string;
  qeVersion?: string;
  simcError?: string;
  dbError?: string;
}

export interface SimJob {
  id: string;
  characterName: string;
  realmSlug: string;
  region: string;
  specName: string;
  upgradeMode: UpgradeMode;
  status: 'queued' | 'running' | 'completed' | 'cancelled' | 'failed';
  stage: string;
  progressPct: number;
  totalCombinations: number;
  settingsJson: string;
  errorMessage?: string;
  createdAt: number;
  updatedAt: number;
  completedAt?: number;
}

export interface GearSwap {
  slotName: string;
  fromItemId?: number;
  fromItemName?: string;
  fromItemLevel?: number;
  toItemId: number;
  toItemName: string;
  toItemLevel: number;
  upgradedFromIlvl?: number;
  isItemSwap: boolean;
  isUpgraded: boolean;
  isCatalyzed?: boolean;
  catalyzedFromName?: string;
}

export interface CrestConversion {
  fromCurrencyId: number;
  fromName: string;
  fromSpent: number;
  toCurrencyId: number;
  toName: string;
  toReceived: number;
}

export interface UpgradeStep {
  instanceId: string;
  itemId: number;
  itemName: string;
  slotName: string;
  trackName: string;
  fromRank: number;
  toRank: number;
  fromItemLevel: number;
  toItemLevel: number;
  crestCurrencyId?: number;
  crestName?: string;
  crestCost: number;
  goldCost: number;
  isBootstrap?: boolean;
  isAppearance?: boolean;
  isProactiveFodder?: boolean;
}

export interface BudgetSummary {
  affordable: boolean;
  totalGoldCost: number;
  crestsSpent: Record<string, number>;
  conversions?: CrestConversion[];
  steps?: UpgradeStep[];
  catalystChargesSpent?: number;
  catalystSteps?: CatalystStep[];
  fodderCrestsSaved?: number;
  fodderCrestsSavedByCurrency?: Record<string, number>;
}

export interface RankedLoadout {
  candidateId: string;
  meanDps: number;
  dpsDelta: number;
  dpsDeltaPct: number;
  swaps: GearSwap[] | null;
  budget: BudgetSummary;
  winningSimc?: string;
}

export interface BagCleanupItem {
  instanceId: string;
  itemId: number;
  itemName: string;
  slotName: string;
  itemLevel: number;
  trackName?: string;
  category: 'not-equippable' | 'duplicate' | 'obsolete' | 'outscaled' | string;
  reason: string;
}

export interface OptimizationResult {
  engine?: 'simc' | 'qe-live';
  metric?: 'dps' | 'hps';
  modelName?: string;
  contentType?: 'Raid' | 'Dungeon';
  baselineDps: number;
  winning: RankedLoadout;
  topCandidates: RankedLoadout[];
  totalCombinations: number;
  rawSearchSpace: number;
  pruned: boolean;
  pruneExplanation?: string;
  warnings?: string[];
  bagCleanup?: BagCleanupItem[];
  bagCleanupCrossCheckedSpecs?: string[];
  durationMs: number;
}

export interface SimJobDetailResponse {
  job: SimJob;
  result?: OptimizationResult;
}

export interface SimJobListResponse {
  jobs: SimJob[];
  total?: number;
  page?: number;
  pageSize?: number;
  totalPages?: number;
}

