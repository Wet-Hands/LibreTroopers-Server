import { FONTS } from './fonts.ts';
import type { Site } from './types.ts';

/** The website's settings, once loaded. */
export const site = $state<{ value: Site | null }>({ value: null });

// The names the website uses until the galaxy's are loaded.
const TERMS: Record<string, [string, string]> = {
	galaxy: ['galaxy', 'galaxies'],
	planet: ['planet', 'planets'],
	sector: ['sector', 'sectors'],
	faction: ['faction', 'factions'],
	player: ['player', 'players'],
	enlisted: ['player', 'players'],
	turn: ['turn', 'turns'],
	supply_line: ['supply line', 'supply lines'],
	major_order: ['major order', 'major orders'],
	mission: ['mission', 'missions']
};
const WORDS: Record<string, string> = {
	war: 'war',
	liberation: 'liberation',
	liberated: 'liberated',
	under_attack: 'under attack',
	defended: 'defended',
	fronts: 'Fronts'
};

/** A name, singular for n = 1 and plural otherwise. */
export function term(key: string, n = 1): string {
	const t = site.value?.terms[key];
	const [one, other] = t ? [t.one, t.other] : (TERMS[key] ?? [key, key]);
	return n === 1 ? one : other;
}

/** A word or phrase, such as "under attack". */
export function word(key: string): string {
	return site.value?.words[key] ?? WORDS[key] ?? key;
}

/** s with its first letter in capitals, for the start of a sentence. */
export function cap(s: string): string {
	return s.charAt(0).toLocaleUpperCase() + s.slice(1);
}

let loading: Promise<Site | null> | undefined;

/**
 * Loads the website's settings once per page load. A failure leaves the
 * defaults in place rather than breaking the page.
 */
export function fetchSite(fetch: typeof globalThis.fetch = globalThis.fetch): Promise<Site | null> {
	loading ??= fetch('/api/v1/site')
		.then((res) => (res.ok ? (res.json() as Promise<Site>) : null))
		.catch(() => null)
		.then((s) => {
			if (s) applySite(s);
			return s;
		});
	return loading;
}

/** Loads the settings again, after a GM changed them. */
export function reloadSite(): Promise<Site | null> {
	loading = undefined;
	return fetchSite();
}

let customCssOff = false;

/** Turns the GMs' custom CSS off (in the admin panel) or back on. */
export function suppressCustomCss(off: boolean) {
	customCssOff = off;
	// A media query that matches nothing switches the stylesheet off
	// reliably, even before it has loaded (the disabled property isn't).
	document.getElementById('custom-css')?.setAttribute('media', off ? 'not all' : 'all');
}

function applySite(s: Site) {
	site.value = s;
	for (const f of [s.fonts.body, s.fonts.headings, s.fonts.mono]) loadFont(f.id);
	// The server puts these links in the page; keep them current when a GM
	// changes the settings, and add them when it didn't (vite dev).
	setStylesheet('theme-css', s.theme_css_url);
	setStylesheet('custom-css', s.custom_css_url);
	suppressCustomCss(customCssOff);
}

function setStylesheet(id: string, href: string | undefined) {
	let link = document.getElementById(id) as HTMLLinkElement | null;
	if (!href) {
		link?.remove();
		return;
	}
	if (!link) {
		link = document.createElement('link');
		link.rel = 'stylesheet';
		link.id = id;
		document.head.append(link);
	}
	if (link.getAttribute('href') !== href) link.href = href;
}

const loaded = new Set<string>();

/**
 * Registers a bundled font's files with the browser, which downloads
 * them only when text uses the font.
 */
export function loadFont(id: string) {
	if (loaded.has(id) || typeof FontFace === 'undefined') return;
	const font = FONTS.find((f) => f.id === id);
	if (!font?.family) return;
	loaded.add(id);
	for (const face of font.faces) {
		document.fonts.add(new FontFace(font.family, `url(${face.url}) format("woff2")`, { weight: face.weight, unicodeRange: face.unicodeRange, display: 'swap' }));
	}
}

/** The locale and clock to format dates and numbers with. */
export function formatOptions(): { locale: string | undefined; hour12: boolean | undefined } {
	const f = site.value?.format;
	return {
		locale: f?.locale || undefined,
		hour12: f?.clock === '24h' ? false : f?.clock === '12h' ? true : undefined
	};
}

/** A number in the galaxy's number format. */
export function num(n: number): string {
	return n.toLocaleString(formatOptions().locale);
}

const uploaded = new Set<string>();

/**
 * The CSS font-family for a font setting's value: a bundled font (whose
 * files it registers), an uploaded file, or "" for the fallback.
 */
export function fontStack(value: string, fallback = FONTS[0].stack): string {
	if (value.startsWith('file:')) {
		const name = value.slice(5);
		const family = `LT file ${name}`;
		if (!uploaded.has(name) && typeof FontFace !== 'undefined') {
			uploaded.add(name);
			document.fonts.add(new FontFace(family, `url(/site/assets/${name}) format("woff2")`, { display: 'swap' }));
		}
		return `'${family}', ${fallback}`;
	}
	const font = FONTS.find((f) => f.id === value);
	if (!font) return fallback;
	loadFont(font.id);
	return font.stack;
}
