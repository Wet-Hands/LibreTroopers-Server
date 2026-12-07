import { fetchSite } from '#lib/site.svelte.ts';
import type { LayoutLoad } from './$types';

// Single-page app: everything renders in the browser.
export const ssr = false;
export const prerender = false;

export const load: LayoutLoad = async ({ fetch }) => ({ site: await fetchSite(fetch) });
