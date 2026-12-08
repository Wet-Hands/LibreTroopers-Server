<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { panel } from '#lib/admin/state.svelte.ts';
	import type { AIToken } from '#lib/types.ts';

	let tokens = $state<AIToken[] | null>(null);

	async function load() {
		const out = await act(() => get<{ tokens: AIToken[] }>('/api/v1/admin/ai-tokens'));
		if (out.ok) tokens = out.value.tokens;
	}

	async function revoke(t: AIToken) {
		if (!confirm(`Revoke "${t.name}" of ${owner(t)}? Their assistant loses access at once.`)) return;
		await act(() => api('DELETE', `/api/v1/admin/ai-tokens/${encodeURIComponent(t.id)}`), `"${t.name}" revoked`);
		await load();
	}

	// Tokens go with their account, so the owner always exists; an
	// account made by fingerprint has no name until it first signs in.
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
	Players connect their own AI assistant, such as Claude, to the galaxy from their account, under
	<a href="/account?section=security">Sign-in &amp; security</a>. An assistant acts for the player who connected it, with that
	player's permissions, and for now can only <strong>read</strong>: the war map, planet history, and what the player's roles
	let them see in this panel, such as news drafts or the audit log. It can't change anything.
</p>
<p class="muted">
	Here you see everyone's tokens and the assistants they signed in through, and can revoke any, such as one that leaked.
	Revoking is in the audit log.
</p>

{#if tokens === null}
	<p class="muted">Loading…</p>
{:else if tokens.length === 0}
	<div class="table-wrap empty">No one has connected an AI assistant.</div>
{:else}
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th>Name</th><th>Owner</th><th>Connected by</th><th>Last used</th><th>Expires</th><th>Created</th><th></th></tr>
			</thead>
			<tbody>
				{#each tokens as t (t.id)}
					<tr class:dead={expired(t)}>
						<td>{t.name}</td>
						<td>{owner(t)}</td>
						<td>{t.signed_in ? 'Signing in' : 'Token'} <span class="badge">Read only</span></td>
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
	tr.dead td {
		opacity: 0.55;
	}
</style>
