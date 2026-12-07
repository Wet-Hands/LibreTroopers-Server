<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/admin/api.ts';
	import { act, ago, copy, shortFingerprint, when } from '#lib/admin/format.ts';
	import { panel } from '#lib/admin/state.svelte.ts';
	import type { AdminPlayer, Invite } from '#lib/admin/types.ts';

	let invites = $state<Invite[] | null>(null);
	let names = $state<Record<string, string>>({});
	let uses = $state(1);
	let hours = $state('168');
	let created = $state<Invite | null>(null);

	async function load() {
		const out = await act(() => get<{ invites: Invite[] }>('/api/v1/admin/invites'));
		if (out.ok) invites = out.value.invites;
		const ps = await act(() => get<{ players: AdminPlayer[] }>('/api/v1/admin/players'));
		if (ps.ok) names = Object.fromEntries(ps.value.players.map((p) => [p.fingerprint, p.name]));
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		const out = await act(
			() => api<Invite>('POST', '/api/v1/admin/invites', { uses, expires_in_hours: Number(hours) }),
			'Invite created'
		);
		if (out.ok) created = out.value;
		await load();
	}

	async function revoke(inv: Invite) {
		if (!confirm(`Revoke ${inv.code}? Nobody else can join with it.`)) return;
		await act(() => api('DELETE', `/api/v1/admin/invites/${encodeURIComponent(inv.code)}`), `${inv.code} revoked`);
		if (created?.code === inv.code) created = null;
		await load();
	}

	function creator(by: string) {
		if (by === 'cli') return 'Command line';
		if (by === 'console') return 'Server console';
		return names[by] || shortFingerprint(by);
	}

	function expired(inv: Invite) {
		return inv.expires_at !== undefined && new Date(inv.expires_at).getTime() < Date.now();
	}

	onMount(load);
</script>

<h1>Invites</h1>

{#if panel.overview && panel.overview.registration !== 'invite'}
	<p class="note">
		Registration is <strong>{panel.overview.registration}</strong>, so players don't need a code to join right now.
		<a href="/admin/settings">Change it in Settings</a>.
	</p>
{/if}

<form class="card create" onsubmit={create}>
	<label class="field">
		<span>Uses</span>
		<input type="number" min="1" max="10000" bind:value={uses} required />
	</label>
	<label class="field">
		<span>Works for</span>
		<select bind:value={hours}>
			<option value="24">1 day</option>
			<option value="168">7 days</option>
			<option value="720">30 days</option>
			<option value="0">Until revoked</option>
		</select>
	</label>
	<button class="primary" type="submit">Create invite</button>
</form>

{#if created}
	<div class="card created">
		<div class="muted">New invite code — give it to the players you're inviting:</div>
		<div class="code mono">{created.code}</div>
		<button class="small" onclick={() => created && copy(created.code, 'Code copied')}>Copy</button>
	</div>
{/if}

<h2>Codes</h2>
{#if invites === null}
	<p class="muted">Loading…</p>
{:else if invites.length === 0}
	<div class="table-wrap empty">No invite codes.</div>
{:else}
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th>Code</th><th>Uses left</th><th>Expires</th><th>Created</th><th>By</th><th></th></tr>
			</thead>
			<tbody>
				{#each invites as inv (inv.code)}
					<tr class:dead={inv.uses_left <= 0 || expired(inv)}>
						<td><button class="link mono" title="Copy" onclick={() => copy(inv.code, 'Code copied')}>{inv.code}</button></td>
						<td>{inv.uses_left}</td>
						<td title={when(inv.expires_at)}>
							{#if !inv.expires_at}Never{:else if expired(inv)}<span class="badge bad">Expired</span>{:else}{ago(inv.expires_at)}{/if}
						</td>
						<td title={when(inv.created_at)}>{ago(inv.created_at)}</td>
						<td>{creator(inv.created_by)}</td>
						<td class="actions"><button class="small danger" onclick={() => revoke(inv)}>Revoke</button></td>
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
		width: 7rem;
	}
	.created {
		margin-top: 1rem;
		border-left: 3px solid var(--good);
	}
	.code {
		font-size: 1.8rem;
		letter-spacing: 0.1em;
		margin: 0.3rem 0 0.5rem;
	}
	tr.dead td {
		opacity: 0.55;
	}
</style>
