<script lang="ts">
	import { api } from '../api.ts';
	import { act } from './format.ts';
	import type { AdminGalaxy, NamedEntry } from '../types.ts';

	let {
		kind,
		entries,
		usage,
		onchanged
	}: {
		kind: 'sectors' | 'biomes';
		entries: NamedEntry[];
		/** How many planets use each entry. */
		usage: Record<string, number>;
		onchanged: (g: AdminGalaxy) => void;
	} = $props();

	const ID_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;
	let noun = $derived(kind === 'sectors' ? 'sector' : 'biome');

	let editing = $state('');
	let edit = $state({ name: '', description: '' });
	let add = $state({ id: '', name: '', description: '' });
	let addError = $derived(
		add.id === '' ? '' : !ID_RE.test(add.id) ? 'Lowercase letters, digits and single hyphens.' : entries.some((e) => e.id === add.id) ? `Another ${noun} has this ID.` : ''
	);

	const url = (id: string) => `/api/v1/admin/galaxy/${kind}/${encodeURIComponent(id)}`;

	async function put(id: string, name: string, description: string, done: string) {
		const out = await act(() => api<AdminGalaxy>('PUT', url(id), { name: name.trim(), description: description.trim() }), done);
		if (out.ok) onchanged(out.value);
		return out.ok;
	}

	function startEdit(e: NamedEntry) {
		editing = e.id;
		edit = { name: e.name, description: e.description ?? '' };
	}

	async function saveEdit(e: SubmitEvent, id: string) {
		e.preventDefault();
		if (await put(id, edit.name, edit.description, `${edit.name} saved`)) editing = '';
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (addError || !add.id) return;
		if (await put(add.id, add.name, add.description, `${add.name} added`)) add = { id: '', name: '', description: '' };
	}

	async function remove(entry: NamedEntry) {
		if (!confirm(`Delete the ${noun} ${entry.name}?`)) return;
		const out = await act(() => api<AdminGalaxy>('DELETE', url(entry.id)), `${entry.name} deleted`);
		if (out.ok) onchanged(out.value);
	}
</script>

<div class="table-wrap">
	<table>
		<thead>
			<tr><th>ID</th><th>Name</th><th>Description</th><th>Planets</th><th></th></tr>
		</thead>
		<tbody>
			{#each entries as e (e.id)}
				{#if editing === e.id}
					<tr>
						<td><code>{e.id}</code></td>
						<td colspan="4">
							<form class="inline" onsubmit={(ev) => saveEdit(ev, e.id)}>
								<input required maxlength="80" bind:value={edit.name} aria-label="Name" />
								<input maxlength="2000" bind:value={edit.description} placeholder="Description" aria-label="Description" />
								<button type="submit" class="small primary">Save</button>
								<button type="button" class="small" onclick={() => (editing = '')}>Cancel</button>
							</form>
						</td>
					</tr>
				{:else}
					<tr>
						<td><code>{e.id}</code></td>
						<td>{e.name}</td>
						<td class="muted">{e.description ?? ''}</td>
						<td>{usage[e.id] ?? 0}</td>
						<td class="actions">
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
	.inline input {
		flex: 1;
		min-width: 8rem;
	}
	.add {
		margin-top: 0.8rem;
	}
	.add input.mono {
		flex: 0 1 10rem;
	}
</style>
