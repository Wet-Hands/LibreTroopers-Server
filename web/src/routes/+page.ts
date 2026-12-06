import { fetchManifest } from '#lib/manifest.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ fetch }) => ({
	manifest: await fetchManifest(fetch)
});
