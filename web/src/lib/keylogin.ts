// Logs in with a player's key file, the same way the launcher does (see
// docs/launcher-integration.md). The key is read and used inside the
// browser with WebCrypto; it is never uploaded.

import { ApiError } from './api.ts';
import { fetchManifest } from './manifest.ts';
import type { Session } from './types.ts';

const RSA_OID = [0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x01, 0x01];

type Kind = 'rsa' | 'ed25519';

export interface LoadedKey {
	kind: Kind;
	privateKey: CryptoKey;
	publicPem: string;
	fingerprint: string;
}

function pemBlocks(text: string): { label: string; der: Uint8Array }[] {
	const out: { label: string; der: Uint8Array }[] = [];
	const re = /-----BEGIN ([A-Z0-9 ]+)-----([\s\S]*?)-----END \1-----/g;
	for (let m = re.exec(text); m; m = re.exec(text)) {
		const body = m[2].replace(/[^A-Za-z0-9+/=]/g, '');
		out.push({ label: m[1], der: Uint8Array.from(atob(body), (c) => c.charCodeAt(0)) });
	}
	return out;
}

function derLength(n: number): number[] {
	if (n < 0x80) return [n];
	const bytes: number[] = [];
	for (; n > 0; n >>= 8) bytes.unshift(n & 0xff);
	return [0x80 | bytes.length, ...bytes];
}

function derTLV(tag: number, content: Uint8Array | number[]): Uint8Array {
	const c = content instanceof Uint8Array ? Array.from(content) : content;
	return Uint8Array.from([tag, ...derLength(c.length), ...c]);
}

/** Wraps a PKCS #1 RSA key (what Godot saves) in PKCS #8 for WebCrypto. */
function pkcs1ToPkcs8(pkcs1: Uint8Array): Uint8Array {
	const version = [0x02, 0x01, 0x00];
	const algorithm = derTLV(0x30, [...derTLV(0x06, RSA_OID), 0x05, 0x00]);
	const key = derTLV(0x04, pkcs1);
	return derTLV(0x30, [...version, ...algorithm, ...key]);
}

function contains(haystack: Uint8Array, needle: number[]): boolean {
	outer: for (let i = 0; i + needle.length <= haystack.length; i++) {
		for (let j = 0; j < needle.length; j++) if (haystack[i + j] !== needle[j]) continue outer;
		return true;
	}
	return false;
}

function toBase64(bytes: Uint8Array): string {
	let s = '';
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s);
}

function toPem(label: string, der: Uint8Array): string {
	const lines = toBase64(der).match(/.{1,64}/g) ?? [];
	return `-----BEGIN ${label}-----\n${lines.join('\n')}\n-----END ${label}-----\n`;
}

async function sha256Hex(data: Uint8Array): Promise<string> {
	const sum = new Uint8Array(await crypto.subtle.digest('SHA-256', data as BufferSource));
	return Array.from(sum, (b) => b.toString(16).padStart(2, '0')).join('');
}

/** Reads a PEM private key: PKCS #1 RSA (Godot), or PKCS #8 RSA or Ed25519. */
export async function loadKey(text: string): Promise<LoadedKey> {
	if (!crypto?.subtle) {
		throw new Error('This page needs a secure connection (https, or localhost) to use your key.');
	}
	const blocks = pemBlocks(text);
	if (blocks.some((b) => b.label === 'ENCRYPTED PRIVATE KEY') || /Proc-Type: 4,ENCRYPTED/.test(text)) {
		throw new Error('This key file is password-protected. Use the unencrypted key file your launcher keeps.');
	}
	const block = blocks.find((b) => b.label === 'RSA PRIVATE KEY' || b.label === 'PRIVATE KEY');
	if (!block) {
		throw new Error(
			blocks.some((b) => b.label === 'PUBLIC KEY')
				? 'That is a public key. Choose the private key file (identity.key).'
				: 'No private key found. Choose your launcher key file (a PEM file such as identity.key).'
		);
	}

	let kind: Kind;
	let pkcs8: Uint8Array;
	if (block.label === 'RSA PRIVATE KEY') {
		kind = 'rsa';
		pkcs8 = pkcs1ToPkcs8(block.der);
	} else {
		pkcs8 = block.der;
		kind = contains(pkcs8.subarray(0, 32), RSA_OID) ? 'rsa' : 'ed25519';
	}

	let privateKey: CryptoKey;
	let publicKey: CryptoKey;
	try {
		if (kind === 'rsa') {
			const alg = { name: 'RSASSA-PKCS1-v1_5', hash: 'SHA-256' };
			privateKey = await crypto.subtle.importKey('pkcs8', pkcs8 as BufferSource, alg, true, ['sign']);
			const jwk = await crypto.subtle.exportKey('jwk', privateKey);
			publicKey = await crypto.subtle.importKey('jwk', { kty: 'RSA', n: jwk.n, e: jwk.e, ext: true }, alg, true, ['verify']);
		} else {
			privateKey = await crypto.subtle.importKey('pkcs8', pkcs8 as BufferSource, { name: 'Ed25519' }, true, ['sign']);
			const jwk = await crypto.subtle.exportKey('jwk', privateKey);
			publicKey = await crypto.subtle.importKey('jwk', { kty: 'OKP', crv: 'Ed25519', x: jwk.x, ext: true }, { name: 'Ed25519' }, true, ['verify']);
		}
	} catch {
		throw new Error(
			kind === 'ed25519'
				? "This browser can't use Ed25519 keys, or the key file is damaged. Try a current Chrome, Firefox or Safari."
				: "The key file couldn't be read. It may be damaged."
		);
	}
	const spki = new Uint8Array(await crypto.subtle.exportKey('spki', publicKey));
	return { kind, privateKey, publicPem: toPem('PUBLIC KEY', spki), fingerprint: await sha256Hex(spki) };
}

async function postJSON<T>(path: string, body: unknown): Promise<T> {
	const res = await fetch(path, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(body)
	});
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new ApiError(res.status, data.error ?? 'http_' + res.status, data.message ?? `HTTP ${res.status}`, data.details);
	return data as T;
}

const LOGIN_MESSAGES: Record<string, string> = {
	not_registered: "This key has no account on this galaxy. Join with the launcher first, or ask a GM to add your fingerprint.",
	pending_approval: 'Your account is waiting for a GM to approve it.'
};

export interface SignedLogin {
	nonce: string;
	timestamp: number;
	signature: string;
}

/**
 * Gets a challenge for the key and signs the login message with it. The
 * result logs in (`/api/v1/auth/verify`) or proves the key is the
 * player's (`/api/v1/me/keys`).
 */
export async function signChallenge(key: LoadedKey): Promise<SignedLogin> {
	const manifest = await fetchManifest();
	const ch = await postJSON<{ nonce: string }>('/api/v1/auth/challenge', { public_key: key.publicPem });
	const timestamp = Math.floor(Date.now() / 1000);
	const message = new TextEncoder().encode(
		`LibreTroopers login v1\nserver_key: ${manifest.server_key}\nnonce: ${ch.nonce}\ntimestamp: ${timestamp}`
	);
	const alg = key.kind === 'rsa' ? { name: 'RSASSA-PKCS1-v1_5' } : { name: 'Ed25519' };
	const sig = new Uint8Array(await crypto.subtle.sign(alg, key.privateKey, message));
	return { nonce: ch.nonce, timestamp, signature: toBase64(sig) };
}

/** Logs in with the key and returns the session. */
export async function loginWithKey(key: LoadedKey): Promise<Session> {
	try {
		return await postJSON<Session>('/api/v1/auth/verify', await signChallenge(key));
	} catch (err) {
		if (err instanceof ApiError && LOGIN_MESSAGES[err.code]) {
			throw new ApiError(err.status, err.code, LOGIN_MESSAGES[err.code], err.details);
		}
		throw err;
	}
}
