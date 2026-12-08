<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError, errorMessage, get } from '#lib/api.ts';
	import { act, ago, copy, when } from '#lib/admin/format.ts';
	import { notify } from '#lib/admin/state.svelte.ts';
	import Toasts from '#lib/admin/Toasts.svelte';
	import ClanLogo from '#lib/ClanLogo.svelte';
	import RoleBadge from '#lib/RoleBadge.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { site } from '#lib/site.svelte.ts';
	import type { ClanDetail, ClanInvite, ClanJoinResult, ClanMember, ClanPermission, ClanRank, ClanRequest, JoinMode } from '#lib/types.ts';

	let clan = $state<ClanDetail | null>(null);
	let loadError = $state('');
	let busy = $state(false);
	let tab = $state<'members' | 'requests' | 'invites' | 'ranks' | 'settings'>('members');
	let requests = $state<ClanRequest[]>([]);
	let invites = $state<ClanInvite[]>([]);

	const modes: Record<JoinMode, string> = { open: 'Open to all', request: 'Asks to join', invite: 'Invite only' };

	async function load() {
		const id = page.params.id;
		try {
			clan = await get<ClanDetail>(`/api/v1/clans/${encodeURIComponent(id ?? '')}`);
			loadError = '';
		} catch (err) {
			loadError = err instanceof ApiError && (err.status === 404 || err.status === 400) ? "This clan doesn't exist, or was disbanded." : errorMessage(err);
		}
	}

	$effect(() => {
		void page.params.id;
		void session.token;
		load();
	});

	let v = $derived(clan?.viewer);
	let myRank = $derived(clan?.ranks.find((r) => r.id === v?.rank_id));
	let canDo = (p: ClanPermission) => !!v?.permissions.includes(p);
	let rankOf = (m: ClanMember) => clan?.ranks.find((r) => r.id === m.rank_id);
	// Whether the viewer outranks a member, for acting on them.
	let above = (m: ClanMember) => !!myRank && (rankOf(m)?.position ?? 0) < myRank.position;
	let leaderRank = $derived(clan?.ranks.find((r) => r.kind === 'leader'));
	let manages = $derived(!!v && (canDo('recruit') || canDo('manage_ranks') || canDo('edit_clan') || v.moderator));

	// Answers with the clan as it is after a change.
	async function change(fn: () => Promise<ClanDetail | void>, done: string) {
		busy = true;
		const out = await act(fn, done);
		busy = false;
		if (out.ok && out.value) clan = out.value;
		else if (out.ok) await load();
		return out.ok;
	}

	// --- Joining and leaving -------------------------------------------------------

	let message = $state('');
	async function join() {
		busy = true;
		const out = await act(() => api<ClanJoinResult>('POST', `/api/v1/clans/${clan!.id}/join`, { message: message.trim() || undefined }));
		busy = false;
		if (!out.ok) return;
		const c = out.value.clan;
		clan = c;
		notify(out.value.joined ? `You joined ${c.name}` : `You asked to join ${c.name}. A recruiter decides.`);
	}
	const withdraw = () => change(() => api('DELETE', `/api/v1/clans/${clan!.id}/join`), 'Request withdrawn');
	async function leave() {
		const last = clan!.members.length === 1;
		if (!confirm(last ? `You're the last member: leaving disbands ${clan!.name}. Leave?` : `Leave ${clan!.name}?`)) return;
		if (await change(() => api('POST', '/api/v1/me/clan/leave'), last ? `${clan!.name} is disbanded` : `You left ${clan!.name}`)) {
			if (last) await goto('/clans');
		}
	}

	// --- Members -------------------------------------------------------------------

	const setRank = (m: ClanMember, rankId: number) =>
		change(() => api<ClanDetail>('PUT', `/api/v1/clans/${clan!.id}/members/${m.id}/rank`, { rank_id: rankId }), `${m.name}'s rank changed`);
	function removeMember(m: ClanMember) {
		if (!confirm(`Remove ${m.name} from the clan?`)) return;
		change(() => api<ClanDetail>('DELETE', `/api/v1/clans/${clan!.id}/members/${m.id}`), `${m.name} was removed`);
	}
	function handOver(m: ClanMember) {
		if (!confirm(`Make ${m.name} the leader of ${clan!.name}? You take their rank.`)) return;
		change(() => api<ClanDetail>('POST', `/api/v1/clans/${clan!.id}/leader`, { member_id: m.id }), `${m.name} now leads the clan`);
	}

	// --- Requests and invite codes -------------------------------------------------------

	async function loadRequests() {
		const out = await act(() => get<{ requests: ClanRequest[] }>(`/api/v1/clans/${clan!.id}/requests`));
		if (out.ok) requests = out.value.requests;
	}
	async function loadInvites() {
		const out = await act(() => get<{ invites: ClanInvite[] }>(`/api/v1/clans/${clan!.id}/invites`));
		if (out.ok) invites = out.value.invites;
	}
	async function accept(r: ClanRequest) {
		if (await change(() => api<ClanDetail>('POST', `/api/v1/clans/${clan!.id}/requests/${r.id}/accept`), `${r.name} joined`)) await loadRequests();
	}
	async function decline(r: ClanRequest) {
		if (await change(() => api('DELETE', `/api/v1/clans/${clan!.id}/requests/${r.id}`), `${r.name}'s request turned down`)) await loadRequests();
	}
	let inviteUses = $state(1);
	let inviteHours = $state('168');
	async function createInvite(e: SubmitEvent) {
		e.preventDefault();
		const out = await act(() => api<ClanInvite>('POST', `/api/v1/clans/${clan!.id}/invites`, { uses: inviteUses, expires_in_hours: Number(inviteHours) }), 'Invite code made');
		if (out.ok) await loadInvites();
	}
	async function revoke(i: ClanInvite) {
		const out = await act(() => api('DELETE', `/api/v1/clans/${clan!.id}/invites/${encodeURIComponent(i.code)}`), `${i.code} revoked`);
		if (out.ok) await loadInvites();
	}

	$effect(() => {
		if (!clan) return;
		if (tab === 'requests') loadRequests();
		if (tab === 'invites') loadInvites();
	});

	// --- Ranks -----------------------------------------------------------------------

	// The rank forms, filled from the clan as it loads (not while drawing).
	let editing = $state<Record<number, { name: string; color: string; permissions: ClanPermission[] }>>({});
	$effect(() => {
		for (const r of clan?.ranks ?? []) {
			if (!editing[r.id]) editing[r.id] = { name: r.name, color: r.color, permissions: [...r.permissions] };
		}
	});
	let canEditRank = (r: ClanRank) => canDo('manage_ranks') && (!!v?.leader || r.position < (myRank?.position ?? 0));
	let permLocked = (r: ClanRank, p: ClanPermission) => r.kind === 'leader' || (!v?.leader && !canDo(p));
	async function saveRank(r: ClanRank) {
		const d = editing[r.id];
		if (!d) return;
		if (await change(() => api<ClanDetail>('PUT', `/api/v1/clans/${clan!.id}/ranks/${r.id}`, d), `${d.name} saved`)) delete editing[r.id];
	}
	function deleteRank(r: ClanRank) {
		if (!confirm(`Delete the ${r.name} rank? Its members become ${clan!.ranks.find((x) => x.kind === 'member')?.name ?? 'members'}.`)) return;
		change(() => api<ClanDetail>('DELETE', `/api/v1/clans/${clan!.id}/ranks/${r.id}`), `${r.name} deleted`);
	}
	let newRank = $state('');
	async function createRank(e: SubmitEvent) {
		e.preventDefault();
		if (await change(() => api<ClanDetail>('POST', `/api/v1/clans/${clan!.id}/ranks`, { name: newRank.trim(), permissions: [] }), `${newRank.trim()} added`)) newRank = '';
	}
	function moveRank(r: ClanRank, by: -1 | 1) {
		const middle = clan!.ranks.filter((x) => x.kind === '');
		const i = middle.findIndex((x) => x.id === r.id);
		const j = i + by;
		if (j < 0 || j >= middle.length) return;
		[middle[i], middle[j]] = [middle[j], middle[i]];
		change(() => api<ClanDetail>('PUT', `/api/v1/clans/${clan!.id}/ranks/order`, { ids: middle.map((x) => x.id) }), 'Ranks reordered');
	}
	let canMoveRank = (r: ClanRank, by: -1 | 1) => {
		const middle = clan!.ranks.filter((x) => x.kind === '');
		const other = middle[middle.findIndex((x) => x.id === r.id) + by];
		return r.kind === '' && !!other && canEditRank(r) && canEditRank(other);
	};

	// --- The clan's details ---------------------------------------------------------------

	let details = $state<{ name: string; tag: string; description: string; join_mode: JoinMode } | null>(null);
	$effect(() => {
		if (tab === 'settings' && clan && !details) details = { name: clan.name, tag: clan.tag, description: clan.description, join_mode: clan.join_mode };
	});
	async function saveDetails(e: SubmitEvent) {
		e.preventDefault();
		if (await change(() => api<ClanDetail>('PUT', `/api/v1/clans/${clan!.id}`, details), 'Clan saved')) details = null;
	}
	let logoInput = $state<HTMLInputElement>();
	async function uploadLogo() {
		const file = logoInput?.files?.[0];
		if (!file) return;
		if (file.size > 256 * 1024) {
			act(() => Promise.reject(new Error('A logo can be at most 256 KiB.')));
			return;
		}
		await change(() => api<ClanDetail>('PUT', `/api/v1/clans/${clan!.id}/logo`, file), 'Logo updated');
		if (logoInput) logoInput.value = '';
	}
	const removeLogo = () => change(() => api<ClanDetail>('DELETE', `/api/v1/clans/${clan!.id}/logo`), 'Logo removed');
	async function disband() {
		if (prompt(`This deletes ${clan!.name} for every member. Type the clan's tag, ${clan!.tag}, to confirm.`)?.trim().toUpperCase() !== clan!.tag) return;
		if (await change(() => api('DELETE', `/api/v1/clans/${clan!.id}`), `${clan!.name} is disbanded`)) await goto('/clans');
	}
</script>

<svelte:head>
	<title>{clan ? `[${clan.tag}] ${clan.name}` : (site.value?.nav.clans ?? 'Clans')} · {site.value?.title ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app clan-page">
	<p><a href="/clans">← {site.value?.nav.clans ?? 'Clans'}</a></p>
	{#if loadError}
		<div class="card">{loadError}</div>
	{:else if !clan}
		<p class="muted">Loading…</p>
	{:else}
		<header>
			<ClanLogo url={clan.logo_url} tag={clan.tag} size={5} />
			<div class="head">
				<h1><span class="tag">[{clan.tag}]</span> {clan.name}</h1>
				<p class="muted">
					{clan.faction_name} · {clan.members.length} / {clan.max_members} members · {modes[clan.join_mode]} · founded {when(clan.created_at)}
				</p>
			</div>
			<div class="join">
				{#if !session.token}
					<a href="/login?next=/clans/{clan.id}">Sign in to join</a>
				{:else if v?.member_id}
					<button onclick={leave} disabled={busy || (v.leader && clan.members.length > 1)} title={v.leader && clan.members.length > 1 ? 'Hand the clan to another member first' : ''}>
						{v.leader && clan.members.length === 1 ? 'Leave and disband' : 'Leave clan'}
					</button>
				{:else if v?.in_clan}
					<span class="muted small">You're in another clan.</span>
				{:else if v?.requested}
					<span class="muted small">You asked to join.</span>
					<button class="small" onclick={withdraw} disabled={busy}>Withdraw</button>
				{:else if clan.join_mode === 'open'}
					<button class="primary" onclick={join} disabled={busy || clan.members.length >= clan.max_members}>Join</button>
				{:else if clan.join_mode === 'request'}
					<textarea bind:value={message} rows="2" maxlength="300" placeholder="A message for the clan (optional)"></textarea>
					<button class="primary" onclick={join} disabled={busy}>Ask to join</button>
				{:else}
					<span class="muted small">Joins by <a href="/clans">invite code</a> only.</span>
				{/if}
			</div>
		</header>

		{#if clan.description}<p class="description">{clan.description}</p>{/if}

		{#if manages}
			<div class="tabs" role="tablist">
				<button role="tab" class:active={tab === 'members'} aria-selected={tab === 'members'} onclick={() => (tab = 'members')}>Members</button>
				{#if canDo('recruit')}
					<button role="tab" class:active={tab === 'requests'} aria-selected={tab === 'requests'} onclick={() => (tab = 'requests')}>Requests</button>
					<button role="tab" class:active={tab === 'invites'} aria-selected={tab === 'invites'} onclick={() => (tab = 'invites')}>Invite codes</button>
				{/if}
				{#if canDo('manage_ranks')}
					<button role="tab" class:active={tab === 'ranks'} aria-selected={tab === 'ranks'} onclick={() => (tab = 'ranks')}>Ranks</button>
				{/if}
				{#if canDo('edit_clan') || v?.moderator}
					<button role="tab" class:active={tab === 'settings'} aria-selected={tab === 'settings'} onclick={() => (tab = 'settings')}>Clan</button>
				{/if}
			</div>
		{/if}

		{#if tab === 'members'}
			<div class="table-wrap">
				<table>
					<thead><tr><th>Member</th><th>Rank</th><th>Joined</th>{#if manages || v?.leader}<th></th>{/if}</tr></thead>
					<tbody>
						{#each [...clan.members].sort((a, b) => (rankOf(b)?.position ?? 0) - (rankOf(a)?.position ?? 0)) as m (m.id)}
							{@const r = rankOf(m)}
							<tr>
								<td>
									<span class="member">
										{m.name}
										{#if m.id === v?.member_id}<span class="muted">(you)</span>{/if}
										{#each m.roles as role (role.id)}<RoleBadge name={role.name} color={role.color} />{/each}
									</span>
								</td>
								<td>
									{#if canDo('manage_ranks') && above(m) && r?.kind !== 'leader'}
										<select value={String(m.rank_id)} onchange={(e) => setRank(m, Number(e.currentTarget.value))} disabled={busy} aria-label="{m.name}'s rank">
											{#each clan.ranks.filter((x) => x.kind !== 'leader' && x.position < (myRank?.position ?? 0)) as x (x.id)}
												<option value={String(x.id)}>{x.name}</option>
											{/each}
										</select>
									{:else if r}
										<RoleBadge name={r.name} color={r.color} />
									{/if}
								</td>
								<td title={when(m.joined_at)}>{ago(m.joined_at)}</td>
								{#if manages || v?.leader}
									<td class="actions">
										{#if v?.leader && m.id !== v.member_id}
											<button class="small" onclick={() => handOver(m)} disabled={busy}>Make leader</button>
										{/if}
										{#if m.id !== v?.member_id && ((canDo('remove_members') && above(m)) || v?.moderator)}
											<button class="small danger" onclick={() => removeMember(m)} disabled={busy}>Remove</button>
										{/if}
									</td>
								{/if}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{:else if tab === 'requests'}
			{#if requests.length === 0}
				<div class="table-wrap empty">Nobody is asking to join.</div>
			{:else}
				<div class="table-wrap">
					<table>
						<thead><tr><th>Player</th><th>Message</th><th>Asked</th><th></th></tr></thead>
						<tbody>
							{#each requests as r (r.id)}
								<tr>
									<td>{r.name}</td>
									<td>{r.message || '—'}</td>
									<td title={when(r.created_at)}>{ago(r.created_at)}</td>
									<td class="actions">
										<button class="small primary" onclick={() => accept(r)} disabled={busy}>Accept</button>
										<button class="small" onclick={() => decline(r)} disabled={busy}>Turn down</button>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		{:else if tab === 'invites'}
			<form class="card inline" onsubmit={createInvite}>
				<label class="field"><span>Uses</span><input type="number" min="1" max="500" bind:value={inviteUses} /></label>
				<label class="field">
					<span>Works for</span>
					<select bind:value={inviteHours}>
						<option value="24">1 day</option>
						<option value="168">7 days</option>
						<option value="720">30 days</option>
					</select>
				</label>
				<button type="submit" class="primary">Make a code</button>
			</form>
			{#if invites.length}
				<div class="table-wrap">
					<table>
						<thead><tr><th>Code</th><th>Uses left</th><th>Expires</th><th>Made by</th><th></th></tr></thead>
						<tbody>
							{#each invites as i (i.code)}
								<tr>
									<td><button class="link mono" title="Copy" onclick={() => copy(i.code, 'Code copied')}>{i.code}</button></td>
									<td>{i.uses_left}</td>
									<td title={when(i.expires_at)}>{ago(i.expires_at)}</td>
									<td>{i.created_by_name || '—'}</td>
									<td class="actions"><button class="small danger" onclick={() => revoke(i)}>Revoke</button></td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p class="muted">No invite codes. Players with one can join whatever the clan's join mode.</p>
			{/if}
		{:else if tab === 'ranks'}
			<p class="muted">Members with a rank's permissions act on members ranked below them, and change only ranks below their own.</p>
			{#each clan.ranks.filter((x) => editing[x.id]) as r (r.id)}
				{@const d = editing[r.id]}
				{@const editable = canEditRank(r)}
				<form class="card rank" onsubmit={(e) => (e.preventDefault(), saveRank(r))}>
					<div class="rank-head">
						<input class="rank-name" bind:value={d.name} maxlength="24" disabled={!editable} aria-label="Rank name" />
						<input type="color" value={d.color || '#8b96a8'} oninput={(e) => (d.color = e.currentTarget.value)} disabled={!editable} aria-label="Rank color" />
						{#if r.kind === 'leader'}<span class="badge">Leader: can do everything</span>{/if}
						{#if r.kind === 'member'}<span class="badge">New members start here</span>{/if}
						<span class="spacer"></span>
						{#if r.kind === ''}
							<button type="button" class="small" disabled={busy || !canMoveRank(r, -1)} onclick={() => moveRank(r, -1)} aria-label="Move up">↑</button>
							<button type="button" class="small" disabled={busy || !canMoveRank(r, 1)} onclick={() => moveRank(r, 1)} aria-label="Move down">↓</button>
						{/if}
					</div>
					{#if r.kind !== 'leader'}
						<div class="perms">
							{#each clan.rank_permissions as p (p.id)}
								<label title={p.help}>
									<input
										type="checkbox"
										checked={d.permissions.includes(p.id)}
										disabled={!editable || permLocked(r, p.id)}
										onchange={(e) => (d.permissions = e.currentTarget.checked ? [...d.permissions, p.id] : d.permissions.filter((x) => x !== p.id))}
									/>
									{p.label}
								</label>
							{/each}
						</div>
					{/if}
					{#if editable}
						<div class="rank-actions">
							<button type="submit" class="small primary" disabled={busy}>Save</button>
							{#if r.kind === ''}<button type="button" class="small danger" onclick={() => deleteRank(r)} disabled={busy}>Delete</button>{/if}
						</div>
					{/if}
				</form>
			{/each}
			<form class="inline" onsubmit={createRank}>
				<input bind:value={newRank} maxlength="24" placeholder="New rank's name" aria-label="New rank's name" />
				<button type="submit" disabled={busy || !newRank.trim()}>Add a rank</button>
			</form>
		{:else if tab === 'settings' && details}
			{#if canDo('edit_clan') || v?.moderator}
				<form class="card" onsubmit={saveDetails}>
					{#if v?.moderator && !canDo('edit_clan')}<p class="note small">You're changing this clan as a moderator. It goes in the audit log.</p>{/if}
					<label class="field"><span>Name</span><input bind:value={details.name} minlength="3" maxlength="32" required /></label>
					<label class="field"><span>Tag</span><input class="tag" bind:value={details.tag} maxlength="5" required /></label>
					<label class="field"><span>Description</span><textarea bind:value={details.description} rows="4" maxlength="1000"></textarea></label>
					<label class="field">
						<span>Who can join</span>
						<select bind:value={details.join_mode}>
							<option value="open">Anyone, at once</option>
							<option value="request">Players who ask, once accepted</option>
							<option value="invite">Only players with an invite code</option>
						</select>
					</label>
					<button type="submit" class="primary" disabled={busy}>Save</button>
				</form>
				<div class="card logo">
					<h3>Logo</h3>
					<ClanLogo url={clan.logo_url} tag={clan.tag} size={4} />
					{#if canDo('edit_clan')}
						<p class="muted small">A square PNG, JPEG or WebP image, up to 256 KiB and 1024 pixels.</p>
						<input type="file" accept="image/png,image/jpeg,image/webp" bind:this={logoInput} onchange={uploadLogo} disabled={busy} />
					{/if}
					{#if clan.logo_url}<button class="small danger" onclick={removeLogo} disabled={busy}>Remove the logo</button>{/if}
				</div>
			{/if}
			{#if v?.leader || v?.moderator}
				<div class="card danger-zone">
					<h3>Disband the clan</h3>
					<p class="muted small">Every member leaves and the clan is deleted. This can't be undone.</p>
					<button class="danger solid" onclick={disband} disabled={busy}>Disband {clan.name}</button>
				</div>
			{/if}
		{/if}
		{#if leaderRank && v?.leader}
			<p class="muted small">To leave, make another member the leader first, from the Members list.</p>
		{/if}
	{/if}
	<Toasts />
</div>

<style>
	.clan-page {
		max-width: 60rem;
		margin: 0 auto;
	}
	header {
		display: flex;
		gap: 1.2rem;
		align-items: center;
		flex-wrap: wrap;
	}
	.head {
		flex: 1;
		min-width: 14rem;
	}
	.head h1 {
		margin: 0 0 0.2rem;
	}
	.tag {
		color: var(--muted);
	}
	.join {
		display: flex;
		gap: 0.5rem;
		align-items: center;
		flex-wrap: wrap;
	}
	.join textarea {
		width: 16rem;
	}
	.description {
		white-space: pre-line;
		margin: 1rem 0;
	}
	.member {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		flex-wrap: wrap;
	}
	.inline {
		display: flex;
		gap: 0.8rem;
		align-items: flex-end;
		flex-wrap: wrap;
		margin: 0.8rem 0;
	}
	.inline .field {
		margin: 0;
	}
	.inline input[type='number'] {
		width: 6rem;
	}
	.rank {
		margin-bottom: 0.6rem;
	}
	.rank-head {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	.rank-name {
		max-width: 14rem;
	}
	input[type='color'] {
		width: 2.6rem;
		height: 2rem;
		padding: 0.1rem;
	}
	.spacer {
		flex: 1;
	}
	.perms {
		display: flex;
		gap: 0.4rem 1.2rem;
		flex-wrap: wrap;
		margin: 0.6rem 0 0;
	}
	.perms label {
		display: flex;
		gap: 0.35rem;
		align-items: center;
	}
	.rank-actions {
		display: flex;
		gap: 0.4rem;
		margin-top: 0.6rem;
	}
	.card.logo,
	.danger-zone {
		margin-top: 1rem;
	}
	.logo h3,
	.danger-zone h3 {
		margin-top: 0;
	}
	.danger-zone {
		border-left: 3px solid var(--bad);
	}
	.note {
		padding: 0.4rem 0.6rem;
		border-left: 3px solid var(--warn);
		background: var(--panel-raised);
		border-radius: 6px;
	}
	form input:not([type='checkbox']):not([type='color']):not([type='file']),
	form textarea {
		width: 100%;
		box-sizing: border-box;
	}
	form.inline input:not([type='number']) {
		width: min(18rem, 100%);
	}
</style>
