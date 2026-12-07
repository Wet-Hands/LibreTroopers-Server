import type { Manifest } from './types.ts';

export type { Manifest };

let cached: Promise<Manifest> | undefined;

/** The galaxy's manifest. Fetched once per page load. */
export function fetchManifest(fetch: typeof globalThis.fetch = globalThis.fetch): Promise<Manifest> {
	cached ??= fetch('/.well-known/libretroopers.json').then((res) => {
		if (!res.ok) throw new Error(`Can't read the galaxy's manifest (HTTP ${res.status}).`);
		return res.json();
	});
	cached.catch(() => (cached = undefined));
	return cached;
}
