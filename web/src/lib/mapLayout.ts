import { get } from './api.ts';
import type { MapLayout } from './types.ts';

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
