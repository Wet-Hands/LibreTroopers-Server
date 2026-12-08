<script lang="ts">
	import Blurred from '#lib/Blurred.svelte';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { fromLocalInput, timeZone } from '#lib/admin/posts.ts';
	import { can, panel, refreshOverview } from '#lib/admin/state.svelte.ts';
	import RoleBadge from '#lib/RoleBadge.svelte';
	import type { AdminPlayer, AdminRole, BanCategory, HeldRole } from '#lib/types.ts';
	
	type Filter = 'all' | 'pending' | 'roles' | 'banned';
	let filter = $state<Filter>((page.url.searchParams.get('status') as Filter) ?? 'all');
	let search = $state('');
	let players = $state<AdminPlayer[] | null>(null);

	let shown = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return (players ?? []).filter((p) => {
			if (filter === 'pending' && p.status !== 'pending') return false;
			if (filter === 'roles' && !p.roles.some(active)) return false;
			if (filter === 'banned' && !p.ban) return false;
			return !q || p.name.toLowerCase().includes(q) || p.id.includes(q) || p.keys.some((k) => k.fingerprint.includes(q)) ||
				p.identities.some((i) => i.display.toLowerCase().includes(q));
		});
	});
	let counts = $derived({
		all: players?.length ?? 0,
		pending: players?.filter((p) => p.status === 'pending').length ?? 0,
		roles: players?.filter((p) => p.roles.some(active)).length ?? 0,
		banned: players?.filter((p) => p.ban).length ?? 0
	});
	let me = $derived(panel.overview?.me.id);
	let allRoles = $state<AdminRole[]>([]);
	
	const active = (r: HeldRole) => !r.expires_at || new Date(r.expires_at).getTime() > Date.now();
	
	async function load() {
		const out = await act(() => get<{ players: AdminPlayer[] }>('/api/v1/admin/players'));
		if (out.ok) players = out.value.players;
		if (can('manage_roles')) {
			const rs = await act(() => get<{ roles: AdminRole[] }>('/api/v1/admin/roles'));
			if (rs.ok) allRoles = rs.value.roles;
		}
		act(refreshOverview);
	}

	function label(p: AdminPlayer) {
		return p.name || 'this player';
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
	// Giving and taking roles.
	let rolesDialog: HTMLDialogElement;
	let rolesTarget = $state<AdminPlayer | null>(null);
	let giveRole = $state('');
	let giveUntil = $state('');
	let givable = $derived(allRoles.filter((r) => r.can_manage && r.builtin !== 'everyone' && !rolesTarget?.roles.some((h) => h.id === r.id && active(h))));
	let giveRoleInfo = $derived(allRoles.find((r) => String(r.id) === giveRole));
	function openRoles(p: AdminPlayer) {
		rolesTarget = p;
		giveRole = '';
		giveUntil = '';
		rolesDialog.showModal();
	}
	async function changeRoles(fn: () => Promise<AdminPlayer>, done: string) {
		const out = await act(fn, done);
		if (out.ok) rolesTarget = out.value;
		await load();
	}
	function give(e: SubmitEvent) {
		e.preventDefault();
		const p = rolesTarget;
		const r = giveRoleInfo;
		if (!p || !r) return;
		const expires_at = fromLocalInput(giveUntil);
		changeRoles(() => api<AdminPlayer>('PUT', path(p, `roles/${r.id}`), { expires_at }), `${label(p)} is now ${r.name}${expires_at ? ` until ${when(expires_at)}` : ''}`);
		giveRole = '';
		giveUntil = '';
	}
	function take(r: HeldRole) {
		const p = rolesTarget;
		if (!p || !confirm(`Take ${r.name} from ${label(p)}?`)) return;
		changeRoles(() => api<AdminPlayer>('DELETE', path(p, `roles/${r.id}`)), `${label(p)} is no longer ${r.name}`);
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

	// Adding a Gamemaster by fingerprint.
	let newGM = $state('');
	let validGM = $derived(/^[0-9a-f]{64}$/.test(newGM.trim().toLowerCase()));
	async function addGM(e: SubmitEvent) {
		e.preventDefault();
		const fp = newGM.trim().toLowerCase();
		if (!confirm("Give this key's owner the Gamemaster role?")) return;
		const out = await act(() => api('POST', '/api/v1/admin/gms', { fingerprint: fp }), 'Gamemaster added');
		if (out.ok) newGM = '';
		await load();
	}

	onMount(load);
</script>

<h1>Players</h1>

<div class="tabs" role="tablist">
	{#each [['all', 'All'], ['pending', 'Waiting for approval'], ['roles', 'With roles'], ['banned', 'Banned']] as [id, text]}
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
				<tr><th>Name</th><th>Signs in with</th><th>Status and roles</th><th>Missions</th><th>Joined</th><th></th></tr>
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
								<Blurred value={k.fingerprint} suffix={k.claimed ? '' : '*'} />
							{/each}
							{#each p.identities as i}
								<span title={i.display}>{i.provider_name}</span>
							{/each}
							{#if p.passkeys}<span>{p.passkeys === 1 ? 'Passkey' : `${p.passkeys} passkeys`}</span>{/if}
							{#if !p.keys.length && !p.identities.length && !p.passkeys}<span class="muted">Nothing</span>{/if}
						</div></td>
						<td>
							<div class="methods">
								{#if p.status === 'pending'}<span class="badge warn">Waiting</span>{/if}
								{#if p.ban}
									<span class="badge bad" title="{p.ban.category}: {p.ban.reason || 'no reason given'}">
										Banned{p.ban.expires_at ? ` until ${when(p.ban.expires_at)}` : ''}
									</span>
								{/if}
								{#each p.roles.filter(active) as r (r.id)}
									<RoleBadge name={r.name} color={r.color} title={r.expires_at ? `Until ${when(r.expires_at)}` : ''} />
								{/each}
								{#if p.status === 'active' && !p.ban && !p.roles.some(active)}<span class="badge good">Active</span>{/if}
							</div>
						</td>
						<td>{p.missions_completed}</td>
						<td title={when(p.created_at)}>{ago(p.created_at)}</td>
						<td class="actions">
							{#if p.status === 'pending' && can('approve_players')}
								<button class="small primary" onclick={() => approve(p)}>Approve</button>
								<button class="small danger" onclick={() => reject(p)}>Reject</button>
							{/if}
							{#if can('manage_roles')}
								<button class="small" onclick={() => openRoles(p)}>Roles</button>
							{/if}
							{#if p.status !== 'pending' && p.id !== me}
								{#if can('manage_accounts')}<button class="small" onclick={() => openKey(p)}>Replace key</button>{/if}
								{#if can('ban_players')}
									{#if p.ban}
										<button class="small" onclick={() => unban(p)}>Unban</button>
									{:else}
										<button class="small danger" onclick={() => openBan(p)}>Ban</button>
									{/if}
								{/if}
								{#if can('manage_accounts')}<button class="small danger" onclick={() => remove(p)}>Delete</button>{/if}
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

{#if can('administrator')}
	<h2>Add a Gamemaster by fingerprint</h2>
	<p class="muted small">For someone who hasn't signed in yet: their launcher shows the fingerprint in Settings. Their account gets the Gamemaster role.</p>
	<form class="toolbar" onsubmit={addGM}>
		<input class="mono fp" placeholder="Fingerprint" bind:value={newGM} aria-label="Fingerprint" />
		<button type="submit" disabled={!validGM}>Add Gamemaster</button>
	</form>
{/if}

<dialog bind:this={rolesDialog}>
	{#if rolesTarget}
		<h2>{label(rolesTarget)}'s roles</h2>
		{#if rolesTarget.roles.length === 0}
			<p class="muted">No roles yet: they have what Everyone has.</p>
		{:else}
			<ul class="held">
				{#each rolesTarget.roles as r (r.id)}
					<li>
						<RoleBadge name={r.name} color={r.color} ended={!active(r)} />
						<span class="muted small">
							{#if !r.expires_at}No end date{:else if active(r)}Until {when(r.expires_at)}{:else}Ended {when(r.expires_at)}{/if}
							{#if !r.public}· hidden{/if}
						</span>
						{#if allRoles.find((x) => x.id === r.id)?.can_manage}
							<button class="small link" onclick={() => take(r)}>Take away</button>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{#if givable.length}
			<form class="give" onsubmit={give}>
				<label class="field">
					<span>Give a role</span>
					<select bind:value={giveRole} required>
						<option value="" disabled>Choose…</option>
						{#each givable as r (r.id)}<option value={String(r.id)}>{r.name}</option>{/each}
					</select>
				</label>
				<label class="field">
					<span>Until (optional)</span>
					<input type="datetime-local" bind:value={giveUntil} disabled={giveRoleInfo?.permissions.includes('administrator')} />
					<small>{giveRoleInfo?.permissions.includes('administrator') ? 'Roles with Administrator have no end date.' : `For a term of office. Your time zone: ${timeZone}.`}</small>
				</label>
				<button type="submit" class="primary" disabled={!giveRole}>Give</button>
			</form>
		{/if}
		<div class="buttons">
			<button type="button" onclick={() => rolesDialog.close()}>Done</button>
		</div>
	{/if}
</dialog>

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
	.held {
		list-style: none;
		padding: 0;
		margin: 0 0 1rem;
		min-width: 26rem;
	}
	.held li {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.35rem 0;
		border-bottom: 1px solid var(--line);
	}
	.held .link {
		margin-left: auto;
	}
	.give {
		display: flex;
		gap: 0.8rem;
		align-items: flex-start;
		flex-wrap: wrap;
	}
	.give .field {
		margin: 0;
	}
	.give button {
		margin-top: 1.4rem;
	}
</style>
