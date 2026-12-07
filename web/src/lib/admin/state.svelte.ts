import { get } from '../api.ts';
import type { AdminOverview } from '../types.ts';

/** What the whole panel shows: who is logged in, and the badge counts. */
export const panel = $state<{ overview: AdminOverview | null }>({ overview: null });

export async function refreshOverview(): Promise<AdminOverview> {
	const o = await get<AdminOverview>('/api/v1/admin/overview');
	panel.overview = o;
	return o;
}

export interface Toast {
	id: number;
	kind: 'ok' | 'error';
	text: string;
	detail?: string[];
}

export const toasts = $state<Toast[]>([]);
let nextToast = 1;

export function notify(text: string, kind: Toast['kind'] = 'ok', detail?: string[]) {
	const id = nextToast++;
	toasts.push({ id, kind, text, detail });
	if (toasts.length > 4) toasts.splice(0, toasts.length - 4);
	setTimeout(() => dismiss(id), kind === 'error' ? 10000 : 4000);
}

export function dismiss(id: number) {
	const i = toasts.findIndex((t) => t.id === id);
	if (i >= 0) toasts.splice(i, 1);
}
