import type { HandleClientError } from '@sveltejs/kit/hooks';

// Show what went wrong instead of a bare "Internal Error", so a player or
// GM can report it. The full error is in the browser's console.
export const handleError: HandleClientError = (input) => {
	if (input.kind !== 'unknown') return;
	console.error(input.error);
	const e: unknown = input.error;
	return { message: e instanceof Error ? e.message : String(e) };
};
