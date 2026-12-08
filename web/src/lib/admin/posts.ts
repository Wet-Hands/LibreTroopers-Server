import type { AdminPost } from '../types.ts';

export const stateLabels: Record<AdminPost['state'], string> = {
	draft: 'Draft',
	scheduled: 'Scheduled',
	published: 'Published',
	archived: 'Archived'
};

export const stateBadges: Record<AdminPost['state'], string> = {
	draft: '',
	scheduled: 'warn',
	published: 'good',
	archived: ''
};

/** Who wrote or changed a post. */
export function writer(id: string, name: string): string {
	if (name) return name;
	if (id === 'console') return 'Server console';
	if (id === 'cli') return 'Command line';
	return 'a former GM';
}

/** An ISO time as a datetime-local input's value, in this browser's time zone. */
export function toLocalInput(iso: string | null | undefined): string {
	if (!iso) return '';
	const d = new Date(iso);
	const pad = (n: number) => String(n).padStart(2, '0');
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** A datetime-local input's value as an ISO time, or null if empty or invalid. */
export function fromLocalInput(value: string): string | null {
	if (!value) return null;
	const d = new Date(value);
	return Number.isNaN(d.getTime()) ? null : d.toISOString();
}

export const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
