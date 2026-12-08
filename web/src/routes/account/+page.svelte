<script lang="ts">
	import Blurred from '#lib/Blurred.svelte';
	import ClanLogo from '#lib/ClanLogo.svelte';
	import RoleBadge from '#lib/RoleBadge.svelte';
	import { cap, formatOptions, num, site, term } from '#lib/site.svelte.ts';
	import '#lib/app.css';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, errorMessage } from '#lib/api.ts';
	import { act, ago, copy, when } from '#lib/admin/format.ts';
	import { notify } from '#lib/admin/state.svelte.ts';
	import Toasts from '#lib/admin/Toasts.svelte';
	import KeyFile from '#lib/KeyFile.svelte';
	import { signChallenge, type LoadedKey } from '#lib/keylogin.ts';
	import { fetchManifest } from '#lib/manifest.ts';
	import { session, setToken } from '#lib/session.svelte.ts';
	import SignIn from '#lib/SignIn.svelte';
	import { addPasskey, finishLink, linkProvider, passkeysSupported } from '#lib/signin.ts';
	import type { AIArea, AIToken, AITokenCreated, Credentials, Manifest, Profile } from '#lib/types.ts';
	import AIAreasPicker from '#lib/AIAreasPicker.svelte';
	import { allowedAreas, defaultScopes, describeScopes } from '#lib/ai.ts';

	type View = 'loading' | 'signin' | 'ready' | 'deleted' | 'error';
	let view = $state<View>('loading');
	let manifest = $state<Manifest | null>(null);
	let me = $state<Profile | null>(null);
	let creds = $state<Credentials | null>(null);
	let message = $state('');

	// The section shown, from ?section= so links and the back button work.
	const sections = [
		{ id: 'profile', label: 'Profile' },
		{ id: 'security', label: 'Sign-in & security' },
		{ id: 'clan', label: 'Clan' },
		{ id: 'roles', label: 'Roles' },
		{ id: 'delete', label: 'Delete account' }
	] as const;
	type Section = (typeof sections)[number]['id'];
	let section = $derived<Section>((sections.find((s) => s.id === page.url.searchParams.get('section'))?.id ?? 'profile') as Section);

	// AI assistants: tokens made here, and assistants signed in through.
	let aiTokens = $state<AIToken[]>([]);
	let aiForm = $state(false);
	let aiName = $state('');
	let aiDays = $state('30');
	let aiCreated = $state<AITokenCreated | null>(null);
	let aiAreas = $state<AIArea[]>([]);
	let aiScopes = $state<string[]>([]);
	// Whether the player's roles let them connect an assistant at all.
	let aiAllowed = $derived(allowedAreas(aiAreas).length > 0);
	// The address assistants connect to. Signing in through one only
	// works at the galaxy's public URL, which it checks.
	let mcpEndpoint = $derived(`${(manifest?.public_url || page.url.origin).replace(/\/+$/, '')}/mcp`);
	let aiCommand = $derived(
		aiCreated ? `claude mcp add --transport http libretroopers ${mcpEndpoint} --header "Authorization: Bearer ${aiCreated.secret}"` : ''
	);

	// Adding a key file, or replacing every key with one; null when closed.
	let keyMode = $state<'add' | 'replace' | null>(null);
	let confirmName = $state('');

	let total = $derived(creds ? creds.keys.length + creds.passkeys.length + creds.identities.length : 0);
	let unlinked = $derived((manifest?.auth.providers ?? []).filter((p) => !creds?.identities.some((i) => i.provider === p.id)));
	let canPasskey = $derived(!!manifest?.auth.passkeys && passkeysSupported());
	let initial = $derived((me?.name.trim().charAt(0) || '?').toUpperCase());
	let since = $derived(me ? new Date(me.created_at).toLocaleDateString(formatOptions().locale, { month: 'short', year: 'numeric' }) : '');
	// A date without the time, such as "Dec 8, 2026".
	const date = (iso: string) => new Date(iso).toLocaleDateString(formatOptions().locale, { dateStyle: 'medium' });

	onMount(async () => {
		const hash = new URLSearchParams(location.hash.slice(1));
		if (location.hash) history.replaceState(history.state, '', location.pathname + location.search);
		try {
			manifest = await fetchManifest();
		} catch (err) {
			message = errorMessage(err);
			view = 'error';
			return;
		}
		await load();
		if (view !== 'ready') return;
		if (hash.get('link')) {
			const p = manifest.auth.providers.find((x) => x.id === hash.get('provider'));
			const out = await act(() => finishLink(hash.get('link')!), `${p?.name ?? 'The account'} is linked. You can sign in with it now.`);
			if (out.ok) creds = out.value;
		} else if (hash.get('error')) {
			notify(hash.get('message') || hash.get('error')!, 'error');
		}
	});

	async function load() {
		if (!session.token) {
			view = 'signin';
			return;
		}
		try {
			let ai: { tokens: AIToken[] };
			let areas: { areas: AIArea[] };
			[me, creds, ai, areas] = await Promise.all([
				api<Profile>('GET', '/api/v1/me'),
				api<Credentials>('GET', '/api/v1/me/credentials'),
				api<{ tokens: AIToken[] }>('GET', '/api/v1/me/ai-tokens'),
				api<{ areas: AIArea[] }>('GET', '/api/v1/me/ai-areas')
			]);
			aiTokens = ai.tokens;
			aiAreas = areas.areas;
			view = 'ready';
		} catch {
			view = 'signin';
		}
	}

	async function useKey(key: LoadedKey) {
		const replace = keyMode === 'replace';
		if (replace && !confirm('Replace your keys with this one? Your other keys stop working and your other sessions end, including the launcher.')) return;
		if (creds?.keys.some((k) => k.fingerprint === key.fingerprint) && !replace) {
			throw new Error('That key is already on your account.');
		}
		const signed = await signChallenge(key);
		creds = await api<Credentials>('POST', '/api/v1/me/keys', { ...signed, replace });
		keyMode = null;
		notify(replace ? 'Your keys are replaced. Sign the launcher in again with the new key.' : 'Key added');
	}

	async function remove(kind: 'keys' | 'passkeys' | 'identities', id: string, what: string) {
		if (!confirm(`Remove ${what}? You won't be able to sign in with it any more.`)) return;
		const out = await act(() => api<Credentials>('DELETE', `/api/v1/me/${kind}/${encodeURIComponent(id)}`), `${cap(what)} removed`);
		if (out.ok) creds = out.value;
	}

	async function newPasskey() {
		const out = await act(addPasskey, 'Passkey added');
		if (out.ok) creds = out.value;
	}

	async function link(id: string) {
		await act(() => linkProvider(id));
	}

	async function loadAI() {
		const out = await act(() => api<{ tokens: AIToken[] }>('GET', '/api/v1/me/ai-tokens'));
		if (out.ok) aiTokens = out.value.tokens;
	}

	async function createAIToken(e: SubmitEvent) {
		e.preventDefault();
		const out = await act(
			() => api<AITokenCreated>('POST', '/api/v1/me/ai-tokens', { name: aiName, expires_in_days: Number(aiDays), scopes: aiScopes }),
			'Token made'
		);
		if (!out.ok) return;
		aiCreated = out.value;
		aiName = '';
		aiForm = false;
		await loadAI();
	}

	async function revokeAI(t: AIToken) {
		const question = t.signed_in
			? `Disconnect ${t.name}? It loses access at once, and has to ask you to sign in again.`
			: `Revoke the token "${t.name}"? Assistants using it lose access at once.`;
		if (!confirm(question)) return;
		const out = await act(() => api('DELETE', `/api/v1/me/ai-tokens/${encodeURIComponent(t.id)}`), t.signed_in ? `${t.name} disconnected` : 'Token revoked');
		if (!out.ok) return;
		if (aiCreated?.token.id === t.id) aiCreated = null;
		await loadAI();
	}

	async function deleteAccount(e: SubmitEvent) {
		e.preventDefault();
		if (!me || confirmName !== me.name) return;
		const out = await act(() => api('DELETE', '/api/v1/me'));
		if (!out.ok) return;
		setToken('');
		view = 'deleted';
	}

	async function signOut() {
		await act(() => api('POST', '/api/v1/auth/logout'));
		setToken('');
		me = null;
		view = 'signin';
	}

	const roleTitle = (r: { public: boolean; expires_at?: string }) =>
		[r.public ? '' : 'Hidden from others', r.expires_at ? `Until ${when(r.expires_at)}` : ''].filter(Boolean).join(' · ');
</script>

<svelte:head>
	<title>Your account · {site.value?.title ?? manifest?.name ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app">
	{#if view === 'loading'}
		<p class="muted center">Loading…</p>
	{:else if view === 'error'}
		<p class="error-text center">{message}</p>
	{:else if view === 'deleted'}
		<section class="narrow">
			<h1>Account deleted</h1>
			<p>Your account and progress are gone. Thanks for playing.</p>
		</section>
	{:else if view === 'signin' && manifest}
		<section class="narrow">
			<h1>Sign in to see your account</h1>
			<SignIn
				{manifest}
				next="/account"
				onsignin={(s) => {
					setToken(s.token);
					load();
				}}
			/>
		</section>
	{:else if view === 'ready' && me && creds}
		<div class="layout">
			<aside>
				<div class="card who">
					<div class="who-head">
						<div class="avatar" aria-hidden="true">{initial}</div>
						<div>
							<div class="name">{me.name}</div>
							<div class="muted small">Level {num(me.progress.level)} · since {since}</div>
						</div>
					</div>
					{#if me.roles.length}
						<div class="badges">
							{#each me.roles as r (r.id)}<RoleBadge name={r.name} color={r.color} title={roleTitle(r)} />{/each}
						</div>
					{/if}
					{#if me.clan}<a class="small clan-link" href="/clans/{me.clan.id}">[{me.clan.tag}] {me.clan.name} · {me.clan.rank}</a>{/if}
				</div>
				<nav aria-label="Account">
					{#each sections as s (s.id)}
						<a href="?section={s.id}" class="side" class:danger={s.id === 'delete'} aria-current={section === s.id ? 'page' : undefined}>{s.label}</a>
					{/each}
				</nav>
				<div class="side-actions">
					{#if me.admin_panel}<a class="button" href="/admin">Admin panel</a>{/if}
					<button onclick={signOut}>Sign out</button>
				</div>
			</aside>

			<main>
				{#if section === 'profile'}
					<div class="title">
						<h1>Profile</h1>
						<p class="muted">{cap(term('player'))} on {manifest?.name} since {date(me.created_at)}.</p>
					</div>
					<section class="stats">
						<div class="card stat">
							<span class="label">Level</span>
							<strong>{num(me.progress.level)}</strong>
							<span class="muted small">{num(me.progress.xp)} XP</span>
						</div>
						<div class="card stat">
							<span class="label">{cap(term('mission', 2))}</span>
							<strong>{num(me.missions_completed)}</strong>
							<span class="muted small">completed</span>
						</div>
						<div class="card stat">
							<span class="label">Currency</span>
							<strong>{num(me.progress.currency)}</strong>
							<span class="muted small">to spend</span>
						</div>
						<div class="card stat">
							<span class="label">Standing</span>
							{#if me.probation}
								<strong class="warn-text">On probation</strong>
								<span class="muted small">Can't host {term('mission', 2)} yet</span>
							{:else}
								<strong class="good-text">Trusted</strong>
								<span class="muted small">Trust level {me.trust_level}</span>
							{/if}
						</div>
					</section>
					<section class="card">
						<h2>Account ID</h2>
						<p class="muted small">GMs may ask for it when helping you. Keep it to yourself otherwise.</p>
						<p><Blurred value={me.id} what="Account ID" /></p>
					</section>
				{:else if section === 'security'}
					<div class="title">
						<h1>Sign-in &amp; security</h1>
						<p class="muted">How you get into {manifest?.name}, on the website and in the launcher.</p>
					</div>

					<section class="card summary" class:ok={total >= 2}>
						<div class="shield" aria-hidden="true">
							<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 4 6v6c0 4.5 3.4 8.3 8 9 4.6-.7 8-4.5 8-9V6z" />{#if total >= 2}<path d="m9 12 2 2 4-4" />{:else}<path d="M12 8v4M12 16h.01" />{/if}</svg>
						</div>
						<div class="grow">
							<strong>You have {total} way{total === 1 ? '' : 's'} to sign in</strong>
							<p class="muted small">
								{total >= 2 ? "Keep at least two, so a lost key or phone doesn't lock you out." : 'Add another, so losing this one doesn’t lock you out.'}
							</p>
						</div>
						<div class="counts">
							{#if creds.keys.length}<span class="chip">{creds.keys.length} key{creds.keys.length === 1 ? '' : 's'}</span>{/if}
							{#if creds.passkeys.length}<span class="chip">{creds.passkeys.length} passkey{creds.passkeys.length === 1 ? '' : 's'}</span>{/if}
							{#each creds.identities as i (i.id)}<span class="chip">{i.provider_name}</span>{/each}
						</div>
					</section>

					<section class="card">
						<div class="card-head">
							<div>
								<h2>Launcher keys</h2>
								<p class="muted small">The launcher signs in with a key it keeps on each computer.</p>
							</div>
							<div class="row">
								<button class:active={keyMode === 'add'} onclick={() => (keyMode = keyMode === 'add' ? null : 'add')}>Add a key file</button>
								<button class:active={keyMode === 'replace'} onclick={() => (keyMode = keyMode === 'replace' ? null : 'replace')}>Replace my keys</button>
							</div>
						</div>
						{#if keyMode}
							<div class="keyfile">
								<p class="muted small">
									{keyMode === 'add'
										? 'Choose the key file of another computer to sign in from it too.'
										: 'For a key file that was lost or copied. Your other keys stop working and your other sessions end.'}
								</p>
								<KeyFile compact label={keyMode === 'add' ? 'Choose a key file to add' : 'Choose your new key file'} onkey={useKey} />
							</div>
						{/if}
						{#each creds.keys as k (k.fingerprint)}
							<div class="item">
								<svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="15" r="4" /><path d="m10.8 12.2 8.7-8.7M17 6l3 3M15 8l2 2" /></svg>
								<div class="grow">
									<Blurred value={k.fingerprint} />
									<div class="muted small">Added {date(k.added_at)} · {k.last_used_at ? `last used ${ago(k.last_used_at)}` : 'never used'}</div>
								</div>
								<button class="small danger" disabled={total <= 1} title={total <= 1 ? 'Your only way to sign in' : ''} onclick={() => remove('keys', k.fingerprint, 'this key')}>Remove</button>
							</div>
						{:else}
							<p class="item muted small">No keys yet. The launcher makes one the first time it signs in.</p>
						{/each}
					</section>

					{#if manifest?.auth.passkeys || creds.passkeys.length}
						<section class="card">
							<div class="card-head">
								<div>
									<h2>Passkeys</h2>
									<p class="muted small">Sign in on the website with your device's lock: fingerprint, face or PIN.</p>
								</div>
								{#if canPasskey}<button class="primary" onclick={newPasskey}>Add a passkey</button>{/if}
							</div>
							{#each creds.passkeys as pk (pk.id)}
								<div class="item">
									<svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="12" rx="2" /><path d="M2 20h20" /></svg>
									<div class="grow">
										<div>{pk.name}</div>
										<div class="muted small">Added {date(pk.added_at)} · {pk.last_used_at ? `last used ${ago(pk.last_used_at)}` : 'never used'}</div>
									</div>
									<button class="small danger" disabled={total <= 1} onclick={() => remove('passkeys', pk.id, `the ${pk.name} passkey`)}>Remove</button>
								</div>
							{/each}
							{#if !manifest?.auth.passkeys}
								<p class="item muted small">This {term('galaxy')} has turned passkeys off.</p>
							{:else if !canPasskey && !creds.passkeys.length}
								<p class="item muted small">This browser can't make passkeys.</p>
							{/if}
						</section>
					{/if}

					{#if manifest?.auth.providers.length || creds.identities.length}
						<section class="card">
							<div class="card-head">
								<div>
									<h2>Linked accounts</h2>
									<p class="muted small">Sign in with an account you already have.</p>
								</div>
							</div>
							{#each creds.identities as id (id.id)}
								<div class="item">
									<span class="provider" aria-hidden="true">{id.provider_name.charAt(0).toUpperCase()}</span>
									<div class="grow">
										<div>{id.provider_name}</div>
										<div class="muted small">{id.display ? `Linked as ${id.display}` : 'Linked'} · {id.last_used_at ? `last used ${ago(id.last_used_at)}` : 'never used'}</div>
									</div>
									<button class="small danger" disabled={total <= 1} onclick={() => remove('identities', id.id, `your ${id.provider_name} account`)}>Unlink</button>
								</div>
							{/each}
							{#each unlinked as p (p.id)}
								<div class="item">
									<span class="provider" aria-hidden="true">{p.name.charAt(0).toUpperCase()}</span>
									<div class="grow">
										<div>{p.name}</div>
										<div class="muted small">Not linked</div>
									</div>
									<button class="small" onclick={() => link(p.id)}>Link {p.name}</button>
								</div>
							{/each}
						</section>
					{/if}

					<section class="card" id="ai">
						<div class="card-head">
							<div>
								<h2>AI assistants</h2>
								<p class="muted small">
									Let an AI assistant look at the war for you. It uses your assistant's own subscription and acts as you, in the areas you
									choose when you connect it, out of those your roles let assistants use. For now assistants can only read.
								</p>
							</div>
							{#if aiAllowed}
								<button
									class:active={aiForm}
									onclick={() => {
										aiForm = !aiForm;
										if (aiForm) aiScopes = defaultScopes(aiAreas);
									}}>Make a token</button
								>
							{/if}
						</div>

						{#if !aiAllowed}
							<p class="item muted small">Your roles don't let you connect AI assistants. A game master can allow it in the roles.</p>
						{:else}
							<div class="ai-how">
								<p class="small">
									<strong>Sign in through the assistant.</strong> Add the galaxy to it as a custom connector (a remote MCP server) with this
									address. It sends you here to sign in and approve it, and appears below. No token needed.
								</p>
								<div class="row">
									<code class="endpoint">{mcpEndpoint}</code>
									<button class="small" onclick={() => copy(mcpEndpoint, 'Address copied')}>Copy</button>
								</div>
								<p class="muted small">
									With Claude Code: <code>claude mcp add --transport http libretroopers {mcpEndpoint}</code>, then <code>/mcp</code> to sign in.
									For an assistant that can't sign in, make a token instead.
								</p>
							</div>

							{#if aiForm}
								<form class="ai-form" onsubmit={createAIToken}>
									<label class="field">
										<span>Name</span>
										<input type="text" maxlength="64" placeholder="Assistant on my laptop" bind:value={aiName} required />
									</label>
									<label class="field">
										<span>Works for</span>
										<select bind:value={aiDays}>
											<option value="7">7 days</option>
											<option value="30">30 days</option>
											<option value="90">90 days</option>
											<option value="365">1 year</option>
											<option value="0">Until revoked</option>
										</select>
									</label>
									<div class="ai-areas">
										<AIAreasPicker areas={aiAreas} bind:scopes={aiScopes} />
									</div>
									<button class="primary" type="submit" disabled={aiScopes.length === 0}>Make token</button>
								</form>
							{/if}
						{/if}

						{#if aiCreated}
							<div class="ai-created">
								<p class="small"><strong>Copy the token now.</strong> It won't be shown again. Anyone with it can do what it allows, as you.</p>
								<div class="row">
									<code class="secret">{aiCreated.secret}</code>
									<button class="small" onclick={() => aiCreated && copy(aiCreated.secret, 'Token copied')}>Copy</button>
								</div>
								<p class="muted small">
									Give it to the assistant as the header <code>Authorization: Bearer &lt;token&gt;</code> on the address above. With Claude
									Code:
								</p>
								<div class="row">
									<code class="secret">{aiCommand}</code>
									<button class="small" onclick={() => copy(aiCommand, 'Command copied')}>Copy</button>
								</div>
								<div><button class="small link" onclick={() => (aiCreated = null)}>Done</button></div>
							</div>
						{/if}

						{#each aiTokens as t (t.id)}
							<div class="item">
								<svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v3M5.6 5.6l2.1 2.1M3 12h3M18.4 5.6l-2.1 2.1M21 12h-3" /><rect x="7" y="11" width="10" height="9" rx="2" /><path d="M10 15h.01M14 15h.01" /></svg>
								<div class="grow">
									<div>{t.name}</div>
									<div class="muted small">{describeScopes(aiAreas, t.scopes)}</div>
									<div class="muted small">
										{t.signed_in ? 'Signed in through the assistant' : 'Token'} · {t.last_used_at ? `last used ${ago(t.last_used_at)}` : 'never used'}
										· {#if !t.expires_at}never expires{:else if new Date(t.expires_at).getTime() < Date.now()}<span class="bad-text">expired</span>{:else if t.signed_in}stays connected while used{:else}expires {ago(t.expires_at)}{/if}
									</div>
								</div>
								<button class="small danger" onclick={() => revokeAI(t)}>{t.signed_in ? 'Disconnect' : 'Revoke'}</button>
							</div>
						{:else}
							<p class="item muted small">No assistants connected.</p>
						{/each}
					</section>
				{:else if section === 'clan'}
					<div class="title">
						<h1>Clan</h1>
						<p class="muted">Each {term('player')} can be in one clan.</p>
					</div>
					{#if me.clan}
						<section class="card clan">
							<ClanLogo url={me.clan.logo_url} tag={me.clan.tag} size={4} />
							<div class="grow">
								<strong class="clan-name">[{me.clan.tag}] {me.clan.name}</strong>
								<div class="muted small">Your rank: {me.clan.rank}</div>
							</div>
							<a class="button" href="/clans/{me.clan.id}">Open the clan</a>
						</section>
					{:else}
						<section class="card">
							<p>You aren't in a clan.</p>
							<div class="row">
								<a class="button" href="/clans">Find a clan</a>
								{#if me.permissions.includes('found_clans')}<a class="button" href="/clans/new">Found a clan</a>{/if}
							</div>
						</section>
					{/if}
				{:else if section === 'roles'}
					<div class="title">
						<h1>Roles</h1>
						<p class="muted">GMs give roles. Public ones show as badges next to your name.</p>
					</div>
					<section class="card">
						{#each me.roles as r (r.id)}
							<div class="item">
								<RoleBadge name={r.name} color={r.color} />
								<div class="grow muted small">
									{r.public ? 'Shown to others' : 'Hidden from others'}{r.expires_at ? ` · until ${date(r.expires_at)} (${ago(r.expires_at)})` : ''}
								</div>
							</div>
						{:else}
							<p class="muted">You have no roles yet.</p>
						{/each}
					</section>
				{:else if section === 'delete'}
					<div class="title">
						<h1>Delete account</h1>
						<p class="muted">Deletes your account and all your progress. This can't be undone.</p>
					</div>
					<form class="card danger-zone" onsubmit={deleteAccount}>
						{#if me.clan}<p class="small">You'll leave [{me.clan.tag}] {me.clan.name}. If you lead it, the next in rank takes over.</p>{/if}
						<label class="field">
							<span>Type your {term('player')} name, <strong>{me.name}</strong>, to confirm</span>
							<input bind:value={confirmName} autocomplete="off" />
						</label>
						<div><button type="submit" class="danger solid" disabled={confirmName !== me.name}>Delete my account</button></div>
					</form>
				{/if}
			</main>
		</div>
	{/if}
	<Toasts />
</div>

<style>
	.center {
		text-align: center;
		margin-top: 4rem;
	}
	.narrow {
		max-width: 28rem;
		margin: 2rem auto;
	}
	.layout {
		max-width: 70rem;
		margin: 0 auto;
		display: flex;
		gap: 1.75rem;
		flex-wrap: wrap;
		align-items: flex-start;
	}
	aside {
		flex: 1 1 15rem;
		max-width: 18rem;
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	main {
		flex: 999 1 35rem;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
	}
	.who {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}
	.who-head {
		display: flex;
		gap: 0.75rem;
		align-items: center;
	}
	.avatar {
		width: 3rem;
		height: 3rem;
		border-radius: 50%;
		flex-shrink: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		font-size: 1.25rem;
		font-weight: 700;
		color: var(--accent);
		background: var(--panel-raised);
		border: 2px solid var(--accent);
	}
	.name {
		font-weight: 600;
		font-size: 1.05rem;
		overflow-wrap: anywhere;
	}
	.badges {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem;
	}
	.clan-link {
		text-decoration: none;
	}
	nav {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
	}
	.side {
		padding: 0.6rem 0.75rem;
		border-radius: 8px;
		color: var(--muted);
		text-decoration: none;
	}
	.side:hover {
		color: var(--text);
		background: var(--panel);
	}
	.side[aria-current='page'] {
		color: var(--text);
		background: var(--panel-raised);
		font-weight: 600;
	}
	.side.danger {
		color: var(--bad);
	}
	.side-actions {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding-top: 0.75rem;
		border-top: 1px solid var(--line);
	}
	.side-actions > * {
		text-align: center;
	}
	.title h1 {
		margin: 0 0 0.3rem;
	}
	.title p {
		margin: 0;
	}
	h2 {
		margin: 0 0 0.25rem;
		font-size: 1.05rem;
	}
	.small {
		font-size: 0.85rem;
	}
	.card p {
		margin: 0;
	}
	.stats {
		display: grid;
		gap: 1rem;
		grid-template-columns: repeat(auto-fit, minmax(10rem, 1fr));
	}
	.stat {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}
	.stat strong {
		font-size: 1.75rem;
	}
	.label {
		font-size: 0.75rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--muted);
	}
	.good-text {
		color: var(--good);
		font-size: 1.25rem !important;
	}
	.warn-text {
		color: var(--warn);
		font-size: 1.25rem !important;
	}
	.summary {
		display: flex;
		gap: 1.1rem;
		align-items: center;
		flex-wrap: wrap;
		border-color: color-mix(in srgb, var(--warn) 45%, transparent);
	}
	.summary.ok {
		border-color: color-mix(in srgb, var(--good) 45%, transparent);
	}
	.shield {
		width: 2.75rem;
		height: 2.75rem;
		border-radius: 50%;
		flex-shrink: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		color: var(--warn);
		background: color-mix(in srgb, var(--warn) 14%, transparent);
	}
	.summary.ok .shield {
		color: var(--good);
		background: color-mix(in srgb, var(--good) 14%, transparent);
	}
	.grow {
		flex: 1 1 15rem;
		min-width: 0;
	}
	.counts {
		display: flex;
		gap: 0.4rem;
		flex-wrap: wrap;
	}
	.chip {
		padding: 0.1rem 0.6rem;
		border-radius: 999px;
		font-size: 0.8rem;
		background: var(--panel-raised);
		border: 1px solid var(--line-strong);
	}
	.card-head {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 1rem;
		flex-wrap: wrap;
		padding-bottom: 0.9rem;
	}
	.card-head .row {
		flex-wrap: wrap;
	}
	button.active {
		border-color: var(--accent);
	}
	.keyfile {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.9rem 0;
		border-top: 1px solid var(--line);
	}
	.item {
		display: flex;
		align-items: center;
		gap: 0.9rem;
		padding: 0.9rem 0;
		border-top: 1px solid var(--line);
		flex-wrap: wrap;
	}
	.card > .item:first-child {
		border-top: 0;
		padding-top: 0;
	}
	.card > .item:last-child {
		padding-bottom: 0;
	}
	.card-head button {
		white-space: nowrap;
	}
	.item svg {
		color: var(--muted);
		flex-shrink: 0;
	}
	.provider {
		width: 2rem;
		height: 2rem;
		border-radius: 8px;
		flex-shrink: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		font-weight: 700;
		background: var(--panel-raised);
		border: 1px solid var(--line-strong);
	}
	.clan {
		display: flex;
		gap: 1rem;
		align-items: center;
		flex-wrap: wrap;
	}
	.clan-name {
		font-size: 1.1rem;
	}
	.ai-how,
	.ai-created,
	.ai-form {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.9rem 0;
		border-top: 1px solid var(--line);
	}
	.ai-form {
		flex-direction: row;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: 1rem;
	}
	.ai-areas {
		flex-basis: 100%;
	}
	.ai-form .field {
		margin: 0;
	}
	.ai-form input {
		width: 16rem;
		max-width: 100%;
	}
	.ai-created {
		padding-left: 0.8rem;
		border-left: 3px solid var(--good);
	}
	.ai-how .row,
	.ai-created .row {
		align-items: center;
		flex-wrap: nowrap;
	}
	.ai-how .row button,
	.ai-created .row button {
		flex: none;
		width: auto;
	}
	.endpoint,
	.secret {
		flex: 1 1 0;
		min-width: 0;
		overflow-wrap: anywhere;
		padding: 0.35rem 0.55rem;
		border-radius: 6px;
		background: var(--panel-raised);
		border: 1px solid var(--line);
	}
	.bad-text {
		color: var(--bad);
	}
	.danger-zone {
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
		border-color: color-mix(in srgb, var(--bad) 40%, transparent);
	}
	/* Last, so it wins over the rules above. */
	@media (max-width: 720px) {
		aside {
			max-width: none;
		}
		/* The sections as a wrapping row, so the page starts near the top. */
		nav {
			flex-direction: row;
			flex-wrap: wrap;
		}
		.side-actions {
			flex-direction: row;
			flex-wrap: wrap;
		}
	}
</style>
