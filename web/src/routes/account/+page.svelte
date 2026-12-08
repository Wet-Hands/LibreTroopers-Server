<script lang="ts">
	import Blurred from '#lib/Blurred.svelte';
	import RoleBadge from '#lib/RoleBadge.svelte';
	import { cap, site, term } from '#lib/site.svelte.ts';
	import '#lib/app.css';
	import { onMount } from 'svelte';
	import { api, errorMessage } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { notify } from '#lib/admin/state.svelte.ts';
	import Toasts from '#lib/admin/Toasts.svelte';
	import KeyFile from '#lib/KeyFile.svelte';
	import { signChallenge, type LoadedKey } from '#lib/keylogin.ts';
	import { fetchManifest } from '#lib/manifest.ts';
	import { session, setToken } from '#lib/session.svelte.ts';
	import SignIn from '#lib/SignIn.svelte';
	import { addPasskey, finishLink, linkProvider, passkeysSupported } from '#lib/signin.ts';
	import type { Credentials, Manifest, Profile } from '#lib/types.ts';

	type View = 'loading' | 'signin' | 'ready' | 'deleted' | 'error';
	let view = $state<View>('loading');
	let manifest = $state<Manifest | null>(null);
	let me = $state<Profile | null>(null);
	let creds = $state<Credentials | null>(null);
	let message = $state('');

	let keyMode = $state<'add' | 'replace'>('add');
	let confirmName = $state('');

	let total = $derived(creds ? creds.keys.length + creds.passkeys.length + creds.identities.length : 0);
	let unlinked = $derived((manifest?.auth.providers ?? []).filter((p) => !creds?.identities.some((i) => i.provider === p.id)));
	let canPasskey = $derived(!!manifest?.auth.passkeys && passkeysSupported());

	onMount(async () => {
		const hash = new URLSearchParams(location.hash.slice(1));
		if (location.hash) history.replaceState(history.state, '', '/account');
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
			[me, creds] = await Promise.all([api<Profile>('GET', '/api/v1/me'), api<Credentials>('GET', '/api/v1/me/credentials')]);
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
		notify(replace ? 'Your keys are replaced. Sign the launcher in again with the new key.' : 'Key added');
	}

	async function remove(kind: 'keys' | 'passkeys' | 'identities', id: string, what: string) {
		if (!confirm(`Remove ${what}? You won't be able to sign in with it any more.`)) return;
		const out = await act(() => api<Credentials>('DELETE', `/api/v1/me/${kind}/${encodeURIComponent(id)}`), `${what} removed`);
		if (out.ok) creds = out.value;
	}

	async function newPasskey() {
		const out = await act(addPasskey, 'Passkey added');
		if (out.ok) creds = out.value;
	}

	async function link(id: string) {
		await act(() => linkProvider(id));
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
</script>

<svelte:head>
	<title>Your account · {site.value?.title ?? manifest?.name ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app">
	<section class="page">
		{#if view === 'loading'}
			<p class="muted">Loading…</p>
		{:else if view === 'error'}
			<p class="error-text">{message}</p>
		{:else if view === 'deleted'}
			<h1>Account deleted</h1>
			<p>Your account and progress are gone. Thanks for playing.</p>
		{:else if view === 'signin' && manifest}
			<div class="narrow">
				<h1>Sign in to see your account</h1>
				<SignIn
					{manifest}
					next="/account"
					onsignin={(s) => {
						setToken(s.token);
						load();
					}}
				/>
			</div>
		{:else if view === 'ready' && me && creds}
			<div class="head">
				<div>
					<h1>{me.name}</h1>
					<p class="muted">
						Player on {manifest?.name} since {when(me.created_at)}
						· ID <Blurred value={me.id} what="Account ID" />
					</p>
					{#if me.clan}
						<p class="small">
							<a href="/clans/{me.clan.id}">[{me.clan.tag}] {me.clan.name}</a> · {me.clan.rank}
						</p>
					{/if}
					{#if me.roles.length}
						<p class="roles">
							{#each me.roles as r (r.id)}
								<RoleBadge name={r.name} color={r.color} title={[r.public ? '' : 'Hidden from others', r.expires_at ? `Until ${when(r.expires_at)}` : ''].filter(Boolean).join(' · ')} />
							{/each}
						</p>
					{/if}
				</div>
				<div class="row">
					{#if me.admin_panel}<a class="button" href="/admin">Admin panel</a>{/if}
					<button onclick={signOut}>Sign out</button>
				</div>
			</div>

			<h2>Keys</h2>
			<p class="muted">The launcher signs in with a key it keeps on your computer.</p>
			{#if creds.keys.length}
				<div class="table-wrap">
					<table>
						<thead><tr><th>Fingerprint</th><th>Added</th><th>Last used</th><th></th></tr></thead>
						<tbody>
							{#each creds.keys as k (k.fingerprint)}
								<tr>
									<td><Blurred value={k.fingerprint} /></td>
									<td title={when(k.added_at)}>{ago(k.added_at)}</td>
									<td title={when(k.last_used_at)}>{k.last_used_at ? ago(k.last_used_at) : 'Never'}</td>
									<td class="actions">
										<button class="small danger" disabled={total <= 1} title={total <= 1 ? 'Your only way to sign in' : ''} onclick={() => remove('keys', k.fingerprint, 'this key')}>Remove</button>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
			<div class="card keyfile">
				<div class="row mode" role="radiogroup" aria-label="What to do with the key file">
					<label><input type="radio" bind:group={keyMode} value="add" /> Add a key</label>
					<label><input type="radio" bind:group={keyMode} value="replace" /> Replace my keys</label>
				</div>
				<p class="muted small">
					{keyMode === 'add'
						? 'Choose the key file of another computer to sign in from it too.'
						: 'Use this if a key file was lost or copied. Your other keys stop working and your other sessions end.'}
				</p>
				<KeyFile compact label={keyMode === 'add' ? 'Choose a key file to add' : 'Choose your new key file'} onkey={useKey} />
			</div>

			{#if manifest?.auth.passkeys || creds.passkeys.length}
				<h2>Passkeys</h2>
				{#if creds.passkeys.length}
					<div class="table-wrap">
						<table>
							<thead><tr><th>Passkey</th><th>Added</th><th>Last used</th><th></th></tr></thead>
							<tbody>
								{#each creds.passkeys as pk (pk.id)}
									<tr>
										<td>{pk.name}</td>
										<td title={when(pk.added_at)}>{ago(pk.added_at)}</td>
										<td title={when(pk.last_used_at)}>{pk.last_used_at ? ago(pk.last_used_at) : 'Never'}</td>
										<td class="actions">
											<button class="small danger" disabled={total <= 1} onclick={() => remove('passkeys', pk.id, `the ${pk.name} passkey`)}>Remove</button>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
				{#if canPasskey}
					<p><button onclick={newPasskey}>Add a passkey</button></p>
				{:else if !manifest?.auth.passkeys}
					<p class="muted">This {term('galaxy')} has turned passkeys off.</p>
				{/if}
			{/if}

			{#if manifest?.auth.providers.length || creds.identities.length}
				<h2>Linked accounts</h2>
				{#if creds.identities.length}
					<div class="table-wrap">
						<table>
							<thead><tr><th>Provider</th><th>Account</th><th>Last used</th><th></th></tr></thead>
							<tbody>
								{#each creds.identities as id (id.id)}
									<tr>
										<td>{id.provider_name}</td>
										<td>{id.display || '—'}</td>
										<td title={when(id.last_used_at)}>{id.last_used_at ? ago(id.last_used_at) : 'Never'}</td>
										<td class="actions">
											<button class="small danger" disabled={total <= 1} onclick={() => remove('identities', id.id, `your ${id.provider_name} account`)}>Unlink</button>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
				{#if unlinked.length}
					<div class="row">
						{#each unlinked as p (p.id)}
							<button onclick={() => link(p.id)}>Link {p.name}</button>
						{/each}
					</div>
				{/if}
			{/if}

			<h2>Delete account</h2>
			<form class="card danger-zone" onsubmit={deleteAccount}>
				<p>Deletes your account and all your progress. This can't be undone.</p>
				<label class="field">
					<span>Type your {term('player')} name, <strong>{me.name}</strong>, to confirm</span>
					<input bind:value={confirmName} autocomplete="off" />
				</label>
				<div><button type="submit" class="danger solid" disabled={confirmName !== me.name}>Delete my account</button></div>
			</form>
		{/if}
	</section>
	<Toasts />
</div>

<style>
	.page {
		max-width: 52rem;
		margin: 2rem auto;
	}
	.narrow {
		max-width: 28rem;
		margin: 0 auto;
	}
	.head {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 1rem;
		flex-wrap: wrap;
	}
	.head h1 {
		margin-bottom: 0.2rem;
	}
	.head p {
		margin: 0;
	}
	.keyfile {
		margin-top: 0.8rem;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}
	.keyfile p {
		margin: 0;
	}
	.mode label {
		display: flex;
		gap: 0.35rem;
		align-items: center;
		cursor: pointer;
	}
	.small {
		font-size: 0.85rem;
	}
	.danger-zone {
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
		border-color: color-mix(in srgb, var(--bad) 40%, transparent);
	}
	.danger-zone p {
		margin: 0;
	}
	.roles {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem;
		margin: 0.2rem 0 0;
	}
</style>
