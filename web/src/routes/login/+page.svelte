<script lang="ts">
	import { cap, site, term } from '#lib/site.svelte.ts';
	import '#lib/app.css';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, errorMessage } from '#lib/api.ts';
	import { fetchManifest } from '#lib/manifest.ts';
	import { session, setToken } from '#lib/session.svelte.ts';
	import SignIn from '#lib/SignIn.svelte';
	import {
		clearHandoff,
		finishHandoff,
		forgetVerifier,
		isPending,
		passkeySignup,
		passkeysSupported,
		providerSignup,
		redeemCode,
		safeNext,
		takeHandoff,
		takeNext,
		type HandoffRequest
	} from '#lib/signin.ts';
	import type { Manifest, PendingApproval, Profile, Session } from '#lib/types.ts';

	type View = 'loading' | 'signin' | 'ticket' | 'pending' | 'signed-in' | 'handed-off' | 'error';
	let view = $state<View>('loading');
	let manifest = $state<Manifest | null>(null);
	let me = $state<Profile | null>(null);
	let handoff = $state<HandoffRequest | null>(null);
	let next = $state<string | null>(null);
	let error = $state('');
	let busy = $state(false);

	// Making an account.
	let name = $state('');
	let invite = $state('');
	let ticket = $state({ id: '', provider: '' });

	let canPasskey = $derived(!!manifest?.auth.passkeys && passkeysSupported());
	let providerOnly = $derived(manifest?.registration === 'oidc');

	onMount(async () => {
		const params = page.url.searchParams;
		const hash = new URLSearchParams(location.hash.slice(1));
		handoff = takeHandoff(params);
		next = safeNext(params.get('next'));
		if (location.search || location.hash) history.replaceState(history.state, '', '/login');

		try {
			manifest = await fetchManifest();
		} catch (err) {
			error = errorMessage(err);
			view = 'error';
			return;
		}

		if (hash.get('error')) error = hash.get('message') || hash.get('error') || '';
		if (hash.get('code')) {
			next ??= takeNext();
			try {
				const s = await redeemCode(hash.get('code')!);
				forgetVerifier();
				return signedIn(s);
			} catch (err) {
				error = errorMessage(err);
			}
		} else if (hash.get('signup')) {
			next ??= takeNext();
			ticket = { id: hash.get('signup')!, provider: hash.get('provider') ?? 'the provider' };
			name = hash.get('name') ?? '';
			view = 'ticket';
			return;
		}

		if (session.token) {
			try {
				me = await api<Profile>('GET', '/api/v1/me');
				view = 'signed-in';
				return;
			} catch {
				// The session ended; sign in again.
			}
		}
		view = 'signin';
	});

	function signedIn(s: Session) {
		setToken(s.token);
		me = s.player;
		error = '';
		if (!handoff && next) {
			goto(next);
			return;
		}
		view = 'signed-in';
	}

	function created(r: Session | PendingApproval) {
		forgetVerifier();
		if (isPending(r)) {
			view = 'pending';
			return;
		}
		signedIn(r);
	}

	async function run(fn: () => Promise<void>) {
		error = '';
		busy = true;
		try {
			await fn();
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	const signupWithPasskey = (e: SubmitEvent) => {
		e.preventDefault();
		run(async () => created(await passkeySignup(name, invite)));
	};
	const signupWithTicket = (e: SubmitEvent) => {
		e.preventDefault();
		run(async () => created(await providerSignup(ticket.id, name, invite)));
	};
	const continueToLauncher = () =>
		run(async () => {
			await finishHandoff(handoff!);
			view = 'handed-off';
		});

	async function signOut() {
		try {
			await api('POST', '/api/v1/auth/logout');
		} catch {
			// Forgotten either way.
		}
		setToken('');
		me = null;
		view = 'signin';
	}

	function cancelHandoff() {
		clearHandoff();
		handoff = null;
	}
</script>

<svelte:head>
	<title>Sign in · {site.value?.title ?? manifest?.name ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app">
	<section class="page">
		{#if manifest}<p class="galaxy">{manifest.name}</p>{/if}

		{#if view === 'loading'}
			<p class="muted">Loading…</p>
		{:else if view === 'error'}
			<p class="error-text">{error}</p>
		{:else if view === 'signin' && manifest}
			<h1>Sign in</h1>
			{#if handoff}
				<p class="notice">Your launcher sent you here. Sign in, and you'll be sent back to it.</p>
			{/if}
			{#if error}<p class="error-text" role="alert">{error}</p>{/if}
			<SignIn {manifest} next={next ?? ''} onsignin={signedIn} />

			<h2>New here?</h2>
			{#if manifest.auth.providers.length}
				<p class="muted">Continuing with {manifest.auth.providers.map((p) => p.name).join(' or ')} for the first time makes an account.</p>
			{/if}
			{#if providerOnly}
				{#if !manifest.auth.providers.length}
					<p class="muted">This {term('galaxy')} isn't taking new {term('player', 2)} right now.</p>
				{/if}
			{:else}
				{#if canPasskey}
					<form class="card signup" onsubmit={signupWithPasskey}>
						<label class="field">
							<span>{cap(term('player'))} name</span>
							<input bind:value={name} minlength="2" maxlength="32" required autocomplete="nickname" />
						</label>
						{#if manifest.registration === 'invite'}
							<label class="field">
								<span>Invite code</span>
								<input bind:value={invite} required autocomplete="off" />
							</label>
						{/if}
						<button type="submit" class="primary" disabled={busy}>{busy ? 'Waiting for your passkey…' : 'Create an account with a passkey'}</button>
					</form>
				{/if}
				<p class="muted">Or join from the LibreTroopers launcher, which makes a key for you.</p>
			{/if}
			{#if manifest.registration === 'approval'}
				<p class="muted">A GM approves new accounts before they can play.</p>
			{/if}
		{:else if view === 'ticket' && manifest}
			<h1>Create your account</h1>
			<p>Your {ticket.provider} account isn't on this {term('galaxy')} yet. Choose the name other {term('player', 2)} will see.</p>
			{#if error}<p class="error-text" role="alert">{error}</p>{/if}
			<form class="card signup" onsubmit={signupWithTicket}>
				<label class="field">
					<span>{cap(term('player'))} name</span>
					<input bind:value={name} minlength="2" maxlength="32" required autocomplete="nickname" />
				</label>
				{#if manifest.registration === 'invite'}
					<label class="field">
						<span>Invite code</span>
						<input bind:value={invite} required autocomplete="off" />
					</label>
				{/if}
				<div class="row">
					<button type="submit" class="primary" disabled={busy}>Create account</button>
					<button type="button" onclick={() => (view = 'signin')}>Cancel</button>
				</div>
			</form>
		{:else if view === 'pending'}
			<h1>Almost there</h1>
			<p>Your account was made and is waiting for a GM to approve it. Sign in again once they have.</p>
			<button onclick={() => (view = 'signin')}>Back to sign in</button>
		{:else if view === 'handed-off'}
			<h1>You're signed in</h1>
			<p>Go back to the launcher. You can close this tab.</p>
		{:else if view === 'signed-in' && me}
			{#if handoff}
				<h1>Sign in the launcher?</h1>
				<p>A launcher on this computer wants to sign in as <strong>{me.name}</strong>.</p>
				{#if error}<p class="error-text" role="alert">{error}</p>{/if}
				<div class="row">
					<button class="primary" disabled={busy} onclick={continueToLauncher}>Sign in the launcher</button>
					<button onclick={signOut}>Use another account</button>
					<button class="link" onclick={cancelHandoff}>Cancel</button>
				</div>
			{:else}
				<h1>Signed in as {me.name}</h1>
				{#if error}<p class="error-text" role="alert">{error}</p>{/if}
				<div class="links">
					<a class="button" href="/account">Your account</a>
					{#if me.role === 'gm'}<a class="button" href="/admin">Admin panel</a>{/if}
					<a class="button" href="/">War map</a>
					<button class="link" onclick={signOut}>Sign out</button>
				</div>
			{/if}
		{/if}
	</section>
</div>

<style>
	.page {
		max-width: 28rem;
		margin: 2.5rem auto;
	}
	.galaxy {
		color: var(--muted);
		margin: 0 0 0.3rem;
	}
	.notice {
		padding: 0.6rem 0.8rem;
		border-radius: 6px;
		background: var(--panel);
		border-left: 3px solid var(--accent);
	}
	.signup {
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
		margin-bottom: 0.8rem;
	}
	.links {
		display: flex;
		flex-wrap: wrap;
		gap: 0.6rem;
		align-items: center;
	}
</style>
