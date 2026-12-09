import { ApiError } from '../api.ts';
import { formatOptions } from '../site.svelte.ts';
import { notify } from './state.svelte.ts';

export function when(iso: string | undefined | null): string {
	if (!iso) return '—';
	const { locale, hour12 } = formatOptions();
	return new Date(iso).toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short', hour12 });
}

/** A date without the time, such as "Dec 7". */
export function day(t: number | string): string {
	return new Date(t).toLocaleDateString(formatOptions().locale, { month: 'short', day: 'numeric' });
}

/** A length of time given in hours, such as "12 hours" or "30 minutes". */
export function hoursText(h: number): string {
	if (h < 1) {
		const m = Math.round(h * 60);
		return `${m} minute${m === 1 ? '' : 's'}`;
	}
	if (h >= 48 && h % 24 === 0) return `${h / 24} days`;
	const r = Math.round(h * 100) / 100;
	return `${r} hour${r === 1 ? '' : 's'}`;
}

export function ago(iso: string | undefined | null): string {
	if (!iso) return '—';
	const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
	const future = s < 0;
	const a = Math.abs(s);
	const [n, unit] =
		a < 60 ? [a, 'second'] : a < 3600 ? [Math.round(a / 60), 'minute'] : a < 86400 ? [Math.round(a / 3600), 'hour'] : [Math.round(a / 86400), 'day'];
	const text = `${n} ${unit}${n === 1 ? '' : 's'}`;
	return future ? `in ${text}` : `${text} ago`;
}

export type Outcome<T> = { ok: true; value: T } | { ok: false; value?: undefined };

/** Runs an admin action, reporting success or failure as a toast. */
export async function act<T>(fn: () => Promise<T>, done?: string): Promise<Outcome<T>> {
	try {
		const value = await fn();
		if (done) notify(done);
		return { ok: true, value };
	} catch (err) {
		const problems = err instanceof ApiError ? err.problems : [];
		const text =
			err instanceof ApiError && problems.length
				? err.code === 'invalid_rules'
					? 'These rules have problems.'
					: 'The ruleset would be broken by this change.'
				: err instanceof Error
					? err.message
					: String(err);
		notify(text, 'error', problems.length ? problems : undefined);
		return { ok: false };
	}
}

export async function copy(text: string, what = 'Copied') {
	try {
		await navigator.clipboard.writeText(text);
		notify(what);
	} catch {
		notify("Couldn't copy: select the text and copy it yourself.", 'error');
	}
}
