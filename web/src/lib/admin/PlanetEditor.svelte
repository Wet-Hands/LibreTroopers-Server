<script lang="ts">
	import { api } from '../api.ts';
	import { act } from './format.ts';
	import type { AdminGalaxy, AdminPlanet, PlanetDefinition, Position } from '../types.ts';

	let {
		galaxy,
		planet,
		position = $bindable(),
		links = $bindable(),
		picking = $bindable(),
		id = $bindable(),
		onchanged,
		onclose
	}: {
		galaxy: AdminGalaxy;
		/** The planet being edited, or null for a new one. */
		planet: AdminPlanet | null;
		position: Position;
		links: string[];
		picking: boolean;
		id: string;
		onchanged: (g: AdminGalaxy | null, selectId?: string) => void;
		onclose: () => void;
	} = $props();

	// The page re-creates the editor for each planet and after each save
	// ({#key}), so the form starts from the planet once.
	function initial() {
		const p = planet;
		const g = galaxy;
		return {
			isNew: p === null,
			// Held by and liberation: the war state of an existing planet, the
			// starting state of a new one.
			owner: p?.owner ?? g.factions.find((f) => f.kind === 'enemy')?.id ?? g.factions[0]?.id ?? '',
			liberation: p ? p.liberation : (null as number | null),
			def: {
				name: p?.name ?? '',
				sector: p?.sector ?? g.sectors[0]?.id ?? '',
				biome: p?.biome ?? g.biomes[0]?.id ?? '',
				resistance: p?.resistance ?? 0,
				missionTypes: [...(p?.mission_types ?? [])],
				description: p?.description ?? '',
				size: p?.size ?? 1,
				hidden: p?.hidden ?? false
			},
			defKey: '',
			position: { ...position },
			links: [...links]
		};
	}
	const start = initial();
	const isNew = start.isNew;
	const ID_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;

	let form = $state({ ...start.def, owner: start.owner, liberation: start.liberation });
	let busy = $state(false);

	function definitionKey() {
		return JSON.stringify([
			form.name.trim(),
			form.sector,
			form.biome,
			Number(form.resistance) || 0,
			[...form.missionTypes].sort(),
			form.description.trim(),
			Number(form.size) || 1,
			form.hidden,
			Number(position.x),
			Number(position.y),
			[...links].sort()
		]);
	}
	start.defKey = definitionKey();

	let defChanged = $derived(isNew || definitionKey() !== start.defKey);
	let stateChanged = $derived(!isNew && (form.owner !== start.owner || Number(form.liberation) !== start.liberation));

	let idError = $derived(
		!isNew ? '' : !id ? 'Required' : !ID_RE.test(id) ? 'Lowercase letters, digits and hyphens' : galaxy.planets.some((p) => p.id === id) ? 'Already taken' : ''
	);
	let others = $derived(galaxy.planets.filter((p) => p.id !== (planet?.id ?? id)).sort((a, b) => a.name.localeCompare(b.name)));

	function slug(name: string) {
		return name
			.toLowerCase()
			.normalize('NFKD')
			.replace(/[^a-z0-9]+/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 64);
	}

	// A new planet's ID follows its name until the GM edits the ID.
	let lastName = start.def.name;
	function nameInput() {
		if (isNew && (id === '' || id === slug(lastName))) id = slug(form.name);
		lastName = form.name;
	}

	function toggle(list: string[], v: string) {
		const i = list.indexOf(v);
		if (i >= 0) list.splice(i, 1);
		else list.push(v);
	}

	function definition(): PlanetDefinition {
		const def: PlanetDefinition = {
			name: form.name.trim(),
			sector: form.sector,
			biome: form.biome,
			position: { x: Number(position.x), y: Number(position.y) },
			owner: isNew ? form.owner : planet!.start_owner,
			resistance: Number(form.resistance) || 0,
			mission_types: form.missionTypes,
			description: form.description.trim(),
			links: [...links]
		};
		if ((Number(form.size) || 1) !== 1) def.size = Number(form.size);
		if (form.hidden) def.hidden = true;
		const lib = isNew ? form.liberation : planet!.start_liberation;
		if (lib !== null && lib !== undefined && String(lib) !== '') def.liberation = Number(lib);
		return def;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (idError || (!defChanged && !stateChanged)) return;
		busy = true;
		const name = form.name.trim();
		let galaxyOut: AdminGalaxy | null = null;
		const out = await act(async () => {
			if (defChanged) {
				galaxyOut = await api<AdminGalaxy>('PUT', `/api/v1/admin/galaxy/planets/${encodeURIComponent(id)}`, definition());
			}
			if (stateChanged) {
				await api<AdminPlanet>('PATCH', `/api/v1/admin/war/planets/${encodeURIComponent(id)}`, {
					owner: form.owner,
					liberation: Number(form.liberation)
				});
				galaxyOut = null; // reload, to show the new war state
			}
		}, isNew ? `${name} added` : `${name} saved`);
		busy = false;
		if (out.ok) onchanged(galaxyOut, id);
		else if (defChanged && stateChanged) onchanged(null, id);
	}

	async function remove() {
		if (!planet) return;
		if (!confirm(`Remove ${planet.name}? Its war history is kept.`)) return;
		busy = true;
		const out = await act(() => api<AdminGalaxy>('DELETE', `/api/v1/admin/galaxy/planets/${encodeURIComponent(planet.id)}`), `${planet.name} removed`);
		busy = false;
		if (out.ok) onchanged(out.value, '');
	}
</script>

<form class="editor card" onsubmit={save}>
	<div class="head">
		<h2>{isNew ? 'New planet' : planet?.name}</h2>
		<button type="button" class="link" onclick={onclose}>Close</button>
	</div>

	<label class="field">
		<span>Name</span>
		<input required maxlength="80" bind:value={form.name} oninput={nameInput} />
	</label>
	{#if isNew}
		<label class="field">
			<span>ID</span>
			<input class="mono" required maxlength="64" bind:value={id} aria-invalid={!!idError} />
			{#if idError}<small class="error-text">{idError}</small>{/if}
		</label>
	{/if}

	<div class="row">
		<label class="field">
			<span>Held by</span>
			<select bind:value={form.owner}>
				{#each galaxy.factions as f}<option value={f.id}>{f.name}</option>{/each}
			</select>
		</label>
		<label class="field">
			<span>Liberation %</span>
			<input type="number" min="0" max="100" step="any" placeholder={isNew ? 'default' : undefined} required={!isNew} bind:value={form.liberation} />
		</label>
	</div>
	{#if !isNew}
		<input type="range" min="0" max="100" step="1" bind:value={form.liberation} aria-label="Liberation" />
	{/if}

	<div class="row">
		<label class="field">
			<span>Sector</span>
			<select bind:value={form.sector}>
				{#each galaxy.sectors as s}<option value={s.id}>{s.name}</option>{/each}
			</select>
		</label>
		<label class="field">
			<span>Biome</span>
			<select bind:value={form.biome}>
				{#each galaxy.biomes as b}<option value={b.id}>{b.name}</option>{/each}
			</select>
		</label>
	</div>

	<div class="field">
		<span>Position</span>
		<div class="row pos">
			<input type="number" step="any" bind:value={position.x} aria-label="X" />
			<input type="number" step="any" bind:value={position.y} aria-label="Y" />
			<button type="button" class:primary={picking} onclick={() => (picking = !picking)}>
				{picking ? 'Click the map' : 'Pick on map'}
			</button>
		</div>
	</div>

	<div class="row">
		<label class="field" title="Liberation lost per hour while an enemy holds it">
			<span>Resistance</span>
			<input type="number" min="0" step="any" bind:value={form.resistance} />
		</label>
		<label class="field" title="Size on the map, 1 being normal">
			<span>Size on map</span>
			<input type="number" min="0.25" max="4" step="0.25" bind:value={form.size} />
		</label>
	</div>

	<label class="check-field">
		<input type="checkbox" bind:checked={form.hidden} />
		<span>Hidden<small class="muted">Left off the public map and war state until you show it.</small></span>
	</label>

	<fieldset class="field">
		<legend>Missions</legend>
		<div class="checks">
			{#each galaxy.mission_types as m}
				<label><input type="checkbox" checked={form.missionTypes.includes(m.id)} onchange={() => toggle(form.missionTypes, m.id)} /> {m.name}</label>
			{/each}
		</div>
	</fieldset>

	<fieldset class="field">
		<legend>Supply lines</legend>
		<div class="checks links">
			{#each others as o (o.id)}
				<label><input type="checkbox" checked={links.includes(o.id)} onchange={() => toggle(links, o.id)} /> {o.name}</label>
			{/each}
		</div>
	</fieldset>

	<label class="field">
		<span>Description</span>
		<textarea rows="3" maxlength="2000" bind:value={form.description}></textarea>
	</label>

	<div class="buttons">
		{#if planet}
			<button type="button" class="danger" disabled={busy} onclick={remove}>Remove</button>
		{/if}
		<span class="spacer"></span>
		<button type="button" onclick={onclose}>Cancel</button>
		<button type="submit" class="primary" disabled={busy || !!idError || (!defChanged && !stateChanged)}>{isNew ? 'Add planet' : 'Save'}</button>
	</div>
</form>

<style>
	.head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
	}
	.head h2 {
		margin: 0;
	}
	.head {
		margin-bottom: 0.9rem;
	}
	input,
	select,
	textarea {
		width: 100%;
	}
	input[type='range'] {
		margin-bottom: 0.6rem;
	}
	input[type='checkbox'] {
		width: auto;
	}
	.pos button {
		flex: 0 0 auto;
	}
	fieldset {
		border: 0;
		padding: 0;
		margin: 0 0 0.8rem;
	}
	legend {
		font-size: 0.85rem;
		color: var(--muted);
		margin-bottom: 0.3rem;
	}
	.checks {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1rem;
	}
	.checks.links {
		max-height: 9rem;
		overflow-y: auto;
	}
	.check-field {
		display: flex;
		gap: 0.5rem;
		align-items: flex-start;
		margin-bottom: 0.8rem;
	}
	.check-field span {
		display: flex;
		flex-direction: column;
	}
	.check-field small {
		font-size: 0.8rem;
	}
	.buttons {
		display: flex;
		gap: 0.5rem;
	}
	.spacer {
		flex: 1;
	}
</style>
