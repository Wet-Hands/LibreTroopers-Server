<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, get } from '#lib/api.ts';
	import { act, ago, copy, when } from '#lib/admin/format.ts';
	import { panel } from '#lib/admin/state.svelte.ts';
	import type { AIToken, AITokenCreated } from '#lib/types.ts';

	let tokens = $state<AIToken[] | null>(null);
	let name = $state('');
	let days = $state('30');
	let created = $state<AITokenCreated | null>(null);

	let endpoint = $derived(`${page.url.origin}/mcp`);
	let isConsole = $derived(panel.overview?.me.id === 'console');
	let command = $derived(
		created ? `claude mcp add --transport http libretroopers ${endpoint} --header "Authorization: Bearer ${created.secret}"` : ''
	);

	async function load() {
		const out = await act(() => get<{ tokens: AIToken[] }>('/api/v1/admin/ai-tokens'));
		if (out.ok) tokens = out.value.tokens;
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		const out = await act(
			() => api<AITokenCreated>('POST', '/api/v1/admin/ai-tokens', { name, expires_in_days: Number(days) }),
			'Token created'
		);
		if (out.ok) {
			created = out.value;
			name = '';
		}
		await load();
	}

	async function revoke(t: AIToken) {
		if (!confirm(`Revoke "${t.name}"? Assistants using it lose access at once.`)) return;
		await act(() => api('DELETE', `/api/v1/admin/ai-tokens/${encodeURIComponent(t.id)}`), `"${t.name}" revoked`);
		if (created?.token.id === t.id) created = null;
		await load();
	}

	// Tokens go with their account, so the owner always exists; a GM added
	// by fingerprint has no name until they first log in.
	function owner(t: AIToken) {
		if (t.player_id === panel.overview?.me.id) return 'You';
		return t.player_name || 'Unnamed account';
	}

	function expired(t: AIToken) {
		return t.expires_at !== undefined && new Date(t.expires_at).getTime() < Date.now();
	}

	onMount(load);
</script>

<h1>AI assistants</h1>

<p>
	Connect your own AI assistant, such as Claude, to the galaxy, so you can ask it about the war. It uses your
	assistant's subscription; the server only answers its questions. For now an assistant can only <strong>read</strong>:
	the war map, planet history, news posts and the audit log. It can't change anything.
</p>
<p class="muted">
	The assistant connects to <span class="mono">{endpoint}</span> (Model Context Protocol, Streamable HTTP) with a token
	made here. A token acts for you, with your roles' permissions: the assistant sees what you could see in the admin
	panel. It stops working if your roles stop letting you into the admin panel.
</p>

{#if isConsole}
	<p class="note">
		A token belongs to your own account. Log in as yourself, not as the server console, to make one.
	</p>
{:else}
	<form class="card create" onsubmit={create}>
		<label class="field">
			<span>Name</span>
			<input type="text" maxlength="64" placeholder="Claude on my laptop" bind:value={name} required />
		</label>
		<label class="field">
			<span>Works for</span>
			<select bind:value={days}>
				<option value="7">7 days</option>
				<option value="30">30 days</option>
				<option value="90">90 days</option>
				<option value="365">1 year</option>
				<option value="0">Until revoked</option>
			</select>
		</label>
		<button class="primary" type="submit">Create token</button>
	</form>
{/if}

{#if created}
	<div class="card created">
		<p><strong>Copy the token now.</strong> It won't be shown again.</p>
		<div class="secret mono">{created.secret}</div>
		<button class="small" onclick={() => created && copy(created.secret, 'Token copied')}>Copy token</button>

		<h3>Claude Code</h3>
		<pre class="mono">{command}</pre>
		<button class="small" onclick={() => copy(command, 'Command copied')}>Copy command</button>

		<h3>Other assistants</h3>
		<p class="muted">
			Add a remote MCP server with the address above, and the header
			<span class="mono">Authorization: Bearer &lt;token&gt;</span>. Adding the galaxy as a connector on claude.ai, which
			signs in without a token, isn't supported yet.
		</p>
	</div>
{/if}

<h2>Tokens</h2>
{#if !panel.overview?.permissions?.includes('administrator')}
	<p class="muted">Your tokens. Administrators see everyone's.</p>
{/if}
{#if tokens === null}
	<p class="muted">Loading…</p>
{:else if tokens.length === 0}
	<div class="table-wrap empty">No AI tokens.</div>
{:else}
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th>Name</th><th>Owner</th><th>Access</th><th>Last used</th><th>Expires</th><th>Created</th><th></th></tr>
			</thead>
			<tbody>
				{#each tokens as t (t.id)}
					<tr class:dead={expired(t)}>
						<td>{t.name}</td>
						<td>{owner(t)}</td>
						<td><span class="badge">Read only</span></td>
						<td title={when(t.last_used_at)}>{t.last_used_at ? ago(t.last_used_at) : 'Never'}</td>
						<td title={when(t.expires_at)}>
							{#if !t.expires_at}Never{:else if expired(t)}<span class="badge bad">Expired</span>{:else}{ago(t.expires_at)}{/if}
						</td>
						<td title={when(t.created_at)}>{ago(t.created_at)}</td>
						<td class="actions"><button class="small danger" onclick={() => revoke(t)}>Revoke</button></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<style>
	.note {
		padding: 0.6rem 0.8rem;
		border-left: 3px solid var(--warn);
		background: var(--panel);
		border-radius: 6px;
	}
	.create {
		display: flex;
		align-items: flex-end;
		gap: 1rem;
		flex-wrap: wrap;
	}
	.create .field {
		margin: 0;
	}
	.create input {
		width: 16rem;
	}
	.created {
		margin-top: 1rem;
		border-left: 3px solid var(--good);
	}
	.secret {
		word-break: break-all;
		margin: 0.3rem 0 0.5rem;
	}
	pre {
		white-space: pre-wrap;
		word-break: break-all;
		margin: 0.3rem 0 0.5rem;
	}
	h3 {
		margin: 1rem 0 0.3rem;
		font-size: 1rem;
	}
	tr.dead td {
		opacity: 0.55;
	}
</style>
