<script lang="ts">
	// Where an AI assistant sends a player to sign in and let it act for
	// them (the OAuth authorization endpoint). The server checks the
	// assistant and the address it returns to before anything is shown,
	// and the page sends the browser back only to an address it checked.
	import { site, term } from '#lib/site.svelte.ts';
	import '#lib/app.css';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, errorMessage } from '#lib/api.ts';
	import { fetchManifest } from '#lib/manifest.ts';
	import { session, setToken } from '#lib/session.svelte.ts';
	import SignIn from '#lib/SignIn.svelte';
	import AIAreasPicker from '#lib/AIAreasPicker.svelte';
	import { allowedAreas, defaultScopes } from '#lib/ai.ts';
	import type { AIArea, AIConnectApproved, AIConnectInfo, Manifest, Profile } from '#lib/types.ts';

	type View = 'loading' | 'error' | 'signin' | 'console' | 'ask' | 'leaving';
	let view = $state<View>('loading');
	let manifest = $state<Manifest | null>(null);
	let info = $state<AIConnectInfo | null>(null);
	let me = $state<Profile | null>(null);
	let error = $state('');
	let busy = $state(false);
	let areas = $state<AIArea[]>([]);
	let scopes = $state<string[]>([]);
	let anyAllowed = $derived(allowedAreas(areas).length > 0);

	const params = page.url.searchParams;
	// Back here after a sign-in that leaves the page.
	const here = page.url.pathname + page.url.search;
	// Where the assistant gets its answer: the web or an app on this
	// computer.
	let appOnComputer = $derived(!!info && !info.redirect_uri.startsWith('https://'));

	onMount(async () => {
		try {
			manifest = await fetchManifest();
			const q = new URLSearchParams({
				client_id: params.get('client_id') ?? '',
				redirect_uri: params.get('redirect_uri') ?? ''
			});
			if (params.get('state')) q.set('state', params.get('state')!);
			if (params.get('scope')) q.set('scope', params.get('scope')!);
			info = await api<AIConnectInfo>('GET', `/api/v1/ai-connect?${q}`);
		} catch (err) {
			error = errorMessage(err);
			view = 'error';
			return;
		}
		if (params.get('response_type') !== 'code') {
			error = 'The assistant asked in a way this galaxy doesn’t support (response_type must be "code").';
			view = 'error';
			return;
		}
		await loadMe();
	});

	async function loadMe() {
		if (!session.token) {
			view = 'signin';
			return;
		}
		try {
			me = await api<Profile>('GET', '/api/v1/me');
			if (me.id !== 'console') {
				areas = (await api<{ areas: AIArea[] }>('GET', '/api/v1/me/ai-areas')).areas;
				scopes = startingScopes();
			}
			view = me.id === 'console' ? 'console' : 'ask';
		} catch {
			setToken('');
			view = 'signin';
		}
	}

	// The reads the assistant asked for that the roles allow, or if it
	// named none of those, every read they allow. Writing is never ticked
	// for the player.
	function startingScopes(): string[] {
		const reads = defaultScopes(areas);
		const asked = reads.filter((s) => info?.requested.includes(s));
		return asked.length ? asked : reads;
	}

	async function allow() {
		busy = true;
		error = '';
		try {
			const out = await api<AIConnectApproved>('POST', '/api/v1/me/ai-connect', {
				client_id: params.get('client_id'),
				redirect_uri: params.get('redirect_uri'),
				code_challenge: params.get('code_challenge') ?? '',
				code_challenge_method: params.get('code_challenge_method') ?? '',
				scope: params.get('scope') ?? undefined,
				scopes,
				state: params.get('state') ?? undefined,
				resource: params.get('resource') ?? undefined
			});
			view = 'leaving';
			location.href = out.redirect_url;
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	function deny() {
		if (!info) return;
		view = 'leaving';
		location.href = info.deny_url;
	}

	async function otherAccount() {
		try {
			await api('POST', '/api/v1/auth/logout');
		} catch {
			// Forgotten either way.
		}
		setToken('');
		me = null;
		view = 'signin';
	}
</script>

<svelte:head>
	<title>Connect an AI assistant · {site.value?.title ?? manifest?.name ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app">
	<section class="page">
		{#if manifest}<p class="galaxy">{manifest.name}</p>{/if}

		{#if view === 'loading'}
			<p class="muted">Loading…</p>
		{:else if view === 'error'}
			<h1>Can't connect this assistant</h1>
			<p class="error-text" role="alert">{error}</p>
			<p class="muted">Go back to the assistant and add the {term('galaxy')} again.</p>
		{:else if view === 'leaving' && info}
			<h1>Returning to {info.client_name}…</h1>
			<p class="muted">You can close this tab once it has taken over.</p>
		{:else if info}
			<h1>Connect {info.client_name}?</h1>
			<p>
				<strong>{info.client_name}</strong> wants to use the {term('galaxy')} for you. It will return to
				<strong class="host">{info.redirect_host}</strong>{#if appOnComputer}, an app on your computer{/if}.
			</p>
			<p class="muted small">
				Anyone can give an assistant any name. Only go on if you just asked your assistant to connect, and you trust that address.
			</p>

			{#if view === 'signin' && manifest}
				<h2>Sign in first</h2>
				<SignIn
					{manifest}
					next={here}
					onsignin={(s) => {
						setToken(s.token);
						loadMe();
					}}
				/>
				<p class="muted small">No account yet? <a href="/login?next={encodeURIComponent(here)}">Make one</a>, and you'll come back here.</p>
			{:else if view === 'console'}
				<p class="notice">
					You're signed in as the server console. An assistant acts for your own account: sign in as yourself to connect it.
				</p>
				<div class="row">
					<button class="primary" onclick={otherAccount}>Sign in as yourself</button>
					<button onclick={deny}>Cancel</button>
				</div>
			{:else if view === 'ask' && me && !anyAllowed}
				<p class="notice">Your roles don't let you connect AI assistants. A game master can allow it in the roles.</p>
				<div class="row">
					<button onclick={deny}>Go back</button>
				</div>
				<p class="muted small">Not {me.name}? <button class="link" onclick={otherAccount}>Use another account</button></p>
			{:else if view === 'ask' && me}
				<div class="card grant">
					<p>It will act as <strong>{me.name}</strong>. Choose what it may use:</p>
					<AIAreasPicker {areas} bind:scopes />
					<p class="muted small">
						It never sees how you sign in, and can't change roles, bans or settings. It stays connected while you use it. Disconnect
						it any time in <a href="/account?section=security">your account</a>, under Sign-in &amp; security; to change what it may
						use, connect it again.
					</p>
				</div>
				{#if error}<p class="error-text" role="alert">{error}</p>{/if}
				<div class="row">
					<button class="primary" disabled={busy || scopes.length === 0} onclick={allow}>{busy ? 'Connecting…' : `Connect ${info.client_name}`}</button>
					<button disabled={busy} onclick={deny}>Don't connect</button>
				</div>
				<p class="muted small">Not {me.name}? <button class="link" onclick={otherAccount}>Use another account</button></p>
			{/if}
		{/if}
	</section>
</div>

<style>
	.page {
		max-width: 32rem;
		margin: 2.5rem auto;
	}
	.galaxy {
		color: var(--muted);
		margin: 0 0 0.3rem;
	}
	.host {
		overflow-wrap: anywhere;
	}
	.small {
		font-size: 0.85rem;
	}
	.grant {
		margin: 1rem 0;
	}
	.grant p {
		margin: 0.4rem 0;
	}
	.notice {
		padding: 0.6rem 0.8rem;
		border-radius: 6px;
		background: var(--panel);
		border-left: 3px solid var(--warn);
	}
	.row {
		display: flex;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
</style>
