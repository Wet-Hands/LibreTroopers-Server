<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act } from '#lib/admin/format.ts';
	import { can, panel, refreshOverview } from '#lib/admin/state.svelte.ts';
	import RoleBadge from '#lib/RoleBadge.svelte';
	import type { AdminRole, Permission, PermissionInfo, RoleList } from '#lib/types.ts';

	let roles = $state<AdminRole[] | null>(null);
	let catalog = $state<PermissionInfo[]>([]);
	let selectedId = $state<number | null>(null);
	let busy = $state(false);

	// The form for the selected role.
	let name = $state('');
	let color = $state('');
	let isPublic = $state(true);
	let perms = $state<Permission[]>([]);

	let selected = $derived(roles?.find((r) => r.id === selectedId) ?? null);
	let mine = $derived(panel.overview?.permissions ?? []);
	let admin = $derived(can('administrator'));
	let groups = $derived.by(() => {
		const out: { name: string; items: PermissionInfo[] }[] = [];
		for (const p of catalog) {
			if (p.ai_area) continue; // shown as the grid below
			let g = out.find((x) => x.name === p.group);
			if (!g) out.push((g = { name: p.group, items: [] }));
			g.items.push(p);
		}
		return out;
	});
	// The AI permissions, by area: a row with a Read and a Write box.
	type AIRow = { area: string; label: string; read?: PermissionInfo; write?: PermissionInfo };
	let aiRows = $derived.by(() => {
		const out: AIRow[] = [];
		for (const p of catalog) {
			if (!p.ai_area) continue;
			let row = out.find((r) => r.area === p.ai_area);
			if (!row) out.push((row = { area: p.ai_area, label: '' }));
			row[p.ai_mode === 'write' ? 'write' : 'read'] = p;
		}
		for (const r of out) r.label = r.read ? sentence(r.read.label.replace(/^Read /, '')) : (r.write?.label ?? r.area);
		return out;
	});
	let aiGroup = $derived(catalog.find((p) => p.ai_area)?.group ?? 'AI assistants');

	function sentence(s: string) {
		return s.charAt(0).toUpperCase() + s.slice(1);
	}

	// What a ticked AI permission still needs, when this role doesn't
	// give it: the player must get it from another role.
	function needsNote(row: AIRow): string {
		const ticked = [row.read, row.write].filter((p) => p && perms.includes(p.id)) as PermissionInfo[];
		if (perms.includes('administrator')) return '';
		const missing = ticked.filter((p) => p.needs?.length && !p.needs.some((n) => perms.includes(n)));
		if (!missing.length) return '';
		const names = (missing[0].needs ?? []).map((n) => catalog.find((c) => c.id === n)?.label ?? n);
		return `Does nothing unless the player also has ${names.join(' or ')}.`;
	}

	let dirty = $derived(
		!!selected &&
			(name !== selected.name || color !== selected.color || isPublic !== selected.public || [...perms].sort().join() !== [...selected.permissions].sort().join())
	);

	function apply(list: RoleList) {
		roles = list.roles;
		catalog = list.permissions;
		if (selectedId !== null && !roles.some((r) => r.id === selectedId)) selectedId = null;
		if (selected) pick(selected);
	}

	async function load() {
		const out = await act(() => get<RoleList>('/api/v1/admin/roles'));
		if (out.ok) apply(out.value);
	}

	function pick(r: AdminRole) {
		if (dirty && r.id !== selectedId && !confirm('Leave this role without saving your changes?')) return;
		selectedId = r.id;
		name = r.name;
		color = r.color;
		isPublic = r.public;
		perms = [...r.permissions];
	}

	async function create() {
		busy = true;
		const used = new Set(roles?.map((r) => r.name.toLowerCase()));
		let n = 1;
		while (used.has(n === 1 ? 'new role' : `new role ${n}`)) n++;
		const out = await act(() => api<RoleList>('POST', '/api/v1/admin/roles', { name: n === 1 ? 'New role' : `New role ${n}`, permissions: [] }), 'Role created');
		busy = false;
		if (!out.ok) return;
		const before = new Set(roles?.map((r) => r.id));
		apply(out.value);
		const made = out.value.roles.find((r) => !before.has(r.id));
		if (made) pick(made);
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!selected) return;
		busy = true;
		const out = await act(
			() => api<RoleList>('PUT', `/api/v1/admin/roles/${selected!.id}`, { name, color, public: isPublic, permissions: perms }),
			`${name} saved`
		);
		busy = false;
		if (out.ok) {
			apply(out.value);
			await act(refreshOverview); // Changing a role you hold changes what you may do.
		}
	}

	async function remove() {
		if (!selected) return;
		const who = selected.holders ? ` ${selected.holders} player${selected.holders === 1 ? '' : 's'} will lose it.` : '';
		if (!confirm(`Delete ${selected.name}?${who}`)) return;
		busy = true;
		const out = await act(() => api<RoleList>('DELETE', `/api/v1/admin/roles/${selected!.id}`), `${selected.name} deleted`);
		busy = false;
		if (out.ok) {
			selectedId = null;
			apply(out.value);
		}
	}

	// Moves a role one place up (-1) or down (+1).
	async function move(r: AdminRole, by: -1 | 1) {
		if (!roles) return;
		const ranked = roles.filter((x) => x.builtin !== 'everyone');
		const i = ranked.findIndex((x) => x.id === r.id);
		const j = i + by;
		if (j < 0 || j >= ranked.length) return;
		[ranked[i], ranked[j]] = [ranked[j], ranked[i]];
		busy = true;
		const out = await act(() => api<RoleList>('PUT', '/api/v1/admin/roles/order', { ids: ranked.map((x) => x.id) }));
		busy = false;
		if (out.ok) apply(out.value);
	}

	function canMove(r: AdminRole, by: -1 | 1) {
		if (!roles || r.builtin === 'everyone' || !r.can_manage) return false;
		const ranked = roles.filter((x) => x.builtin !== 'everyone');
		const other = ranked[ranked.findIndex((x) => x.id === r.id) + by];
		return !!other && other.can_manage;
	}

	function toggle(p: Permission, on: boolean) {
		perms = on ? [...perms, p] : perms.filter((x) => x !== p);
	}

	// Why a permission's box can't be changed, or "".
	function locked(p: PermissionInfo): string {
		if (!selected?.can_manage) return 'You can only change roles ranked below your own.';
		if (selected.builtin === 'gamemaster' && p.id === 'administrator') return 'Gamemaster always has Administrator.';
		if (selected.builtin === 'everyone' && p.id === 'administrator') return 'Everyone can never have Administrator.';
		if (!admin && (p.id === 'administrator' || !mine.includes(p.id))) return "You can only grant or take away permissions you have.";
		return '';
	}

	onMount(load);
</script>

<div class="toolbar">
	<h1>Roles</h1>
	<span class="spacer"></span>
	<button class="primary" onclick={create} disabled={busy}>New role</button>
</div>
<p class="muted">
	Players have the permissions of all their roles. Roles are ranked: without Administrator, you can only change roles ranked below your
	own highest role, and give them to players ranked below you. A public role shows as a badge next to its holders' names.
</p>

{#if roles === null}
	<p class="muted">Loading…</p>
{:else}
	<div class="layout">
		<ol class="list card" aria-label="Roles, highest first">
			{#each roles as r (r.id)}
				<li class:current={r.id === selectedId}>
					<button class="pick" onclick={() => pick(r)}>
						<RoleBadge name={r.name} color={r.color} />
						<span class="muted small">{r.builtin === 'everyone' ? 'every player' : `${r.holders} player${r.holders === 1 ? '' : 's'}`}</span>
					</button>
					{#if r.builtin !== 'everyone'}
						<span class="moves">
							<button class="small" aria-label="Move {r.name} up" disabled={busy || !canMove(r, -1)} onclick={() => move(r, -1)}>↑</button>
							<button class="small" aria-label="Move {r.name} down" disabled={busy || !canMove(r, 1)} onclick={() => move(r, 1)}>↓</button>
						</span>
					{/if}
				</li>
			{/each}
		</ol>

		{#if selected}
			<form class="editor card" onsubmit={save}>
				<div class="title">
					<h2>{selected.name}</h2>
					{#if selected.builtin}<span class="badge">Built in</span>{/if}
					{#if !selected.can_manage}<span class="badge warn">Ranked at or above you</span>{/if}
				</div>
				{#if selected.builtin === 'everyone'}
					<p class="muted">Every player has these permissions, whatever other roles they hold.</p>
				{:else}
					<label class="field">
						<span>Name</span>
						<input bind:value={name} maxlength="32" required disabled={!selected.can_manage} />
					</label>
					<div class="row-fields">
						<label class="field">
							<span>Color</span>
							<span class="color">
								<input type="color" value={color || '#8b96a8'} oninput={(e) => (color = e.currentTarget.value)} disabled={!selected.can_manage} />
								{#if color}<button type="button" class="small link" onclick={() => (color = '')} disabled={!selected.can_manage}>No color</button>{:else}<span class="muted small">None</span>{/if}
							</span>
						</label>
						<label class="check">
							<input type="checkbox" bind:checked={isPublic} disabled={!selected.can_manage} />
							Show as a badge next to holders' names
						</label>
					</div>
					<p class="small">Preview: <RoleBadge name={name || 'Role'} {color} /></p>
				{/if}

				{#each groups as g (g.name)}
					{#if g.name === aiGroup}
						{@render aiPermissions(g.items)}
					{:else}
						<fieldset>
							<legend>{g.name}</legend>
							{#each g.items as p (p.id)}{@render perm(p)}{/each}
						</fieldset>
					{/if}
				{/each}
				{#if !groups.some((g) => g.name === aiGroup) && aiRows.length}{@render aiPermissions([])}{/if}

				{#if selected.can_manage}
					<div class="actions">
						<button type="submit" class="primary" disabled={busy || !dirty || !name.trim()}>Save</button>
						{#if dirty}<button type="button" onclick={() => selected && pick(selected)}>Undo changes</button>{/if}
						<span class="spacer"></span>
						{#if !selected.builtin}<button type="button" class="danger" onclick={remove} disabled={busy}>Delete role</button>{/if}
					</div>
				{/if}
			</form>
		{:else}
			<div class="editor card empty muted">Choose a role to see and change its permissions.</div>
		{/if}
	</div>
{/if}

{#snippet perm(p: PermissionInfo)}
	{@const why = locked(p)}
	<label class="perm" title={why}>
		<input type="checkbox" checked={perms.includes(p.id)} disabled={!!why} onchange={(e) => toggle(p.id, e.currentTarget.checked)} />
		<span>
			<strong>{p.label}</strong>
			{#if p.help}<span class="muted small">{p.help}</span>{/if}
		</span>
	</label>
{/snippet}

{#snippet aiBox(p: PermissionInfo | undefined)}
	{#if p}
		{@const why = locked(p)}
		<label class="ai-box" title={why || p.help}>
			<input
				type="checkbox"
				aria-label={p.label}
				checked={perms.includes(p.id)}
				disabled={!!why}
				onchange={(e) => toggle(p.id, e.currentTarget.checked)}
			/>
			{#if !p.ai_tools}<span class="muted tiny">no tools yet</span>{/if}
		</label>
	{:else}
		<span class="muted" aria-hidden="true">—</span>
	{/if}
{/snippet}

{#snippet aiPermissions(others: PermissionInfo[])}
	<fieldset>
		<legend>{aiGroup}</legend>
		{#each others as p (p.id)}{@render perm(p)}{/each}
		<p class="muted small">
			What the holders' AI assistants may read or write for them. Administrator doesn't include these. An assistant only gets an area
			its player could use themselves, and only if the player allowed it when connecting it.
		</p>
		<table class="ai">
			<thead><tr><th>Area</th><th>Read</th><th>Write</th></tr></thead>
			<tbody>
				{#each aiRows as row (row.area)}
					{@const note = needsNote(row)}
					<tr>
						<td>
							<strong>{row.label}</strong>
							<span class="muted small">{[row.read?.help, row.write && `Write: ${row.write.help}`].filter(Boolean).join(' ')}</span>
							{#if note}<span class="note small">{note}</span>{/if}
						</td>
						<td>{@render aiBox(row.read)}</td>
						<td>{@render aiBox(row.write)}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</fieldset>
{/snippet}

<style>
	.toolbar h1 {
		margin: 0;
	}
	.layout {
		display: grid;
		grid-template-columns: minmax(15rem, 20rem) 1fr;
		gap: 1rem;
		align-items: start;
	}
	@media (max-width: 800px) {
		.layout {
			grid-template-columns: 1fr;
		}
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0.3rem;
	}
	.list li {
		display: flex;
		align-items: center;
		gap: 0.3rem;
		border-radius: 6px;
	}
	.list li.current {
		background: var(--panel-raised);
	}
	.pick {
		flex: 1;
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 0.5rem;
		background: none;
		border: 0;
		text-align: left;
		padding: 0.45rem 0.5rem;
		min-width: 0;
	}
	.moves {
		display: flex;
		gap: 0.15rem;
		padding-right: 0.3rem;
	}
	.moves button {
		padding: 0.1rem 0.45rem;
	}
	.title {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.title h2 {
		margin: 0;
	}
	.row-fields {
		display: flex;
		gap: 2rem;
		align-items: flex-end;
		flex-wrap: wrap;
	}
	.color {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.color input {
		width: 3rem;
		height: 2rem;
		padding: 0.1rem;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin-bottom: 0.9rem;
	}
	fieldset {
		border: 1px solid var(--line);
		border-radius: 8px;
		margin: 0 0 0.8rem;
		padding: 0.4rem 0.8rem 0.6rem;
	}
	legend {
		color: var(--muted);
		font-size: 0.85rem;
		padding: 0 0.3rem;
	}
	.perm {
		display: flex;
		gap: 0.6rem;
		align-items: flex-start;
		padding: 0.35rem 0;
	}
	.perm input {
		margin-top: 0.2rem;
	}
	.perm span {
		display: flex;
		flex-direction: column;
	}
	table.ai {
		width: 100%;
		border-collapse: collapse;
	}
	table.ai th {
		text-align: left;
		font-weight: normal;
		color: var(--muted);
		font-size: 0.85rem;
	}
	table.ai th:not(:first-child),
	table.ai td:not(:first-child) {
		text-align: center;
		width: 5.5rem;
	}
	table.ai td {
		border-top: 1px solid var(--line);
		padding: 0.4rem 0;
		vertical-align: top;
	}
	table.ai td:first-child {
		display: flex;
		flex-direction: column;
	}
	.ai-box {
		display: inline-flex;
		flex-direction: column;
		align-items: center;
		gap: 0.1rem;
	}
	.tiny {
		font-size: 0.72rem;
	}
	.note {
		color: var(--warn);
	}
	.actions {
		display: flex;
		gap: 0.5rem;
		align-items: center;
	}
	.actions .spacer {
		flex: 1;
	}
	.empty {
		padding: 2rem;
		text-align: center;
	}
</style>
