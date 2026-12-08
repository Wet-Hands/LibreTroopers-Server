// Signing in on the website: with a passkey, a sign-in provider the GM
// set up, or (see keylogin.ts) a launcher key file; and handing a
// sign-in over to a launcher on this computer.
//
// A provider sign-in leaves the page. Before it does, the page keeps a
// PKCE verifier in sessionStorage; the provider sends the browser back
// to /login with a one-time code (or a sign-up ticket) that only that
// verifier can redeem.

import { api } from './api.ts';
import type { Credentials, PendingApproval, Session } from './types.ts';

const VERIFIER = 'libretroopers.verifier';
const NEXT = 'libretroopers.next';
const HANDOFF = 'libretroopers.handoff';
const LINK_VERIFIER = 'libretroopers.link-verifier';

function store(key: string, value: string | null) {
	try {
		if (value === null) sessionStorage.removeItem(key);
		else sessionStorage.setItem(key, value);
	} catch {
		// Storage can be disabled; provider sign-in then can't finish.
	}
}

function load(key: string): string | null {
	try {
		return sessionStorage.getItem(key);
	} catch {
		return null;
	}
}

function base64url(bytes: Uint8Array): string {
	let s = '';
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function fromBase64url(s: string): ArrayBuffer {
	const b64 = s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4);
	return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0)).buffer as ArrayBuffer;
}

/** A PKCE verifier and its S256 challenge. */
export async function newPkce(): Promise<{ verifier: string; challenge: string }> {
	const verifier = base64url(crypto.getRandomValues(new Uint8Array(32)));
	const sum = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier)));
	return { verifier, challenge: base64url(sum) };
}

/** Only paths on this site are followed after a sign-in. */
export function safeNext(next: string | null | undefined): string | null {
	return next && next.startsWith('/') && !next.startsWith('//') ? next : null;
}

/** Where to go after a sign-in that left the page, once. */
export function takeNext(): string | null {
	const next = safeNext(load(NEXT));
	store(NEXT, null);
	return next;
}

/** Sends the browser to a provider to sign in. */
export async function startProvider(id: string, next?: string): Promise<never> {
	const { verifier, challenge } = await newPkce();
	const { url } = await api<{ url: string }>('POST', `/api/v1/auth/providers/${encodeURIComponent(id)}/start`, { code_challenge: challenge });
	store(VERIFIER, verifier);
	store(NEXT, safeNext(next));
	location.assign(url);
	return new Promise(() => {});
}

/** Trades the code a provider sign-in came back with for a session. */
export function redeemCode(code: string): Promise<Session> {
	const verifier = load(VERIFIER) ?? '';
	return api<Session>('POST', '/api/v1/auth/token', { code, code_verifier: verifier });
}

/** Creates an account for a provider identity that has none. */
export function providerSignup(ticket: string, name: string, inviteCode: string): Promise<Session | PendingApproval> {
	const body: Record<string, string> = { ticket, code_verifier: load(VERIFIER) ?? '', name };
	if (inviteCode.trim()) body.invite_code = inviteCode.trim();
	return api<Session | PendingApproval>('POST', '/api/v1/auth/signup', body);
}

/** Done with a provider sign-in: forget its verifier. */
export function forgetVerifier() {
	store(VERIFIER, null);
}

/**
 * Sends the browser to a provider to add it to the signed-in account.
 * The provider sends it back to /account with a link code that only
 * this tab's verifier, signed in as this account, can finish.
 */
export async function linkProvider(id: string): Promise<never> {
	const { verifier, challenge } = await newPkce();
	const { url } = await api<{ url: string }>('POST', `/api/v1/me/identities/${encodeURIComponent(id)}/start`, { code_challenge: challenge });
	store(LINK_VERIFIER, verifier);
	location.assign(url);
	return new Promise(() => {});
}

/** Finishes linking a provider with the code it came back with. */
export async function finishLink(code: string): Promise<Credentials> {
	const verifier = load(LINK_VERIFIER) ?? '';
	store(LINK_VERIFIER, null);
	return api<Credentials>('POST', '/api/v1/me/identities/link', { code, code_verifier: verifier });
}

// Passkeys.

export function passkeysSupported(): boolean {
	return typeof window !== 'undefined' && 'PublicKeyCredential' in window && !!navigator.credentials;
}

type Json = Record<string, unknown>;

interface PasskeyOptions {
	flow: string;
	options: { publicKey: Json };
}

// Browsers without parseCreationOptionsFromJSON get the binary members
// converted by hand.
function creationOptions(o: Json): PublicKeyCredentialCreationOptions {
	const PKC = PublicKeyCredential as unknown as { parseCreationOptionsFromJSON?: (o: Json) => PublicKeyCredentialCreationOptions };
	if (PKC.parseCreationOptionsFromJSON) return PKC.parseCreationOptionsFromJSON(o);
	const user = o.user as Json;
	return {
		...(o as object),
		challenge: fromBase64url(o.challenge as string),
		user: { ...user, id: fromBase64url(user.id as string) },
		excludeCredentials: ((o.excludeCredentials as Json[]) ?? []).map((c) => ({ ...c, id: fromBase64url(c.id as string) }))
	} as unknown as PublicKeyCredentialCreationOptions;
}

function requestOptions(o: Json): PublicKeyCredentialRequestOptions {
	const PKC = PublicKeyCredential as unknown as { parseRequestOptionsFromJSON?: (o: Json) => PublicKeyCredentialRequestOptions };
	if (PKC.parseRequestOptionsFromJSON) return PKC.parseRequestOptionsFromJSON(o);
	return {
		...(o as object),
		challenge: fromBase64url(o.challenge as string),
		allowCredentials: ((o.allowCredentials as Json[]) ?? []).map((c) => ({ ...c, id: fromBase64url(c.id as string) }))
	} as unknown as PublicKeyCredentialRequestOptions;
}

function credentialJSON(cred: PublicKeyCredential): Json {
	const c = cred as unknown as { toJSON?: () => unknown };
	if (c.toJSON) return c.toJSON() as Json;
	const r = cred.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse;
	const response: Json = { clientDataJSON: base64url(new Uint8Array(r.clientDataJSON)) };
	if ('attestationObject' in r && r.attestationObject) {
		response.attestationObject = base64url(new Uint8Array(r.attestationObject));
		response.transports = r.getTransports?.() ?? [];
	} else {
		response.authenticatorData = base64url(new Uint8Array(r.authenticatorData));
		response.signature = base64url(new Uint8Array(r.signature));
		if (r.userHandle) response.userHandle = base64url(new Uint8Array(r.userHandle));
	}
	return {
		id: cred.id,
		rawId: base64url(new Uint8Array(cred.rawId)),
		type: cred.type,
		response,
		clientExtensionResults: cred.getClientExtensionResults(),
		authenticatorAttachment: cred.authenticatorAttachment ?? undefined
	};
}

/** Turns the browser's refusals into something a player can act on. */
function passkeyError(err: unknown): Error {
	if (err instanceof DOMException) {
		if (err.name === 'NotAllowedError') return new Error('The passkey prompt was closed or timed out.');
		if (err.name === 'InvalidStateError') return new Error('This device already has a passkey for this account.');
		if (err.name === 'SecurityError') return new Error("This browser won't use passkeys on this address. Passkeys need https and the galaxy's own domain.");
	}
	return err instanceof Error ? err : new Error(String(err));
}

async function create(o: PasskeyOptions): Promise<Json> {
	try {
		const cred = (await navigator.credentials.create({ publicKey: creationOptions(o.options.publicKey) })) as PublicKeyCredential | null;
		if (!cred) throw new Error('No passkey was made.');
		return credentialJSON(cred);
	} catch (err) {
		throw passkeyError(err);
	}
}

/** A name for a new passkey, from the device it is made on. */
function deviceName(): string {
	const ua = navigator.userAgent;
	for (const [re, name] of [
		[/iPhone|iPad/, 'iPhone or iPad'],
		[/Android/, 'Android'],
		[/Mac OS X/, 'Mac'],
		[/Windows/, 'Windows'],
		[/Linux/, 'Linux']
	] as const) {
		if (re.test(ua)) return name;
	}
	return 'Passkey';
}

export async function passkeyLogin(): Promise<Session> {
	const o = await api<PasskeyOptions>('POST', '/api/v1/auth/passkey/login/options');
	let cred: PublicKeyCredential | null;
	try {
		cred = (await navigator.credentials.get({ publicKey: requestOptions(o.options.publicKey) })) as PublicKeyCredential | null;
	} catch (err) {
		throw passkeyError(err);
	}
	if (!cred) throw new Error('No passkey was chosen.');
	return api<Session>('POST', '/api/v1/auth/passkey/login', { flow: o.flow, credential: credentialJSON(cred) });
}

export async function passkeySignup(name: string, inviteCode: string): Promise<Session | PendingApproval> {
	const body: Record<string, string> = { name };
	if (inviteCode.trim()) body.invite_code = inviteCode.trim();
	const o = await api<PasskeyOptions>('POST', '/api/v1/auth/passkey/signup/options', body);
	const credential = await create(o);
	return api<Session | PendingApproval>('POST', '/api/v1/auth/passkey/signup', { flow: o.flow, credential, name: deviceName() });
}

export async function addPasskey(): Promise<Credentials> {
	const o = await api<PasskeyOptions>('POST', '/api/v1/me/passkeys/options');
	const credential = await create(o);
	return api<Credentials>('POST', '/api/v1/me/passkeys', { flow: o.flow, credential, name: deviceName() });
}

// Handing a sign-in over to a launcher.

export interface HandoffRequest {
	redirect_uri: string;
	code_challenge: string;
	state: string;
}

/** Whether u is an http address on this computer, where launchers listen. */
export function isLoopback(u: string): boolean {
	try {
		const url = new URL(u);
		const host = url.hostname.replace(/^\[|\]$/g, '');
		return url.protocol === 'http:' && !url.username && !url.hash && (host === 'localhost' || host === '::1' || /^127(\.\d{1,3}){3}$/.test(host));
	} catch {
		return false;
	}
}

/**
 * Takes a launcher's request from the address bar (`/login?redirect_uri=…
 * &code_challenge=…&state=…`) and keeps it for this tab, so it survives
 * a provider sign-in. Returns the pending request, if any.
 */
export function takeHandoff(params: Pick<URLSearchParams, 'get'>): HandoffRequest | null {
	const redirect = params.get('redirect_uri');
	if (redirect) {
		const req = { redirect_uri: redirect, code_challenge: params.get('code_challenge') ?? '', state: params.get('state') ?? '' };
		store(HANDOFF, JSON.stringify(req));
	}
	try {
		const req = JSON.parse(load(HANDOFF) ?? 'null') as HandoffRequest | null;
		return req && isLoopback(req.redirect_uri) && /^[A-Za-z0-9_-]{43}$/.test(req.code_challenge) ? req : null;
	} catch {
		return null;
	}
}

export function clearHandoff() {
	store(HANDOFF, null);
}

/** Makes a code for the launcher and sends the browser to it. */
export async function finishHandoff(req: HandoffRequest): Promise<void> {
	const { code } = await api<{ code: string }>('POST', '/api/v1/auth/handoff', {
		code_challenge: req.code_challenge,
		redirect_uri: req.redirect_uri
	});
	clearHandoff();
	const url = new URL(req.redirect_uri);
	url.searchParams.set('code', code);
	if (req.state) url.searchParams.set('state', req.state);
	location.assign(url.toString());
}

export function isPending(r: Session | PendingApproval): r is PendingApproval {
	return (r as PendingApproval).status === 'pending_approval';
}
