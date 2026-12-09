import { get } from './api.ts';
import type { MapLayout, MapStyle } from './types.ts';

let cached: MapLayout | null = null;

/**
 * The map's layout. It only changes with the ruleset, so it is fetched
 * again only when the ruleset version differs from the cached one.
 */
export async function fetchMapLayout(rulesetVersion?: string): Promise<MapLayout> {
	if (cached && rulesetVersion && cached.ruleset_version === rulesetVersion) return cached;
	cached = await get<MapLayout>('/api/v1/war/map');
	return cached;
}

/**
 * What each style uses for the settings a GM leaves out: rounding and gap
 * as fractions of the territory radius. Mirrors Styles in
 * internal/ruleset/shapes.go.
 */
export const STYLE_DEFAULTS: Record<MapStyle, { rounding: number; gap: number; opacity: number }> = {
	classic: { rounding: 0, gap: 0, opacity: 0.17 },
	atlas: { rounding: 0.11, gap: 0.035, opacity: 0.16 },
	tactical: { rounding: 0.19, gap: 0.07, opacity: 0.07 },
	nebula: { rounding: 0.22, gap: 0.09, opacity: 0.6 }
};

/** SVG path data for rings, to fill with the even-odd rule. */
export function ringsPath(rings: [number, number][][]): string {
	return rings.map((r) => 'M' + r.map(([x, y]) => `${x} ${y}`).join('L') + 'Z').join('');
}
