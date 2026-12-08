<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { panel } from '#lib/admin/state.svelte.ts';
	import { describeScopes } from '#lib/ai.ts';
	import type { AIArea, AIToken } from '#lib/types.ts';

	let tokens = $state<AIToken[] | null>(null);
	let areas = $state<AIArea[]>([]);

	async function load() {
		const [out, a] = await Promise.all([
			act(() => get<{ tokens: AIToken[] }>('/api/v1/admin/ai-tokens')),
			act(() => get<{ areas: AIArea[] }>('/api/v1/me/ai-areas'))
		]);
		if (out.ok) tokens = out.value.tokens;
		if (a.ok) areas = a.value.areas;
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
	Players connect their own AI assistant to the galaxy from their account, under
	<a href="/account?section=security">Sign-in &amp; security</a>. An assistant acts for the player who connected it, in the areas
	they chose when connecting it, and only while their roles let assistants use those areas: give AI permissions in
	<a href="/admin/roles">Roles</a>. Administrator doesn't include them, and an area also needs the player's own permission for
	it. For now assistants can only <strong>read</strong>.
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
				<tr><th>Name</th><th>Owner</th><th>Connected by</th><th>Allowed</th><th>Last used</th><th>Expires</th><th>Created</th><th></th></tr>
			</thead>
			<tbody>
				{#each tokens as t (t.id)}
					<tr class:dead={expired(t)}>
						<td>{t.name}</td>
						<td>{owner(t)}</td>
						<td>{t.signed_in ? 'Signing in' : 'Token'}</td>
						<td class="small">{describeScopes(areas, t.scopes)}</td>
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
	.small {
		font-size: 0.85rem;
	}
</style>
