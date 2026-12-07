<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { factionColors } from '#lib/colors.ts';
	import { act } from '#lib/admin/format.ts';
	import GalaxyMap from '#lib/GalaxyMap.svelte';
	import FactionList from '#lib/admin/FactionList.svelte';
	import MapEditor from '#lib/admin/MapEditor.svelte';
	import NamedList from '#lib/admin/NamedList.svelte';
	import PlanetEditor from '#lib/admin/PlanetEditor.svelte';
	import { refreshOverview } from '#lib/admin/state.svelte.ts';
	import { fetchMapLayout } from '#lib/mapLayout.ts';
	import type { AdminGalaxy, AdminSector, MapLayout, Position } from '#lib/types.ts';

	const NEW = '\u0000new';

	let galaxy = $state<AdminGalaxy | null>(null);
	let layout = $state<MapLayout | null>(null);
	let tab = $state<'planets' | 'factions' | 'sectors' | 'biomes' | 'map'>('planets');
	let selected = $state('');
	// Bumped after each save, so the editor starts again from the saved planet.
	let saves = $state(0);
	// The edited planet's draft, shown on the map as it changes.
	let draft = $state({ id: '', position: { x: 0, y: 0 } as Position, links: [] as string[], picking: false });

	let colors = $derived(galaxy ? factionColors(galaxy.factions) : {});
	let planet = $derived(galaxy?.planets.find((p) => p.id === selected) ?? null);
	let usage = $derived.by(() => {
		const sectors: Record<string, number> = {};
		const biomes: Record<string, number> = {};
		for (const p of galaxy?.planets ?? []) {
			sectors[p.sector] = (sectors[p.sector] ?? 0) + 1;
			biomes[p.biome] = (biomes[p.biome] ?? 0) + 1;
		}
		return { sectors, biomes };
	});
	let sortedPlanets = $derived([...(galaxy?.planets ?? [])].sort((a, b) => a.name.localeCompare(b.name)));
	let factionName = $derived(Object.fromEntries((galaxy?.factions ?? []).map((f) => [f.id, f.name])));
	let sectorName = $derived(Object.fromEntries((galaxy?.sectors ?? []).map((s) => [s.id, s.name])));
	let biomeColors = $derived(Object.fromEntries((galaxy?.biomes ?? []).filter((b) => b.color).map((b) => [b.id, b.color!])));
	let autoSectorColors = $derived(Object.fromEntries((layout?.sectors ?? []).map((s) => [s.id, s.color])));

	// The map always draws the galaxy as last saved.
	$effect(() => {
		const version = galaxy?.ruleset.version;
		if (!version) return;
		fetchMapLayout(version).then((l) => (layout = l), () => {});
	});

	// Placing a sector's name or drawing its border on the sectors map.
	let shape = $state<{ sector: AdminSector; mode: 'label' | 'border'; points: Position[] } | null>(null);
	let sectorList = $state<ReturnType<typeof NamedList>>();

	async function shapePick(p: Position) {
		if (!shape) return;
		if (shape.mode === 'border') {
			shape.points.push(p);
			return;
		}
		const s = shape.sector;
		shape = null;
		await sectorList?.save(s, { label_position: p }, `${s.name}'s name moved`);
	}

	async function finishBorder() {
		if (!shape || shape.points.length < 3) return;
		const s = shape.sector;
		const border = $state.snapshot(shape.points);
		shape = null;
		await sectorList?.save(s, { border }, `${s.name}'s border saved`);
	}

	async function load() {
		const out = await act(() => get<AdminGalaxy>('/api/v1/admin/galaxy'));
		if (out.ok) galaxy = out.value;
	}

	function select(id: string) {
		if (!galaxy) return;
		selected = id;
		if (id === NEW) {
			draft = { id: '', position: centre(), links: [], picking: true };
			return;
		}
		const p = galaxy.planets.find((p) => p.id === id);
		if (!p) return;
		const links = galaxy.supply_lines.filter(([a, b]) => a === id || b === id).map(([a, b]) => (a === id ? b : a));
		draft = { id, position: { ...p.position }, links, picking: false };
	}

	function centre(): Position {
		const ps = galaxy?.planets ?? [];
		if (!ps.length) return { x: 0, y: 0 };
		return {
			x: Math.round(ps.reduce((s, p) => s + p.position.x, 0) / ps.length),
			y: Math.round(ps.reduce((s, p) => s + p.position.y, 0) / ps.length)
		};
	}

	async function changed(g: AdminGalaxy | null, selectId?: string) {
		if (g) galaxy = g;
		else await load();
		saves++;
		if (selectId !== undefined) {
			if (selectId) select(selectId);
			else selected = '';
		}
		act(refreshOverview);
	}

	function close() {
		selected = '';
		draft.picking = false;
	}

	function pick(p: Position) {
		draft.position = p;
		draft.picking = false;
	}

	async function reset() {
		if (!galaxy) return;
		if (
			!confirm(`Discard all galaxy edits and go back to ruleset ${galaxy.ruleset.configured.version}?`)
		)
			return;
		const out = await act(() => api<AdminGalaxy>('POST', '/api/v1/admin/galaxy/reset'), 'Back to the configured ruleset');
		if (out.ok) {
			galaxy = out.value;
			close();
			act(refreshOverview);
		}
	}

	onMount(load);
</script>

<h1>Galaxy</h1>

{#if galaxy}
	{@const rs = galaxy.ruleset}
	<div class="ruleset card">
		<div>
			<strong>{rs.name}</strong> <span class="mono">{rs.version}</span>
			{#if rs.edited}
				<span class="badge accent">edited</span>
				{#if rs.configured_changed}
					<span class="badge warn" title="Reset to use the configured ruleset">config now {rs.configured.version}</span>
				{/if}
			{/if}
		</div>
		{#if rs.edited}
			<button class="danger" onclick={reset}>Reset to configured ruleset</button>
		{/if}
	</div>

	{#if !rs.editable}
		<p class="error-text">Read-only: this server can't save ruleset edits.</p>
	{/if}

	<div class="tabs" role="tablist">
		<button role="tab" aria-selected={tab === 'planets'} class:active={tab === 'planets'} onclick={() => (tab = 'planets')}>Planets <span class="badge">{galaxy.planets.length}</span></button>
		<button role="tab" aria-selected={tab === 'factions'} class:active={tab === 'factions'} onclick={() => (tab = 'factions')}>Factions <span class="badge">{galaxy.factions.length}</span></button>
		<button role="tab" aria-selected={tab === 'sectors'} class:active={tab === 'sectors'} onclick={() => (tab = 'sectors')}>Sectors <span class="badge">{galaxy.sectors.length}</span></button>
		<button role="tab" aria-selected={tab === 'biomes'} class:active={tab === 'biomes'} onclick={() => (tab = 'biomes')}>Biomes <span class="badge">{galaxy.biomes.length}</span></button>
		<button role="tab" aria-selected={tab === 'map'} class:active={tab === 'map'} onclick={() => (tab = 'map')}>Map</button>
	</div>

	{#if tab === 'planets'}
		<div class="layout" class:editing={selected !== ''}>
			<div class="map-col">
				<div class="toolbar">
					<div class="legend">
						{#each galaxy.factions as f}
							<span><i style="background: {colors[f.id]}"></i>{f.name}</span>
						{/each}
					</div>
					<span class="spacer"></span>
					{#if rs.editable}<button class="primary" onclick={() => select(NEW)}>Add planet</button>{/if}
				</div>
				<GalaxyMap
					planets={galaxy.planets}
					supplyLines={galaxy.supply_lines}
					{colors}
					{layout}
					{biomeColors}
					sectorNames={sectorName}
					factionNames={factionName}
					selected={selected === NEW ? '' : selected}
					draft={selected ? { id: selected === NEW ? draft.id || NEW : draft.id, position: draft.position } : null}
					draftLinks={selected ? draft.links : null}
					picking={draft.picking}
					onselect={select}
					onpick={pick}
				/>

				<div class="table-wrap list">
					<table>
						<thead><tr><th>Planet</th><th>Sector</th><th>Held by</th><th>Liberation</th></tr></thead>
						<tbody>
							{#each sortedPlanets as p (p.id)}
								<tr class:sel={p.id === selected} onclick={() => select(p.id)}>
									<td><button class="link" onclick={(e) => { e.stopPropagation(); select(p.id); }}>{p.name}</button></td>
									<td>{sectorName[p.sector] ?? p.sector}</td>
									<td><i class="dot" style="background: {colors[p.owner]}"></i>{factionName[p.owner] ?? p.owner}</td>
									<td>{Math.round(p.liberation)}%</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>

			{#if selected && rs.editable}
				{#key `${selected}:${saves}`}
					<PlanetEditor
						{galaxy}
						planet={selected === NEW ? null : planet}
						bind:id={draft.id}
						bind:position={draft.position}
						bind:links={draft.links}
						bind:picking={draft.picking}
						onchanged={changed}
						onclose={close}
					/>
				{/key}
			{/if}
		</div>
	{:else if tab === 'factions'}
		<FactionList {galaxy} {colors} editable={rs.editable} onchanged={(g) => changed(g)} />
	{:else if tab === 'sectors'}
		<div class="sector-tools">
			{#if shape?.mode === 'label'}
				<p>Click the map where {shape.sector.name}'s name should go.</p>
				<button class="small" onclick={() => (shape = null)}>Cancel</button>
			{:else if shape?.mode === 'border'}
				<p>Click the map to add the corners of {shape.sector.name}'s border, in order ({shape.points.length} so far).</p>
				<button class="small" disabled={!shape.points.length} onclick={() => shape?.points.pop()}>Undo corner</button>
				<button class="small primary" disabled={shape.points.length < 3} onclick={finishBorder}>Save border</button>
				<button class="small" onclick={() => (shape = null)}>Cancel</button>
			{:else}
				<p class="muted">Territories are worked out from where each sector's planets are. You can move a sector's name, or draw its border yourself.</p>
			{/if}
		</div>
		<GalaxyMap
			planets={galaxy.planets}
			supplyLines={galaxy.supply_lines}
			{colors}
			{layout}
			{biomeColors}
			sectorNames={sectorName}
			picking={!!shape}
			overlay={shape?.mode === 'border' ? { points: shape.points, closed: shape.points.length >= 3 } : null}
			label="Sector map"
			onselect={() => {}}
			onpick={shapePick}
		/>
		<div class="list">
			<NamedList
				bind:this={sectorList}
				kind="sectors"
				entries={galaxy.sectors}
				usage={usage.sectors}
				autoColors={autoSectorColors}
				colorHelp="The tint of the sector's territory on the map"
				onchanged={(g) => changed(g)}
			>
				{#snippet actions(s)}
					{#if rs.editable}
						<button class="small" disabled={!!shape} onclick={() => (shape = { sector: s, mode: 'label', points: [] })}>Move name</button>
						{#if s.label_position}
							<button class="small" disabled={!!shape} title="Let the server place the name" onclick={() => sectorList?.save(s, { label_position: undefined }, `${s.name}'s name placed automatically`)}>Auto name</button>
						{/if}
						<button class="small" disabled={!!shape} onclick={() => (shape = { sector: s, mode: 'border', points: [] })}>Draw border</button>
						{#if s.border}
							<button class="small" disabled={!!shape} title="Work the territory out from the planets again" onclick={() => sectorList?.save(s, { border: undefined }, `${s.name}'s border is automatic again`)}>Auto border</button>
						{/if}
					{/if}
				{/snippet}
			</NamedList>
		</div>
	{:else if tab === 'biomes'}
		<NamedList kind="biomes" entries={galaxy.biomes} usage={usage.biomes} colorHelp="The outline of the biome's planets on the map" onchanged={(g) => changed(g)} />
	{:else if layout}
		{#key galaxy.ruleset.version}
			<MapEditor {galaxy} {layout} {colors} {biomeColors} sectorNames={sectorName} onchanged={(g) => changed(g)} />
		{/key}
	{:else}
		<p class="muted">Loading…</p>
	{/if}
{:else}
	<p class="muted">Loading…</p>
{/if}

<style>
	.ruleset {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		margin-bottom: 1rem;
	}
	.layout {
		display: grid;
		grid-template-columns: 1fr;
		gap: 1rem;
		align-items: start;
	}
	.layout.editing {
		grid-template-columns: minmax(0, 1fr) 24rem;
	}
	@media (max-width: 1100px) {
		.layout.editing {
			grid-template-columns: 1fr;
		}
	}
	.legend {
		display: flex;
		gap: 1rem;
		flex-wrap: wrap;
		font-size: 0.85rem;
		color: var(--muted);
	}
	.legend i,
	.dot {
		display: inline-block;
		width: 0.7rem;
		height: 0.7rem;
		border-radius: 50%;
		margin-right: 0.35rem;
		vertical-align: -0.05rem;
	}
	.list {
		margin-top: 1rem;
	}
	.sector-tools {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		min-height: 2.2rem;
		margin-bottom: 0.6rem;
	}
	.sector-tools p {
		margin: 0;
		flex: 1;
	}
	.list tr {
		cursor: pointer;
	}
	.list tr:hover td,
	.list tr.sel td {
		background: var(--panel-raised);
	}
</style>
