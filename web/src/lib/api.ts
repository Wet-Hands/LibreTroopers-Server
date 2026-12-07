import type { ApiErrorBody } from './types.ts';
import { session, setToken } from './session.svelte.ts';

export class ApiError extends Error {
	constructor(
		readonly status: number,
		readonly code: string,
		message: string,
		readonly details?: Record<string, unknown>
	) {
		super(message);
	}

	/** The problems a refused ruleset edit would have caused. */
	get problems(): string[] {
		const p = this.details?.problems;
		return Array.isArray(p) ? p.map(String) : [];
	}
}

/** Calls the API with the admin session. A 401 ends the session. */
export async function api<T = void>(method: string, path: string, body?: unknown): Promise<T> {
	const headers: Record<string, string> = {};
	if (session.token) headers.Authorization = `Bearer ${session.token}`;
	if (body !== undefined) headers['Content-Type'] = 'application/json';
	let res: Response;
	try {
		res = await fetch(path, {
			method,
			headers,
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch {
		throw new ApiError(0, 'network', "Can't reach the server.");
	}
	if (res.status === 204) return undefined as T;
	let data: unknown;
	try {
		data = await res.json();
	} catch {
		data = undefined;
	}
	if (!res.ok) {
		const e = (data ?? {}) as Partial<ApiErrorBody>;
		if (res.status === 401) setToken('');
		throw new ApiError(res.status, e.error ?? 'http_' + res.status, e.message ?? `HTTP ${res.status}`, e.details);
	}
	return data as T;
}

export const get = <T>(path: string) => api<T>('GET', path);

/** A message for any error, for showing to the GM. */
export function errorMessage(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}
