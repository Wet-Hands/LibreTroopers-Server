<script lang="ts">
	import { api } from './api.ts';
	import { act } from './format.ts';
	import type { AdminGalaxy, AdminPlanet, PlanetDefinition, Position } from './types.ts';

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

	// The page re-creates the editor for each planet ({#key}), so the form
	// starts from the planet once and then belongs to the GM.
	function initial() {
		const p = planet;
		const g = galaxy;
		return {
			isNew: p === null,
			form: {
				name: p?.name ?? '',
				sector: p?.sector ?? g.sectors[0]?.id ?? '',
				biome: p?.biome ?? g.biomes[0]?.id ?? '',
				owner: p?.start_owner ?? g.factions.find((f) => f.kind === 'enemy')?.id ?? g.factions[0]?.id ?? '',
				liberation: p?.start_liberation ?? (null as number | null),
				resistance: p?.resistance ?? 0,
				missionTypes: [...(p?.mission_types ?? [])],
				description: p?.description ?? ''
			},
			live: { owner: p?.owner ?? '', liberation: p?.liberation ?? 0 }
		};
	}
	const start = initial();
	const isNew = start.isNew;
	const ID_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;

	let form = $state(start.form);
	let live = $state(start.live);
	let busy = $state(false);

	let idError = $derived(
		!isNew ? '' : !id ? 'Give the planet an ID.' : !ID_RE.test(id) ? 'Lowercase letters, digits and single hyphens.' : galaxy.planets.some((p) => p.id === id) ? 'Another planet has this ID.' : ''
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
	let lastName = start.form.name;
	function nameInput() {
		if (isNew && (id === '' || id === slug(lastName))) id = slug(form.name);
		lastName = form.name;
	}

	function toggle(list: string[], v: string) {
		const i = list.indexOf(v);
		if (i >= 0) list.splice(i, 1);
		else list.push(v);
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (idError) return;
		const def: PlanetDefinition = {
			name: form.name.trim(),
			sector: form.sector,
			biome: form.biome,
			position: { x: Number(position.x), y: Number(position.y) },
			owner: form.owner,
			resistance: Number(form.resistance) || 0,
			mission_types: form.missionTypes,
			description: form.description.trim(),
			links: [...links]
		};
		if (form.liberation !== null && String(form.liberation) !== '') def.liberation = Number(form.liberation);
		busy = true;
		const out = await act(
			() => api<AdminGalaxy>('PUT', `/api/v1/admin/galaxy/planets/${encodeURIComponent(id)}`, def),
			isNew ? `${def.name} added to the galaxy` : `${def.name} saved`
		);
		busy = false;
		if (out.ok) onchanged(out.value, id);
	}

	async function remove() {
		if (!planet) return;
		if (!confirm(`Remove ${planet.name} from the galaxy? Players stop seeing it; its war history is kept, and adding a planet with the ID "${planet.id}" later brings it back.`)) return;
		busy = true;
		const out = await act(() => api<AdminGalaxy>('DELETE', `/api/v1/admin/galaxy/planets/${encodeURIComponent(planet.id)}`), `${planet.name} removed`);
		busy = false;
		if (out.ok) onchanged(out.value, '');
	}

	async function saveLive(e: SubmitEvent) {
		e.preventDefault();
		if (!planet) return;
		busy = true;
		const out = await act(
			() =>
				api<AdminPlanet>('PATCH', `/api/v1/admin/war/planets/${encodeURIComponent(planet.id)}`, {
					owner: live.owner,
					liberation: Number(live.liberation)
				}),
			`${planet.name}'s war state updated`
		);
		busy = false;
		if (out.ok) onchanged(null, planet.id);
	}
</script>

<div class="editor card">
	<div class="head">
		<h2>{isNew ? 'New planet' : planet?.name}</h2>
		<button class="link" onclick={onclose} aria-label="Close editor">Close</button>
	</div>

	{#if planet}
		<form onsubmit={saveLive} class="section">
			<h3>War state now</h3>
			<div class="row">
				<label class="field">
					<span>Held by</span>
					<select bind:value={live.owner}>
						{#each galaxy.factions as f}<option value={f.id}>{f.name}</option>{/each}
					</select>
				</label>
				<label class="field">
					<span>Liberation %</span>
					<input type="number" min="0" max="100" step="any" bind:value={live.liberation} />
				</label>
			</div>
			<input type="range" min="0" max="100" step="1" bind:value={live.liberation} aria-label="Liberation" />
			<button type="submit" disabled={busy}>Set war state</button>
			<p class="muted small">Changes the live war only. The ruleset below sets how the planet starts.</p>
		</form>
	{/if}

	<form onsubmit={save} class="section">
		<h3>{isNew ? 'Definition' : 'Ruleset definition'}</h3>
		<label class="field">
			<span>Name</span>
			<input required maxlength="80" bind:value={form.name} oninput={nameInput} />
		</label>
		{#if isNew}
			<label class="field">
				<span>ID</span>
				<input class="mono" required maxlength="64" bind:value={id} aria-invalid={!!idError} />
				{#if idError}<small class="error-text">{idError}</small>{:else}<small>Permanent: the war database stores it.</small>{/if}
			</label>
		{:else}
			<p class="muted small">ID <code>{planet?.id}</code></p>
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
					{picking ? 'Click the map…' : 'Pick on map'}
				</button>
			</div>
		</div>

		<div class="row">
			<label class="field">
				<span>Starting owner</span>
				<select bind:value={form.owner}>
					{#each galaxy.factions as f}<option value={f.id}>{f.name}</option>{/each}
				</select>
			</label>
			<label class="field">
				<span>Starting liberation %</span>
				<input type="number" min="0" max="100" step="any" placeholder="default" bind:value={form.liberation} />
			</label>
		</div>
		<label class="field">
			<span>Resistance</span>
			<input type="number" min="0" step="any" bind:value={form.resistance} />
			<small>Liberation lost per hour while an enemy holds it.</small>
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
			<legend>Supply lines to</legend>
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
				<button type="button" class="danger" disabled={busy} onclick={remove}>Remove planet</button>
			{/if}
			<span class="spacer"></span>
			<button type="button" onclick={onclose}>Cancel</button>
			<button type="submit" class="primary" disabled={busy || !!idError}>{isNew ? 'Add planet' : 'Save'}</button>
		</div>
	</form>
</div>

<style>
	.head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
	}
	.head h2 {
		margin: 0;
	}
	.section {
		border-top: 1px solid var(--line);
		padding-top: 0.6rem;
		margin-top: 0.8rem;
	}
	h3 {
		font-size: 0.95rem;
		margin: 0.2rem 0 0.7rem;
	}
	.small {
		font-size: 0.82rem;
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
	.buttons {
		display: flex;
		gap: 0.5rem;
	}
	.spacer {
		flex: 1;
	}
</style>
