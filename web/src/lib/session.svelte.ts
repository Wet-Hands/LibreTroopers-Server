// The website's login session, shared by the sign-in page, the account
// page and the admin panel. The token lives in sessionStorage, so it ends
// with the browser tab, and is sent as a bearer token.

const KEY = 'libretroopers.token';

function stored(): string {
	try {
		return sessionStorage.getItem(KEY) ?? '';
	} catch {
		return '';
	}
}

export const session = $state({ token: stored() });

export function setToken(token: string) {
	session.token = token;
	try {
		if (token) sessionStorage.setItem(KEY, token);
		else sessionStorage.removeItem(KEY);
	} catch {
		// Storage can be disabled; the session then lasts until a reload.
	}
}

/**
 * Takes a token from a login link (`/admin#token=...`, printed by
 * `libretroopers-server admin link`) and removes it from the address bar
 * and history, so it isn't left in the URL.
 */
export function takeLinkToken(): boolean {
	const hash = new URLSearchParams(location.hash.slice(1));
	const token = hash.get('token');
	if (!token) return false;
	setToken(token);
	history.replaceState(history.state, '', location.pathname + location.search);
	return true;
}
