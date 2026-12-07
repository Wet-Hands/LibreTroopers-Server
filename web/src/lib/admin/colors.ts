import type { Faction } from '../types.ts';

const PLAYER = ['#4ea1ff', '#3ecf8e', '#7dd3fc'];
const ENEMY = ['#ff6b6b', '#c084fc', '#f5b942', '#fb923c'];

/** Faction colours: the ruleset's, or a stable fallback by kind. */
export function factionColors(factions: Faction[]): Record<string, string> {
	let p = 0;
	let e = 0;
	const out: Record<string, string> = {};
	for (const f of factions) {
		out[f.id] = f.color ?? (f.kind === 'player' ? PLAYER[p++ % PLAYER.length] : ENEMY[e++ % ENEMY.length]);
	}
	return out;
}
