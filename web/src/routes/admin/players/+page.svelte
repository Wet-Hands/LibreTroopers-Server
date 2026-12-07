<script lang="ts">
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, copy, shortFingerprint, when } from '#lib/admin/format.ts';
	import { panel, refreshOverview } from '#lib/admin/state.svelte.ts';
	import type { AdminPlayer, BanCategory } from '#lib/types.ts';

	type Filter = 'all' | 'pending' | 'gms' | 'banned';
	let filter = $state<Filter>((page.url.searchParams.get('status') as Filter) ?? 'all');
	let search = $state('');
	let players = $state<AdminPlayer[] | null>(null);

	let shown = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return (players ?? []).filter((p) => {
			if (filter === 'pending' && p.status !== 'pending') return false;
			if (filter === 'gms' && p.role !== 'gm') return false;
			if (filter === 'banned' && !p.ban) return false;
			return !q || p.name.toLowerCase().includes(q) || p.id.includes(q) || p.keys.some((k) => k.fingerprint.includes(q)) ||
				p.identities.some((i) => i.display.toLowerCase().includes(q));
		});
	});
	let counts = $derived({
		all: players?.length ?? 0,
		pending: players?.filter((p) => p.status === 'pending').length ?? 0,
		gms: players?.filter((p) => p.role === 'gm').length ?? 0,
		banned: players?.filter((p) => p.ban).length ?? 0
	});
	let me = $derived(panel.overview?.me.id);

	async function load() {
		const out = await act(() => get<{ players: AdminPlayer[] }>('/api/v1/admin/players'));
		if (out.ok) players = out.value.players;
		act(refreshOverview);
	}

	function label(p: AdminPlayer) {
		return p.name || shortFingerprint(p.keys[0]?.fingerprint ?? p.id);
	}

	async function run(fn: () => Promise<unknown>, done: string) {
		await act(fn, done);
		await load();
	}

	const path = (p: AdminPlayer, action = '') => `/api/v1/admin/players/${encodeURIComponent(p.id)}${action ? '/' + action : ''}`;

	function approve(p: AdminPlayer) {
		run(() => api('POST', path(p, 'approve')), `${label(p)} approved`);
	}
	function reject(p: AdminPlayer) {
		if (!confirm(`Reject ${label(p)}?`)) return;
		run(() => api('POST', path(p, 'reject')), `${label(p)} rejected`);
	}
	function setRole(p: AdminPlayer, role: 'gm' | 'player') {
		const q = role === 'gm' ? `Make ${label(p)} a GM?` : `Remove ${label(p)}'s GM role?`;
		if (!confirm(q)) return;
		run(() => api('PUT', path(p, 'role'), { role }), role === 'gm' ? `${label(p)} is now a GM` : `${label(p)} is no longer a GM`);
	}
	function unban(p: AdminPlayer) {
		if (!confirm(`Lift ${label(p)}'s ban?`)) return;
		run(() => api('DELETE', path(p, 'ban')), `${label(p)} unbanned`);
	}
	function remove(p: AdminPlayer) {
		if (!confirm(`Delete ${label(p)}'s account and all their progress? This can't be undone. Bans on the account stay.`)) return;
		run(() => api('DELETE', path(p)), `${label(p)}'s account deleted`);
	}

	// Replacing a lost key.
	let keyDialog: HTMLDialogElement;
	let keyTarget = $state<AdminPlayer | null>(null);
	let newKey = $state('');
	let validKey = $derived(/^[0-9a-f]{64}$/.test(newKey.trim().toLowerCase()));
	function openKey(p: AdminPlayer) {
		keyTarget = p;
		newKey = '';
		keyDialog.showModal();
	}
	async function submitKey(e: SubmitEvent) {
		e.preventDefault();
		const p = keyTarget;
		if (!p) return;
		keyDialog.close();
		await run(() => api('PUT', path(p, 'key'), { fingerprint: newKey.trim().toLowerCase() }), `${label(p)} can log in with the new key`);
	}

	// Banning.
	let banDialog: HTMLDialogElement;
	let banTarget = $state<AdminPlayer | null>(null);
	let ban = $state({ category: 'cheating' as BanCategory, reason: '', days: '7' });
	function openBan(p: AdminPlayer) {
		banTarget = p;
		ban = { category: p.ban?.category ?? 'cheating', reason: p.ban?.reason ?? '', days: '7' };
		banDialog.showModal();
	}
	async function submitBan(e: SubmitEvent) {
		e.preventDefault();
		const p = banTarget;
		if (!p) return;
		const body: { category: BanCategory; reason: string; expires_at?: string } = { category: ban.category, reason: ban.reason.trim() };
		if (ban.days !== 'never') body.expires_at = new Date(Date.now() + Number(ban.days) * 86400000).toISOString();
		banDialog.close();
		await run(() => api('PUT', path(p, 'ban'), body), `${label(p)} banned`);
	}

	// Adding a GM by fingerprint.
	let newGM = $state('');
	let validGM = $derived(/^[0-9a-f]{64}$/.test(newGM.trim().toLowerCase()));
	async function addGM(e: SubmitEvent) {
		e.preventDefault();
		const fp = newGM.trim().toLowerCase();
		if (!confirm("Make this key's owner a GM?")) return;
		const out = await act(() => api('POST', '/api/v1/admin/gms', { fingerprint: fp }), 'GM added');
		if (out.ok) newGM = '';
		await load();
	}

	onMount(load);
</script>

<h1>Players</h1>

<div class="tabs" role="tablist">
	{#each [['all', 'All'], ['pending', 'Waiting for approval'], ['gms', 'GMs'], ['banned', 'Banned']] as [id, text]}
		<button role="tab" aria-selected={filter === id} class:active={filter === id} onclick={() => (filter = id as Filter)}>
			{text}
			{#if players}<span class="badge" class:warn={id === 'pending' && counts.pending > 0}>{counts[id as Filter]}</span>{/if}
		</button>
	{/each}
</div>

<div class="toolbar">
	<input type="search" placeholder="Search by name, ID or fingerprint" bind:value={search} aria-label="Search players" />
</div>

{#if players === null}
	<p class="muted">Loading…</p>
{:else if shown.length === 0}
	<div class="table-wrap empty">
		{filter === 'pending' ? 'Nobody is waiting for approval.' : 'No players match.'}
	</div>
{:else}
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th>Name</th><th>Signs in with</th><th>Status</th><th>Missions</th><th>Joined</th><th></th></tr>
			</thead>
			<tbody>
				{#each shown as p (p.id)}
					<tr>
						<td>
							{#if p.logged_in}{p.name}{:else}<span class="muted">Not logged in yet</span>{/if}
							{#if p.id === me}<span class="muted">(you)</span>{/if}
						</td>
						<td><div class="methods">
							{#each p.keys as k (k.fingerprint)}
								<button
									class="link mono"
									title="Copy {k.fingerprint}{k.claimed ? '' : ' (not used yet)'}"
									onclick={() => copy(k.fingerprint, 'Fingerprint copied')}
								>
									{shortFingerprint(k.fingerprint)}{k.claimed ? '' : '*'}
								</button>
							{/each}
							{#each p.identities as i}
								<span title={i.display}>{i.provider_name}</span>
							{/each}
							{#if p.passkeys}<span>{p.passkeys === 1 ? 'Passkey' : `${p.passkeys} passkeys`}</span>{/if}
							{#if !p.keys.length && !p.identities.length && !p.passkeys}<span class="muted">Nothing</span>{/if}
						</div></td>
						<td>
							{#if p.status === 'pending'}<span class="badge warn">Waiting</span>{/if}
							{#if p.role === 'gm'}<span class="badge accent">GM</span>{/if}
							{#if p.ban}
								<span class="badge bad" title="{p.ban.category}: {p.ban.reason || 'no reason given'}">
									Banned{p.ban.expires_at ? ` until ${when(p.ban.expires_at)}` : ''}
								</span>
							{/if}
							{#if p.status === 'active' && p.role !== 'gm' && !p.ban}<span class="badge good">Active</span>{/if}
						</td>
						<td>{p.missions_completed}</td>
						<td title={when(p.created_at)}>{ago(p.created_at)}</td>
						<td class="actions">
							{#if p.status === 'pending'}
								<button class="small primary" onclick={() => approve(p)}>Approve</button>
								<button class="small danger" onclick={() => reject(p)}>Reject</button>
							{:else if p.id !== me}
								{#if p.role === 'gm'}
									<button class="small" onclick={() => setRole(p, 'player')}>Remove GM</button>
								{:else}
									<button class="small" onclick={() => setRole(p, 'gm')}>Make GM</button>
								{/if}
								<button class="small" onclick={() => openKey(p)}>Replace key</button>
								{#if p.ban}
									<button class="small" onclick={() => unban(p)}>Unban</button>
								{:else if p.role !== 'gm'}
									<button class="small danger" onclick={() => openBan(p)}>Ban</button>
								{/if}
								<button class="small danger" onclick={() => remove(p)}>Delete</button>
							{/if}
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

{#if shown.some((p) => p.keys.some((k) => !k.claimed))}
	<p class="muted small">* A key added by fingerprint that hasn't signed in yet.</p>
{/if}

<h2>Add a GM by fingerprint</h2>
<form class="toolbar" onsubmit={addGM}>
	<input class="mono fp" placeholder="Fingerprint" bind:value={newGM} aria-label="Fingerprint" />
	<button type="submit" disabled={!validGM}>Make GM</button>
</form>

<dialog bind:this={keyDialog}>
	<form onsubmit={submitKey}>
		<h2>Replace {keyTarget ? label(keyTarget) : ''}'s key</h2>
		<p class="muted">For a player who lost their key. Their keys are removed and the new one signs in to this account from its first use. Their sessions end; passkeys and linked accounts stay.</p>
		<label class="field">
			<span>New key's fingerprint</span>
			<input class="mono" bind:value={newKey} placeholder="64 characters, from the player's launcher" autocomplete="off" />
		</label>
		<div class="buttons">
			<button type="button" onclick={() => keyDialog.close()}>Cancel</button>
			<button type="submit" class="primary" disabled={!validKey}>Replace key</button>
		</div>
	</form>
</dialog>

<dialog bind:this={banDialog}>
	<form onsubmit={submitBan}>
		<h2>Ban {banTarget ? label(banTarget) : ''}</h2>
		<label class="field">
			<span>Reason</span>
			<select bind:value={ban.category}>
				<option value="cheating">Cheating</option>
				<option value="harassment">Harassment</option>
				<option value="griefing">Griefing</option>
				<option value="other">Other</option>
			</select>
		</label>
		<label class="field">
			<span>Notes</span>
			<textarea rows="3" maxlength="1000" bind:value={ban.reason}></textarea>
		</label>
		<label class="field">
			<span>How long</span>
			<select bind:value={ban.days}>
				<option value="1">1 day</option>
				<option value="7">7 days</option>
				<option value="30">30 days</option>
				<option value="365">1 year</option>
				<option value="never">Permanently</option>
			</select>
		</label>
		<div class="buttons">
			<button type="button" onclick={() => banDialog.close()}>Cancel</button>
			<button type="submit" class="danger solid">Ban</button>
		</div>
	</form>
</dialog>

<style>
	input[type='search'] {
		width: min(24rem, 100%);
	}
	.fp {
		width: min(36rem, 100%);
	}
	.tabs .badge {
		margin-left: 0.3rem;
	}
	.methods {
		display: flex;
		flex-wrap: wrap;
		gap: 0.2rem 0.6rem;
		max-width: 18rem;
	}
	.small {
		font-size: 0.85rem;
	}
	dialog p {
		max-width: 30rem;
	}
</style>
