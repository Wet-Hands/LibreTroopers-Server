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
	import type { AIConnectApproved, AIConnectInfo, Manifest, Profile } from '#lib/types.ts';

	type View = 'loading' | 'error' | 'signin' | 'console' | 'ask' | 'leaving';
	let view = $state<View>('loading');
	let manifest = $state<Manifest | null>(null);
	let info = $state<AIConnectInfo | null>(null);
	let me = $state<Profile | null>(null);
	let error = $state('');
	let busy = $state(false);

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
			view = me.id === 'console' ? 'console' : 'ask';
		} catch {
			setToken('');
			view = 'signin';
		}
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
				<strong>{info.client_name}</strong> wants to look at the {term('galaxy')} for you. It will return to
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
			{:else if view === 'ask' && me}
				<div class="card grant">
					<p>It will act as <strong>{me.name}</strong>, and can:</p>
					<ul>
						<li>See the war: the map, planets, sectors and their history.</li>
						<li>See what your roles let you see in the admin panel, if anything, such as news drafts or the audit log.</li>
					</ul>
					<p>It <strong>can't</strong> change anything, or see how you sign in.</p>
					<p class="muted small">
						It stays connected while you use it. Disconnect it any time in <a href="/account?section=security">your account</a>, under
						Sign-in &amp; security.
					</p>
				</div>
				{#if error}<p class="error-text" role="alert">{error}</p>{/if}
				<div class="row">
					<button class="primary" disabled={busy} onclick={allow}>{busy ? 'Connecting…' : `Connect ${info.client_name}`}</button>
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
	.grant ul {
		margin: 0.3rem 0 0.6rem;
		padding-left: 1.2rem;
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
