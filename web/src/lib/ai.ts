// Helpers for AI assistant areas (see roles.AIAreas on the server).
import type { AIArea } from '#lib/types.ts';

/** The areas a player may let an assistant use: those their roles allow. */
export function allowedAreas(areas: AIArea[]): AIArea[] {
	return areas.filter((a) => a.read?.allowed || a.write?.allowed);
}

/**
 * The scopes ticked to start with: reading every allowed area. Writing
 * is always the player's own choice, even when an assistant asks.
 */
export function defaultScopes(areas: AIArea[]): string[] {
	return areas.flatMap((a) => (a.read?.allowed ? [a.read.scope] : []));
}

/** Says in words what a connection's scopes let it do. */
export function describeScopes(areas: AIArea[], scopes: string[]): string {
	const name = (id: string) => {
		const a = areas.find((x) => x.id === id);
		return a ? a.label.charAt(0).toLowerCase() + a.label.slice(1) : id;
	};
	const writes = scopes.filter((s) => s.endsWith(':write')).map((s) => s.slice(0, -':write'.length));
	const reads = scopes
		.filter((s) => s.endsWith(':read'))
		.map((s) => s.slice(0, -':read'.length))
		.filter((id) => !writes.includes(id));
	const parts = [];
	if (reads.length) parts.push(`reads ${reads.map(name).join(', ')}`);
	if (writes.length) parts.push(`reads and writes ${writes.map(name).join(', ')}`);
	const out = parts.join('; ');
	return out ? out.charAt(0).toUpperCase() + out.slice(1) : 'Nothing';
}
