<script lang="ts">
	import { api } from '../api.ts';
	import { act } from './format.ts';
	import type { AdminFaction, AdminGalaxy } from '../types.ts';

	let {
		galaxy,
		colors,
		editable,
		onchanged
	}: {
		galaxy: AdminGalaxy;
		/** Each faction's colour on the map: its own, or an automatic one. */
		colors: Record<string, string>;
		editable: boolean;
		onchanged: (g: AdminGalaxy) => void;
	} = $props();

	const ID_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;
	const KINDS: Record<string, string> = { player: 'Players', enemy: 'Enemy' };

	type Draft = { name: string; kind: 'player' | 'enemy'; custom: boolean; color: string; aggression: number; description: string };

	let editing = $state('');
	let edit = $state<Draft>({ name: '', kind: 'enemy', custom: false, color: '#888888', aggression: 0, description: '' });
	let add = $state({ id: '', name: '' });
	let addError = $derived(
		add.id === '' ? '' : !ID_RE.test(add.id) ? 'Lowercase letters, digits and single hyphens.' : galaxy.factions.some((f) => f.id === add.id) ? 'Another faction has this ID.' : ''
	);

	// Planets each faction holds in the war now, and starts with in the ruleset.
	let counts = $derived.by(() => {
		const out: Record<string, { now: number; start: number }> = {};
		for (const f of galaxy.factions) out[f.id] = { now: 0, start: 0 };
		for (const p of galaxy.planets) {
			if (out[p.owner]) out[p.owner].now++;
			if (out[p.start_owner]) out[p.start_owner].start++;
		}
		return out;
	});

	const url = (id: string) => `/api/v1/admin/galaxy/factions/${encodeURIComponent(id)}`;

	async function put(id: string, d: Draft, done: string): Promise<boolean> {
		const body: Record<string, unknown> = { name: d.name.trim(), kind: d.kind, description: d.description.trim() };
		if (d.custom) body.color = d.color;
		if (d.kind === 'enemy' && Number(d.aggression) > 0) body.aggression = Number(d.aggression);
		const out = await act(() => api<AdminGalaxy>('PUT', url(id), body), done);
		if (out.ok) onchanged(out.value);
		return out.ok;
	}

	function startEdit(f: AdminFaction) {
		editing = f.id;
		edit = { name: f.name, kind: f.kind, custom: !!f.color, color: f.color ?? colors[f.id] ?? '#888888', aggression: f.aggression ?? 0, description: f.description ?? '' };
	}

	async function saveEdit(e: SubmitEvent, id: string) {
		e.preventDefault();
		if (await put(id, edit, `${edit.name} saved`)) editing = '';
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (addError || !add.id) return;
		const d: Draft = { name: add.name, kind: 'enemy', custom: false, color: '', aggression: 0.5, description: '' };
		if (await put(add.id, d, `${add.name} added`)) {
			add = { id: '', name: '' };
		}
	}

	async function remove(f: AdminFaction) {
		if (!confirm(`Delete the faction ${f.name}?`)) return;
		const out = await act(() => api<AdminGalaxy>('DELETE', url(f.id)), `${f.name} deleted`);
		if (out.ok) onchanged(out.value);
	}

	function inUse(id: string) {
		const c = counts[id];
		return c && (c.now > 0 || c.start > 0);
	}
</script>

<p class="muted intro">
	Exactly one faction is the players'; the rest are enemies. A faction's ID can't change once the galaxy has started, because the war stores it. Changes publish a new ruleset version, like
	planet edits.
</p>

<div class="table-wrap">
	<table>
		<thead>
			<tr><th>Faction</th><th>ID</th><th>Side</th><th title="How readily an enemy attacks, 0 to 1">Aggression</th><th title="Held in the war now (at the start)">Planets</th><th></th></tr>
		</thead>
		<tbody>
			{#each galaxy.factions as f (f.id)}
				{#if editing === f.id}
					<tr>
						<td colspan="6">
							<form class="edit" onsubmit={(e) => saveEdit(e, f.id)}>
								<div class="fields">
									<label class="field">
										<span>Name</span>
										<input required maxlength="80" bind:value={edit.name} />
									</label>
									<label class="field">
										<span>Side</span>
										<select bind:value={edit.kind}>
											<option value="player">Players</option>
											<option value="enemy">Enemy</option>
										</select>
									</label>
									<div class="field">
										<span>Colour</span>
										<div class="inline">
											<label class="check"><input type="checkbox" bind:checked={edit.custom} /> Own colour</label>
											<input type="color" bind:value={edit.color} disabled={!edit.custom} aria-label="Colour" />
										</div>
									</div>
									{#if edit.kind === 'enemy'}
										<label class="field">
											<span>Aggression: {Number(edit.aggression).toFixed(2)}</span>
											<input type="range" min="0" max="1" step="0.05" bind:value={edit.aggression} />
										</label>
									{/if}
								</div>
								<label class="field">
									<span>Description</span>
									<textarea rows="2" maxlength="2000" bind:value={edit.description}></textarea>
								</label>
								<div class="buttons">
									<button type="button" onclick={() => (editing = '')}>Cancel</button>
									<button type="submit" class="primary">Save</button>
								</div>
							</form>
						</td>
					</tr>
				{:else}
					<tr>
						<td>
							<span class="swatch" style="background: {colors[f.id]}" title={f.color ? f.color : 'automatic colour'}></span>
							<strong>{f.name}</strong>
							{#if f.description}<div class="muted small">{f.description}</div>{/if}
						</td>
						<td><code>{f.id}</code></td>
						<td>{#if f.kind === 'player'}<span class="badge accent">Players</span>{:else}{KINDS[f.kind]}{/if}</td>
						<td>{f.kind === 'enemy' ? (f.aggression ?? 0).toFixed(2) : '—'}</td>
						<td>{counts[f.id]?.now ?? 0} <span class="muted">({counts[f.id]?.start ?? 0})</span></td>
						<td class="actions">
							{#if editable}
								<button class="small" onclick={() => startEdit(f)}>Edit</button>
								<button
									class="small danger"
									disabled={inUse(f.id)}
									title={inUse(f.id) ? 'It holds or starts with planets; give them to another faction first' : undefined}
									onclick={() => remove(f)}>Delete</button
								>
							{/if}
						</td>
					</tr>
				{/if}
			{/each}
		</tbody>
	</table>
</div>

{#if editable}
	<form class="inline add" onsubmit={create}>
		<input class="mono" maxlength="64" placeholder="id" bind:value={add.id} aria-label="New faction ID" aria-invalid={!!addError} />
		<input required maxlength="80" placeholder="Name" bind:value={add.name} aria-label="New faction name" />
		<button type="submit" disabled={!add.id || !!addError}>Add enemy faction</button>
	</form>
	{#if addError}<p class="error-text">{addError}</p>{/if}
{/if}

<style>
	.intro {
		margin: 0 0 0.8rem;
		max-width: 52rem;
	}
	.swatch {
		display: inline-block;
		width: 0.8rem;
		height: 0.8rem;
		border-radius: 50%;
		margin-right: 0.4rem;
		vertical-align: -0.05rem;
	}
	.small {
		font-size: 0.82rem;
		margin-top: 0.15rem;
	}
	.edit {
		padding: 0.4rem 0;
	}
	.fields {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
		gap: 0 1rem;
		align-items: end;
	}
	.inline,
	.check {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	input[type='color'] {
		width: 2.4rem;
		height: 1.9rem;
		padding: 0.1rem;
	}
	textarea {
		width: 100%;
	}
	.buttons {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
	}
	form.inline {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		margin-top: 0.8rem;
	}
	form.inline input {
		flex: 1;
		min-width: 8rem;
	}
	form.inline input.mono {
		flex: 0 1 10rem;
	}
</style>
