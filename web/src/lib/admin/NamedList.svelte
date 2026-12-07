<script lang="ts">
	import type { Snippet } from 'svelte';
	import { api } from '../api.ts';
	import { act } from './format.ts';
	import type { AdminGalaxy, AdminSector } from '../types.ts';

	/** A sector or biome. */
	type Entry = AdminSector & { color?: string };

	let {
		kind,
		entries,
		usage,
		autoColors = {},
		colorHelp = '',
		actions,
		onchanged
	}: {
		kind: 'sectors' | 'biomes';
		entries: Entry[];
		/** How many planets use each entry. */
		usage: Record<string, number>;
		/** The color an entry without its own gets, if any. */
		autoColors?: Record<string, string>;
		/** What the color is for; none means entries have no color. */
		colorHelp?: string;
		/** Extra buttons for an entry's row. */
		actions?: Snippet<[Entry]>;
		onchanged: (g: AdminGalaxy) => void;
	} = $props();

	const ID_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;
	let noun = $derived(kind === 'sectors' ? 'sector' : 'biome');

	let editing = $state('');
	let edit = $state({ name: '', description: '', custom: false, color: '#888888' });
	let add = $state({ id: '', name: '', description: '' });
	let addError = $derived(
		add.id === '' ? '' : !ID_RE.test(add.id) ? 'Lowercase letters, digits and single hyphens.' : entries.some((e) => e.id === add.id) ? `Another ${noun} has this ID.` : ''
	);

	const url = (id: string) => `/api/v1/admin/galaxy/${kind}/${encodeURIComponent(id)}`;

	/** Saves an entry: its current definition with changes on top. */
	export async function save(entry: Entry, changes: Partial<Entry>, done: string): Promise<boolean> {
		const next = { ...entry, ...changes };
		const body: Record<string, unknown> = { name: next.name.trim(), description: (next.description ?? '').trim() };
		for (const k of ['color', 'label_position', 'border'] as const) {
			if (next[k] !== undefined) body[k] = next[k];
		}
		const out = await act(() => api<AdminGalaxy>('PUT', url(entry.id), body), done);
		if (out.ok) onchanged(out.value);
		return out.ok;
	}

	function startEdit(e: Entry) {
		editing = e.id;
		edit = { name: e.name, description: e.description ?? '', custom: !!e.color, color: e.color ?? autoColors[e.id] ?? '#888888' };
	}

	async function saveEdit(ev: SubmitEvent, e: Entry) {
		ev.preventDefault();
		const color = colorHelp && edit.custom ? edit.color : undefined;
		if (await save(e, { name: edit.name, description: edit.description, color }, `${edit.name} saved`)) editing = '';
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (addError || !add.id) return;
		const entry: Entry = { id: add.id, name: add.name, description: add.description };
		if (await save(entry, {}, `${add.name} added`)) add = { id: '', name: '', description: '' };
	}

	async function remove(entry: Entry) {
		if (!confirm(`Delete the ${noun} ${entry.name}?`)) return;
		const out = await act(() => api<AdminGalaxy>('DELETE', url(entry.id)), `${entry.name} deleted`);
		if (out.ok) onchanged(out.value);
	}
</script>

<div class="table-wrap">
	<table>
		<thead>
			<tr><th>ID</th><th>Name</th>{#if colorHelp}<th title={colorHelp}>Color</th>{/if}<th>Description</th><th>Planets</th><th></th></tr>
		</thead>
		<tbody>
			{#each entries as e (e.id)}
				{#if editing === e.id}
					<tr>
						<td><code>{e.id}</code></td>
						<td colspan={colorHelp ? 5 : 4}>
							<form class="inline" onsubmit={(ev) => saveEdit(ev, e)}>
								<input required maxlength="80" bind:value={edit.name} aria-label="Name" />
								<input maxlength="2000" bind:value={edit.description} placeholder="Description" aria-label="Description" />
								{#if colorHelp}
									<label class="color-choice" title={colorHelp}>
										<input type="checkbox" bind:checked={edit.custom} />
										Own color
										<input type="color" bind:value={edit.color} disabled={!edit.custom} aria-label="Color" />
									</label>
								{/if}
								<button type="submit" class="small primary">Save</button>
								<button type="button" class="small" onclick={() => (editing = '')}>Cancel</button>
							</form>
						</td>
					</tr>
				{:else}
					<tr>
						<td><code>{e.id}</code></td>
						<td>{e.name}</td>
						{#if colorHelp}
							<td>
								{#if e.color || autoColors[e.id]}
									<span class="swatch" style="background: {e.color ?? autoColors[e.id]}"></span>
									<span class="muted small">{e.color ? e.color : 'auto'}</span>
								{:else}
									<span class="muted small">none</span>
								{/if}
							</td>
						{/if}
						<td class="muted">{e.description ?? ''}</td>
						<td>{usage[e.id] ?? 0}</td>
						<td class="actions">
							{@render actions?.(e)}
							<button class="small" onclick={() => startEdit(e)}>Edit</button>
							<button
								class="small danger"
								disabled={(usage[e.id] ?? 0) > 0}
								title={(usage[e.id] ?? 0) > 0 ? `Planets use this ${noun}; move them first` : undefined}
								onclick={() => remove(e)}>Delete</button
							>
						</td>
					</tr>
				{/if}
			{/each}
		</tbody>
	</table>
</div>

<form class="inline add" onsubmit={create}>
	<input class="mono" maxlength="64" placeholder="id" bind:value={add.id} aria-label="New {noun} ID" aria-invalid={!!addError} />
	<input required maxlength="80" placeholder="Name" bind:value={add.name} aria-label="New {noun} name" />
	<input maxlength="2000" placeholder="Description (optional)" bind:value={add.description} aria-label="New {noun} description" />
	<button type="submit" disabled={!add.id || !!addError}>Add {noun}</button>
</form>
{#if addError}<p class="error-text">{addError}</p>{/if}

<style>
	.inline {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		align-items: center;
	}
	.inline input:not([type='checkbox']):not([type='color']) {
		flex: 1;
		min-width: 8rem;
	}
	.add {
		margin-top: 0.8rem;
	}
	.add input.mono {
		flex: 0 1 10rem;
	}
	.color-choice {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		font-size: 0.85rem;
		white-space: nowrap;
	}
	input[type='color'] {
		width: 2.2rem;
		height: 1.8rem;
		padding: 0.1rem;
	}
	.swatch {
		display: inline-block;
		width: 0.9rem;
		height: 0.9rem;
		border-radius: 3px;
		vertical-align: -0.15rem;
		margin-right: 0.3rem;
	}
	.small {
		font-size: 0.82rem;
	}
</style>
