// Mirrors the admin schemas in api/openapi.yaml, which is the source of
// truth. Keep the two in step when the API changes.

export type Role = 'gm' | 'player';
export type Status = 'pending' | 'active';
export type Registration = 'open' | 'invite' | 'approval' | 'oidc';
export type BanCategory = 'cheating' | 'harassment' | 'griefing' | 'other';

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

export interface AdminPlayer {
	fingerprint: string;
	name: string;
	role: Role;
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

export interface WarStatus {
	paused: boolean;
	tick: number;
	tick_minutes: number;
	last_tick_at?: string;
	planets: number;
}

export interface AdminOverview {
	galaxy_name: string;
	registration: Registration;
	server_version: string;
	me: AdminPlayer;
	players: { pending: number; active: number; gms: number; banned: number };
	war: WarStatus;
	ruleset: AdminRulesetInfo;
	overridden_settings: string[];
	warnings: string[];
}

export interface Invite {
	code: string;
	created_by: string;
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
	kind: 'player' | 'enemy';
	color?: string;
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
}

export interface AdminGalaxy {
	ruleset: AdminRulesetInfo;
	factions: Faction[];
	sectors: NamedEntry[];
	biomes: NamedEntry[];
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
}

export type SettingValue = string | number;

export interface AdminSetting {
	key: string;
	label: string;
	help: string;
	kind: 'string' | 'enum' | 'int' | 'number';
	options?: string[];
	min?: number;
	max?: number;
	value: SettingValue;
	config_value: SettingValue;
	overridden: boolean;
	updated_by?: string;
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
