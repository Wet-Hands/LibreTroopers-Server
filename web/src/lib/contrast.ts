// WCAG 2 contrast, for warning GMs about colours that are hard to read.

function channel(v: number): number {
	const c = v / 255;
	return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
}

/** A #rrggbb colour's relative luminance. */
export function luminance(hex: string): number {
	const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex);
	if (!m) return 0;
	const [r, g, b] = [m[1], m[2], m[3]].map((x) => channel(parseInt(x, 16)));
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The contrast ratio of two colours, 1 to 21. */
export function contrast(a: string, b: string): number {
	const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p);
	return (x + 0.05) / (y + 0.05);
}

/** Near-black or white, whichever reads better on bg (as the server picks). */
export function onColor(bg: string): string {
	return contrast('#06111f', bg) >= contrast('#ffffff', bg) ? '#06111f' : '#ffffff';
}
