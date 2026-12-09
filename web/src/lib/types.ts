// Mirrors schemas in api/openapi.yaml, which is the source of truth.
// Keep the two in step when the API changes.

export type Role = "gm" | "player";

/** A permission a role can grant (see roles.Catalog on the server). */
export type Permission =
  | "administrator"
  | "manage_settings"
  | "manage_signin"
  | "manage_galaxy"
  | "manage_war"
  | "view_audit"
  | "approve_players"
  | "manage_invites"
  | "ban_players"
  | "manage_accounts"
  | "manage_roles"
  | "write_posts"
  | "publish_posts"
  | "moderate_clans"
  | "found_clans"
  | "manage_ai"
  | AIPermission;

/**
 * What a player's AI assistant may read or write, by area. Administrator
 * doesn't imply these, and each does nothing unless the player also has
 * the area's own permission (PermissionInfo.needs).
 */
export type AIPermission =
  | "ai_read_war_map"
  | "ai_read_account"
  | "ai_read_war"
  | "ai_write_war"
  | "ai_read_galaxy"
  | "ai_write_galaxy"
  | "ai_read_news"
  | "ai_write_news"
  | "ai_publish_news"
  | "ai_read_players"
  | "ai_write_players"
  | "ai_read_audit";

export type AIMode = "read" | "write";

/** A role a player holds. */
export interface HeldRole {
  id: number;
  name: string;
  color: string;
  public: boolean;
  expires_at?: string;
}

export interface AdminRole {
  id: number;
  name: string;
  color: string;
  position: number;
  permissions: Permission[];
  public: boolean;
  builtin: "" | "everyone" | "gamemaster";
  holders: number;
  can_manage: boolean;
}

export interface PermissionInfo {
  id: Permission;
  group: string;
  label: string;
  help: string;
  staff: boolean;
  /** For an AI permission: the area and mode it lets assistants use. */
  ai_area?: string;
  ai_mode?: AIMode;
  /** For an AI permission: the permissions a player needs one of for it to do anything. */
  needs?: Permission[];
  /** Assistants have tools for it yet. */
  ai_tools?: boolean;
}

export interface RoleList {
  roles: AdminRole[];
  permissions: PermissionInfo[];
}
export type Status = "pending" | "active";
export type Registration = "open" | "invite" | "approval" | "oidc";
export type BanCategory = "cheating" | "harassment" | "griefing" | "other";

export interface ApiErrorBody {
  error: string;
  message: string;
  details?: Record<string, unknown>;
}

export interface Ban {
  category: BanCategory;
  reason: string;
  created_at: string;
  expires_at?: string;
}

export interface AdminKey {
  fingerprint: string;
  claimed: boolean;
  added_at: string;
  last_used_at?: string;
}

export interface AdminIdentity {
  provider: string;
  provider_name: string;
  display: string;
}

export interface AdminPlayer {
  id: string;
  name: string;
  keys: AdminKey[];
  identities: AdminIdentity[];
  passkeys: number;
  /** Highest first, including roles whose end date has passed. */
  roles: HeldRole[];
  status: Status;
  trust_level: number;
  missions_completed: number;
  logged_in: boolean;
  created_at: string;
  ban?: Ban;
}

export interface RulesetRef {
  id: string;
  version: string;
  sha256: string;
  path?: string;
}

export interface AdminRulesetInfo {
  id: string;
  name: string;
  version: string;
  sha256: string;
  edited: boolean;
  editable: boolean;
  configured: RulesetRef;
  base?: RulesetRef;
  configured_changed?: boolean;
}

export type WarStatusName = 'preparing' | 'running' | 'ended';
export type WarOutcome = 'victory' | 'defeat' | 'ended';

export interface WarStatus {
  status: WarStatusName;
  next_tick_at?: string;
  paused: boolean;
  tick: number;
  turn_hours: number;
  last_tick_at?: string;
  planets: number;
}

export interface AdminOverview {
  galaxy_name: string;
  registration: Registration;
  server_version: string;
  me: AdminPlayer;
  permissions: Permission[];
  players: { pending: number; active: number; gms: number; banned: number };
  war: WarStatus;
  ruleset: AdminRulesetInfo;
  overridden_settings: string[];
  warnings: string[];
}

export interface AIToken {
  id: string;
  player_id: string;
  player_name?: string;
  name: string;
  /** The assistant got it by having the player sign in through it. */
  signed_in?: boolean;
  /** The areas it may use, as "<area>:read" or "<area>:write". */
  scopes: string[];
  created_at: string;
  expires_at?: string;
  last_used_at?: string;
}

export interface AITokenCreated {
  token: AIToken;
  secret: string;
}

/** An AI assistant asking the player to let it act for them. */
export interface AIConnectInfo {
  client_name: string;
  redirect_uri: string;
  redirect_host: string;
  deny_url: string;
  /** The areas the assistant asked for; empty when it named none. */
  requested: string[];
}

/** Reading or writing an area, as a player's roles allow it. */
export interface AIAreaMode {
  scope: string;
  label: string;
  help: string;
  /** The player's roles let assistants do this now. */
  allowed: boolean;
  /** Assistants have tools for it yet. */
  tools: boolean;
}

/** A part of the galaxy an assistant may read or write. */
export interface AIArea {
  id: string;
  label: string;
  read?: AIAreaMode;
  write?: AIAreaMode;
}

export interface AIConnectApproved {
  redirect_url: string;
}

export interface Invite {
  code: string;
  created_by: string;
  created_by_name: string;
  uses_left: number;
  created_at: string;
  expires_at?: string;
}

export interface Position {
  x: number;
  y: number;
}

export interface Faction {
  id: string;
  name: string;
  kind: "player" | "enemy";
  color?: string;
  description?: string;
}

export interface NamedEntry {
  id: string;
  name: string;
  description?: string;
}

export interface AdminPlanet {
  id: string;
  name: string;
  sector: string;
  biome: string;
  position: Position;
  mission_types: string[];
  description?: string;
  resistance: number;
  start_owner: string;
  start_liberation?: number;
  owner: string;
  liberation: number;
  size?: number;
  hidden?: boolean;
}

export interface Biome extends NamedEntry {
  color?: string;
}

export interface AdminSector extends NamedEntry {
  label_position?: Position;
  border?: Position[];
}

export interface MapRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface MapStartView {
  center: Position;
  zoom: number;
}

export type LayerName =
  | "sectors"
  | "sector_labels"
  | "supply_lines"
  | "planet_labels"
  | "liberation"
  | "grid";
export type MapLayers = Record<LayerName, boolean>;

/** The ruleset's map settings, as written: every field optional. */
export interface MapSettings {
  bounds?: MapRect;
  background?: { color?: string; image?: string; image_opacity?: number };
  grid?: { spacing: number };
  planet_scale?: number;
  territory_radius?: number;
  layers?: Partial<MapLayers>;
  view?: MapStartView;
  max_zoom?: number;
  colors?: MapColors;
  /** Left out to use the style's. */
  territory_opacity?: number;
  style?: MapStyle;
  /** Map units; left out to use the style's. */
  territory_rounding?: number;
  /** Map units; left out to use the style's. */
  territory_gap?: number;
}

/** How the map draws sectors. */
export type MapStyle = "classic" | "atlas" | "tactical" | "nebula";

/** Map colors; each one left out follows the website's theme. */
export interface MapColors {
  supply_lines?: string;
  borders?: string;
  sector_labels?: string;
  liberation?: string;
  attack?: string;
  selection?: string;
}

export interface SectorTerritory {
  id: string;
  label_position: Position;
  drawn: boolean;
  cells: [number, number][][];
  /** The planet each cell belongs to; "" for a hand-drawn border. */
  cell_planets: string[];
  borders: [number, number, number, number][];
  /** The rounded territory, pulled in by half the gap: even-odd rings. */
  outline: [number, number][][];
  /** The outline split between the sector's planets. */
  areas: { planet: string; rings: [number, number][][] }[];
}

/** Where two planets' cells meet: [x1, y1, x2, y2]. */
export interface PlanetEdge {
  planets: [string, string];
  line: [number, number, number, number];
}

/** How to draw the map: settings with defaults filled in, and territories. */
export interface MapLayout {
  ruleset_version: string;
  bounds: MapRect;
  /** No color means the website's background. */
  background: { color?: string; image_url?: string; image_opacity: number };
  grid_spacing: number;
  planet_scale: number;
  territory_radius: number;
  territory_opacity: number;
  style: MapStyle;
  territory_rounding: number;
  territory_gap: number;
  colors: MapColors;
  layers: MapLayers;
  view: MapStartView;
  max_zoom: number;
  sectors: SectorTerritory[];
  planet_edges: PlanetEdge[];
}

export interface AdminFaction extends Faction {
  /** Enemy factions only, 0 to 1. */
  aggression?: number;
}

export interface AdminGalaxy {
  ruleset: AdminRulesetInfo;
  map: MapSettings;
  factions: AdminFaction[];
  sectors: AdminSector[];
  biomes: Biome[];
  mission_types: NamedEntry[];
  planets: AdminPlanet[];
  supply_lines: [string, string][];
}

export interface PlanetDefinition {
  name: string;
  sector: string;
  biome: string;
  position: Position;
  owner: string;
  liberation?: number;
  resistance?: number;
  mission_types?: string[];
  description?: string;
  links?: string[];
  size?: number;
  hidden?: boolean;
}

export type SettingValue =
  | string
  | number
  | boolean
  | SiteTerm
  | string[]
  | { label: string; url: string }[];

export type SettingKind =
  | "string"
  | "enum"
  | "integer"
  | "number"
  | "boolean"
  | "color"
  | "font"
  | "image"
  | "term"
  | "list"
  | "links"
  | "text";

export interface AdminSetting {
  key: string;
  group: string;
  label: string;
  help: string;
  kind: SettingKind;
  /** A website setting: config_value is its built-in default. */
  site: boolean;
  /** The value may be "", meaning automatic. */
  optional?: boolean;
  options?: string[];
  min?: number;
  max?: number;
  value: SettingValue;
  config_value: SettingValue;
  overridden: boolean;
  updated_by?: string;
  updated_by_name?: string;
  updated_at?: string;
}

export interface AdminSettings {
  settings: AdminSetting[];
  config: { key: string; value: string }[];
}

export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  actor_name?: string;
  action: string;
  details: Record<string, unknown>;
}

export interface AuditPage {
  entries: AuditEntry[];
  next_before?: number;
}

// Sign-in.

export interface ProviderRef {
  id: string;
  name: string;
}

export interface Manifest {
  name: string;
  public_url: string;
  server_version: string;
  server_key: string;
  registration: Registration;
  auth: {
    passkeys: boolean;
    providers: ProviderRef[];
    browser_login: string;
  };
}

export interface Profile {
  id: string;
  name: string;
  /** "gm" for a player with Administrator; kept for older clients. */
  role: Role;
  /** Held now, highest first, without Everyone. */
  roles: HeldRole[];
  permissions: Permission[];
  admin_panel: boolean;
  clan?: ProfileClan;
  progress: { xp: number; level: number; currency: number; unlocks: string[] };
  trust_level: number;
  probation: boolean;
  missions_completed: number;
  created_at: string;
}

export interface Session {
  token: string;
  expires_at: string;
  player: Profile;
}

export interface PendingApproval {
  status: "pending_approval";
  player_id: string;
}

export interface KeyCredential {
  fingerprint: string;
  added_at: string;
  last_used_at?: string;
}

export interface PasskeyCredential {
  id: string;
  name: string;
  added_at: string;
  last_used_at?: string;
}

export interface IdentityCredential {
  id: string;
  provider: string;
  provider_name: string;
  display: string;
  added_at: string;
  last_used_at?: string;
}

export interface Credentials {
  keys: KeyCredential[];
  passkeys: PasskeyCredential[];
  identities: IdentityCredential[];
}

export type ProviderKind = "oidc" | "oauth2";

export interface ProviderFields {
  kind: ProviderKind;
  name: string;
  enabled: boolean;
  position?: number;
  client_id: string;
  scopes: string[];
  issuer?: string;
  auth_url?: string;
  token_url?: string;
  userinfo_url?: string;
  id_field?: string;
  name_field?: string;
}

export interface ProviderInput extends ProviderFields {
  client_secret?: string;
}

export interface AdminProvider extends ProviderFields {
  id: string;
  position: number;
  has_secret: boolean;
  accounts: number;
  updated_by: string;
  updated_at: string;
}

export interface AdminAuth {
  callback_url: string;
  passkeys: {
    enabled: boolean;
    rp_id: string;
    origin: string;
    problem?: string;
  };
  providers: AdminProvider[];
}

/** What the map needs to draw a planet. */
export interface MapPlanet {
  id: string;
  name: string;
  owner: string;
  liberation: number;
  position: Position;
  sector?: string;
  biome?: string;
  size?: number;
  hidden?: boolean;
}

export interface Planet extends MapPlanet {
  sector: string;
  biome: string;
  mission_types: string[];
  description?: string;
  /** An enemy planet the players can attack now. */
  attackable: boolean;
}

export interface DefenseEvent {
  id: number;
  planet: string;
  attacker: string;
  progress: number;
  target_progress: number;
  deadline: string;
  started_at: string;
}

export type WarEventKind =
  | 'war_started'
  | 'war_paused'
  | 'war_resumed'
  | 'war_ended'
  | 'planet_captured'
  | 'planet_lost'
  | 'attack_started'
  | 'attack_held'
  | 'attack_cancelled';

export interface WarEvent {
  id: number;
  tick: number;
  at: string;
  kind: WarEventKind;
  planet?: string;
  faction?: string;
  attack?: number;
  outcome?: WarOutcome;
  reason?: string;
}

export interface MajorOrder {
  id: number;
  kind: string;
  params: Record<string, unknown>;
  reward: number;
  deadline: string;
}

export interface WarState {
  status: WarStatusName;
  outcome?: WarOutcome;
  started_at?: string;
  ended_at?: string;
  next_tick_at?: string;
  attack_scope: AttackScope;
  events: WarEvent[];
  tick: number;
  paused: boolean;
  last_tick_at?: string | null;
  turn_hours: number;
  ruleset_version: string;
  enlisted: number;
  factions: Faction[];
  sectors: NamedEntry[];
  biomes: Biome[];
  mission_types: NamedEntry[];
  planets: Planet[];
  supply_lines: [string, string][];
  defense_events: DefenseEvent[];
  major_orders: MajorOrder[];
}

export interface HistoryPoint {
  tick: number;
  liberation: number;
  owner: string;
  recorded_at: string;
}

export interface PlanetHistory {
  planet: string;
  points: HistoryPoint[];
}

export interface SiteTerm {
  one: string;
  other: string;
}

export interface SitePalette {
  background: string;
  panel: string;
  panel_raised: string;
  line: string;
  text: string;
  muted: string;
  accent: string;
  good: string;
  warn: string;
  bad: string;
}

export interface SiteFont {
  /** A bundled font's ID, or "file" for an uploaded one. */
  id: string;
  url?: string;
}

export type HomeSection =
  | "control"
  | "fronts"
  | "news"
  | "join"
  | "sectors"
  | "factions";

/** The website's look and names, as GMs set them in Settings. */
export interface Site {
  title: string;
  logo_url?: string;
  favicon_url?: string;
  description: string;
  preview_image_url?: string;
  footer_links: { label: string; url: string }[];
  scheme: "dark" | "light" | "auto";
  colors: { dark: SitePalette; light: SitePalette };
  fonts: { body: SiteFont; headings: SiteFont; mono: SiteFont };
  font_size: number;
  sector_labels_uppercase: boolean;
  terms: Record<string, SiteTerm>;
  words: Record<string, string>;
  home: {
    sections: HomeSection[];
    show_player_count: boolean;
    join_text: string;
  };
  nav: {
    map: string;
    news: string;
    clans: string;
    account: string;
    admin: string;
  };
  format: { locale: string; clock: "browser" | "24h" | "12h" };
  theme_css_url: string;
  custom_css_url?: string;
  custom_css_admin: boolean;
}

/** A published news post. The body is Markdown. */
export interface Post {
  id: number;
  title: string;
  body: string;
  pinned: boolean;
  published_at: string;
  updated_at: string;
}

export interface PostPage {
  posts: Post[];
  total: number;
}

export type PostStatus = "draft" | "published" | "archived";

/** A post as GMs see it; state is "scheduled" for a published post whose time is ahead. */
export interface AdminPost {
  id: number;
  title: string;
  body: string;
  pinned: boolean;
  status: PostStatus;
  state: PostStatus | "scheduled";
  publish_at?: string | null;
  created_by: string;
  created_by_name: string;
  created_at: string;
  updated_by: string;
  updated_by_name: string;
  updated_at: string;
}

export interface PostDraft {
  title: string;
  body: string;
  pinned: boolean;
  status: PostStatus;
  publish_at?: string | null;
  publish_now?: boolean;
}

export type JoinMode = "open" | "request" | "invite";
export type ClanPermission =
  | "edit_clan"
  | "recruit"
  | "remove_members"
  | "manage_ranks";

export interface ProfileClan {
  id: number;
  name: string;
  tag: string;
  logo_url?: string;
  rank: string;
}

export interface ClanSummary {
  id: number;
  name: string;
  tag: string;
  faction: string;
  join_mode: JoinMode;
  members: number;
  logo_url?: string;
}

export interface ClanList {
  clans: ClanSummary[];
  max_members: number;
}

export interface ClanRank {
  id: number;
  name: string;
  color: string;
  position: number;
  kind: "" | "leader" | "member";
  permissions: ClanPermission[];
}

export interface ClanMember {
  /** The membership's ID, not an account ID. */
  id: number;
  name: string;
  rank_id: number;
  joined_at: string;
  /** Public galaxy roles. */
  roles: HeldRole[];
}

export interface ClanViewer {
  member_id?: number;
  rank_id?: number;
  permissions: ClanPermission[];
  leader: boolean;
  moderator: boolean;
  requested: boolean;
  in_clan: boolean;
}

export interface ClanDetail {
  id: number;
  name: string;
  tag: string;
  faction: string;
  faction_name: string;
  description: string;
  join_mode: JoinMode;
  logo_url?: string;
  created_at: string;
  max_members: number;
  /** Highest first. */
  ranks: ClanRank[];
  /** Oldest first. */
  members: ClanMember[];
  rank_permissions: { id: ClanPermission; label: string; help: string }[];
  viewer?: ClanViewer;
}

export interface ClanRequest {
  id: number;
  name: string;
  message: string;
  created_at: string;
}

export interface ClanInvite {
  code: string;
  uses_left: number;
  expires_at?: string;
  created_at: string;
  created_by_name: string;
}

export interface ClanJoinResult {
  /** False when the player asked to join instead. */
  joined: boolean;
  clan: ClanDetail;
}

export type AttackScope = 'front_line' | 'any';

export interface EnemyRules {
  automatic: boolean;
  attacks_per_day: number | null;
  max_active: number;
  hours_between: number;
  start_after_hours: number;
  targeting: 'border' | 'any';
  choice: 'random' | 'newest' | 'exposed';
  protected: string[];
  duration_hours: number;
  target: number;
  decay_per_hour: number;
  loss_liberation: number;
}

export interface EndRules {
  capture_all: boolean;
  victory_planets: string[];
  no_planets_left: boolean;
  defeat_planets: string[];
  max_turns: number;
  end_at?: string | null;
}

export interface WarRules {
  attack_scope: AttackScope;
  enemies: Record<string, EnemyRules>;
  end: EndRules;
}

export interface WarFaction {
  id: string;
  name: string;
  kind: 'player' | 'enemy';
  color?: string;
  aggression?: number;
  attacks_per_day?: number;
}

export interface WarPlanet {
  id: string;
  name: string;
  owner: string;
  liberation: number;
  resistance: number;
  hidden: boolean;
  attackable: boolean;
  under_attack: boolean;
}

export interface AdminAttack {
  id: number;
  planet: string;
  attacker: string;
  progress: number;
  target_progress: number;
  decay_per_hour: number;
  loss_liberation: number;
  deadline: string;
  status: 'active' | 'held' | 'lost' | 'cancelled';
  source: 'enemy' | 'gm';
  started_by?: string;
  started_at: string;
  started_tick: number;
  resolved_at?: string;
  resolved_tick?: number;
}

export interface AdminWar {
  status: WarStatusName;
  outcome?: WarOutcome;
  tick: number;
  started_tick: number;
  paused: boolean;
  started_at?: string;
  ended_at?: string;
  last_tick_at?: string;
  next_tick_at?: string;
  turn_hours: number;
  war_speed: number;
  expected_players: number;
  active_players: number;
  pending_contributions: number;
  rules: WarRules;
  rules_updated_by?: string;
  rules_updated_at?: string;
  factions: WarFaction[];
  planets: WarPlanet[];
  attacks: AdminAttack[];
}

export interface WarTurnResult {
  tick: number;
  contributions: number;
  active_players: number;
  captured: string[];
  lost: string[];
  attacks_held: number;
  attacks_lost: number;
  attacks_begun: number;
  ended: boolean;
  outcome?: WarOutcome;
}
