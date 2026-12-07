<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, copy, when } from '#lib/admin/format.ts';
	import type { AdminAuth, AdminProvider, ProviderInput, ProviderKind } from '#lib/types.ts';

	let data = $state<AdminAuth | null>(null);

	async function load() {
		const out = await act(() => get<AdminAuth>('/api/v1/admin/auth'));
		if (out.ok) data = out.value;
	}

	async function setPasskeys(on: boolean) {
		const out = await act(() => api('PUT', '/api/v1/admin/settings/auth.passkeys', { value: on }), on ? 'Passkeys turned on' : 'Passkeys turned off');
		if (out.ok) await load();
	}

	// Editing a provider.
	interface Draft {
		id: string;
		isNew: boolean;
		hasSecret: boolean;
		kind: ProviderKind;
		name: string;
		enabled: boolean;
		position: number;
		client_id: string;
		client_secret: string;
		scopes: string;
		issuer: string;
		auth_url: string;
		token_url: string;
		userinfo_url: string;
		id_field: string;
		name_field: string;
		hint?: string;
	}

	type Preset = Partial<Draft> & { label: string };
	const PRESETS: Preset[] = [
		{ label: 'Discord', id: 'discord', kind: 'oauth2', name: 'Discord', scopes: 'identify', auth_url: 'https://discord.com/oauth2/authorize', token_url: 'https://discord.com/api/oauth2/token', userinfo_url: 'https://discord.com/api/users/@me', id_field: 'id', name_field: 'global_name, username', hint: 'Make an application at discord.com/developers, then add the redirect URI under OAuth2.' },
		{ label: 'GitHub', id: 'github', kind: 'oauth2', name: 'GitHub', scopes: '', auth_url: 'https://github.com/login/oauth/authorize', token_url: 'https://github.com/login/oauth/access_token', userinfo_url: 'https://api.github.com/user', id_field: 'id', name_field: 'login', hint: 'Make an OAuth app in GitHub under Settings, Developer settings. Its callback URL is the redirect URI.' },
		{ label: 'Google', id: 'google', kind: 'oidc', name: 'Google', scopes: 'openid profile', issuer: 'https://accounts.google.com', hint: 'Make an OAuth client ID (web application) in the Google Cloud console, with the redirect URI as an authorized redirect URI.' },
		{ label: 'GitLab', id: 'gitlab', kind: 'oidc', name: 'GitLab', scopes: 'openid profile', issuer: 'https://gitlab.com', hint: 'Make an application in GitLab under Preferences, Applications, with the openid and profile scopes.' },
		{ label: 'Other OpenID Connect', id: '', kind: 'oidc', name: '', scopes: 'openid profile', issuer: '', hint: 'Any OpenID Connect provider, such as Authentik, Keycloak or Authelia. The issuer is the address its /.well-known/openid-configuration is under.' },
		{ label: 'Other OAuth2', id: '', kind: 'oauth2', name: '', scopes: '', hint: 'For providers without OpenID Connect. The user-info address must answer JSON with a stable account ID.' }
	];

	let draft = $state<Draft | null>(null);

	function blank(): Draft {
		return {
			id: '', isNew: true, hasSecret: false, kind: 'oidc', name: '', enabled: true, position: data?.providers.length ?? 0,
			client_id: '', client_secret: '', scopes: '', issuer: '', auth_url: '', token_url: '', userinfo_url: '', id_field: 'id', name_field: ''
		};
	}

	function addFrom(p: Preset) {
		const { label: _label, ...rest } = p;
		const taken = data?.providers.some((x) => x.id === rest.id);
		draft = { ...blank(), ...rest, id: taken ? '' : (rest.id ?? '') };
	}

	function edit(p: AdminProvider) {
		draft = {
			...blank(),
			id: p.id, isNew: false, hasSecret: p.has_secret, kind: p.kind, name: p.name, enabled: p.enabled, position: p.position,
			client_id: p.client_id, scopes: p.scopes.join(' '), issuer: p.issuer ?? '', auth_url: p.auth_url ?? '', token_url: p.token_url ?? '',
			userinfo_url: p.userinfo_url ?? '', id_field: p.id_field ?? 'id', name_field: p.name_field ?? ''
		};
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		const d = draft;
		if (!d) return;
		const body: ProviderInput = {
			kind: d.kind, name: d.name.trim(), enabled: d.enabled, position: Number(d.position) || 0, client_id: d.client_id.trim(),
			scopes: d.scopes.split(/[\s,]+/).filter(Boolean)
		};
		if (d.client_secret || !d.hasSecret) body.client_secret = d.client_secret;
		if (d.kind === 'oidc') body.issuer = d.issuer.trim();
		else Object.assign(body, { auth_url: d.auth_url.trim(), token_url: d.token_url.trim(), userinfo_url: d.userinfo_url.trim(), id_field: d.id_field.trim(), name_field: d.name_field.trim() });
		const id = d.id.trim().toLowerCase();
		const out = await act(() => api<AdminProvider>('PUT', `/api/v1/admin/auth/providers/${encodeURIComponent(id)}`, body), `${body.name} saved`);
		if (out.ok) {
			draft = null;
			await load();
		}
	}

	async function toggle(p: AdminProvider) {
		const body: ProviderInput = { kind: p.kind, name: p.name, enabled: !p.enabled, position: p.position, client_id: p.client_id, scopes: p.scopes, issuer: p.issuer, auth_url: p.auth_url, token_url: p.token_url, userinfo_url: p.userinfo_url, id_field: p.id_field, name_field: p.name_field };
		const out = await act(() => api('PUT', `/api/v1/admin/auth/providers/${encodeURIComponent(p.id)}`, body), p.enabled ? `${p.name} turned off` : `${p.name} turned on`);
		if (out.ok) await load();
	}

	async function remove(p: AdminProvider) {
		const who = p.accounts ? ` ${p.accounts} account${p.accounts === 1 ? '' : 's'} sign in with it; they keep their other ways to sign in.` : '';
		if (!confirm(`Remove ${p.name}?${who}`)) return;
		const out = await act(() => api('DELETE', `/api/v1/admin/auth/providers/${encodeURIComponent(p.id)}`), `${p.name} removed`);
		if (out.ok) await load();
	}

	onMount(load);
</script>

<h1>Sign-in</h1>
<p class="muted">Players always sign in with the launcher's key. These are extra ways to sign in on the galaxy's website, which the launcher can use too.</p>

{#if data}
	<h2>Passkeys</h2>
	<div class="card stack">
		<label class="switch">
			<input type="checkbox" checked={data.passkeys.enabled} onchange={(e) => setPasskeys(e.currentTarget.checked)} />
			<strong>Let players sign in with passkeys</strong>
		</label>
		{#if data.passkeys.problem}
			<p class="warn-text">Passkeys can't work yet: {data.passkeys.problem}. Set <code>galaxy.public_url</code> in config.toml.</p>
		{:else}
			<p class="muted small">
				Passkeys are made for <code>{data.passkeys.rp_id}</code>. If the galaxy moves to another domain, existing passkeys stop working.
			</p>
		{/if}
	</div>

	<h2>Sign-in providers</h2>
	<div class="card stack">
		<div>
			<span class="muted">Redirect URI to give each provider:</span>
			<button class="link mono" title="Copy" onclick={() => copy(data!.callback_url, 'Redirect URI copied')}>{data.callback_url}</button>
		</div>
		<p class="muted small">Set the registration setting to "Sign-in provider only" to make new players sign up with one of these.</p>
	</div>

	{#if data.providers.length}
		<div class="table-wrap providers">
			<table>
				<thead><tr><th>Provider</th><th>Kind</th><th>Accounts</th><th>Changed</th><th></th></tr></thead>
				<tbody>
					{#each data.providers as p (p.id)}
						<tr>
							<td>
								<strong>{p.name}</strong> <span class="muted mono">{p.id}</span>
								{#if !p.enabled}<span class="badge">Off</span>{/if}
								{#if !p.has_secret}<span class="badge warn" title="Most providers need a client secret">No secret</span>{/if}
							</td>
							<td>{p.kind === 'oidc' ? 'OpenID Connect' : 'OAuth2'}</td>
							<td>{p.accounts}</td>
							<td title={when(p.updated_at)}>{ago(p.updated_at)}</td>
							<td class="actions">
								<button class="small" onclick={() => edit(p)}>Edit</button>
								<button class="small" onclick={() => toggle(p)}>{p.enabled ? 'Turn off' : 'Turn on'}</button>
								<button class="small danger" onclick={() => remove(p)}>Remove</button>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}

	{#if draft}
		<form class="card editor" onsubmit={save}>
			<h3>{draft.isNew ? 'Add a provider' : `Edit ${draft.name}`}</h3>
			{#if draft.hint}<p class="muted small">{draft.hint}</p>{/if}
			<div class="grid">
				<label class="field">
					<span>Name on the button</span>
					<input bind:value={draft.name} required maxlength="64" />
				</label>
				<label class="field">
					<span>ID</span>
					<input class="mono" bind:value={draft.id} required pattern="[a-z0-9][a-z0-9\-]{'{0,31}'}" disabled={!draft.isNew} title="a-z, 0-9 and -" />
				</label>
				<label class="field">
					<span>Client ID</span>
					<input class="mono" bind:value={draft.client_id} required autocomplete="off" />
				</label>
				<label class="field">
					<span>Client secret</span>
					<input class="mono" type="password" bind:value={draft.client_secret} autocomplete="new-password" placeholder={draft.hasSecret ? 'Stored; leave empty to keep it' : ''} />
				</label>
				{#if draft.kind === 'oidc'}
					<label class="field wide">
						<span>Issuer</span>
						<input class="mono" type="url" bind:value={draft.issuer} required placeholder="https://auth.example.com" />
					</label>
				{:else}
					<label class="field wide">
						<span>Authorization URL</span>
						<input class="mono" type="url" bind:value={draft.auth_url} required />
					</label>
					<label class="field wide">
						<span>Token URL</span>
						<input class="mono" type="url" bind:value={draft.token_url} required />
					</label>
					<label class="field wide">
						<span>User info URL</span>
						<input class="mono" type="url" bind:value={draft.userinfo_url} required />
					</label>
					<label class="field">
						<span>ID field</span>
						<input class="mono" bind:value={draft.id_field} placeholder="id" />
					</label>
					<label class="field">
						<span>Name fields <small>first one set wins</small></span>
						<input class="mono" bind:value={draft.name_field} placeholder="username" />
					</label>
				{/if}
				<label class="field">
					<span>Scopes</span>
					<input class="mono" bind:value={draft.scopes} placeholder={draft.kind === 'oidc' ? 'openid profile' : ''} />
				</label>
				<label class="field">
					<span>Order</span>
					<input type="number" bind:value={draft.position} step="1" />
				</label>
			</div>
			<label class="switch"><input type="checkbox" bind:checked={draft.enabled} /> Players can use it</label>
			<div class="row">
				<button type="submit" class="primary">Save</button>
				<button type="button" onclick={() => (draft = null)}>Cancel</button>
			</div>
		</form>
	{:else}
		<div class="presets">
			<span class="muted">Add:</span>
			{#each PRESETS as p}
				<button onclick={() => addFrom(p)}>{p.label}</button>
			{/each}
		</div>
	{/if}
{:else}
	<p class="muted">Loading…</p>
{/if}

<style>
	.stack {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}
	.stack p {
		margin: 0;
	}
	.small {
		font-size: 0.85rem;
	}
	.warn-text {
		color: var(--warn);
	}
	.switch {
		display: flex;
		gap: 0.5rem;
		align-items: center;
		cursor: pointer;
	}
	.providers {
		margin-top: 0.8rem;
	}
	.presets {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		align-items: center;
		margin-top: 0.8rem;
	}
	.editor {
		margin-top: 0.8rem;
		display: flex;
		flex-direction: column;
		gap: 0.8rem;
	}
	.editor h3 {
		margin: 0;
	}
	.editor p {
		margin: 0;
	}
	.grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.7rem 1rem;
	}
	.grid .wide {
		grid-column: 1 / -1;
	}
	.grid input {
		width: 100%;
	}
	@media (max-width: 640px) {
		.grid {
			grid-template-columns: 1fr;
		}
	}
</style>
