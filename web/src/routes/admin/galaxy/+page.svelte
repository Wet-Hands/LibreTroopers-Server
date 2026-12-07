<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/admin/api.ts';
	import { factionColors } from '#lib/admin/colors.ts';
	import { act } from '#lib/admin/format.ts';
	import GalaxyMap from '#lib/admin/GalaxyMap.svelte';
	import NamedList from '#lib/admin/NamedList.svelte';
	import PlanetEditor from '#lib/admin/PlanetEditor.svelte';
	import { refreshOverview } from '#lib/admin/state.svelte.ts';
	import type { AdminGalaxy, Position } from '#lib/admin/types.ts';

	const NEW = '\u0000new';

	let galaxy = $state<AdminGalaxy | null>(null);
	let tab = $state<'planets' | 'sectors' | 'biomes'>('planets');
	let selected = $state('');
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
			!confirm(
				`Throw away every edit made in this panel and go back to the configured ruleset ${galaxy.ruleset.configured.version}? Planets that only exist in the edited copy are retired.`
			)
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
				<span class="badge accent">edited in this panel</span>
				<div class="muted small">
					Based on {rs.base?.version ?? rs.configured.version}.
					{#if rs.configured_changed}
						<span class="warn">The configured ruleset has changed since ({rs.configured.version}); reset to use it.</span>
					{/if}
				</div>
			{/if}
			<div class="muted small">
				Every change saves a new ruleset version, which launchers download the next time they join.
			</div>
		</div>
		{#if rs.edited}
			<button class="danger" onclick={reset}>Reset to configured ruleset</button>
		{/if}
	</div>

	{#if !rs.editable}
		<p class="error-text">This server can't save ruleset edits, so the galaxy is read-only here.</p>
	{/if}

	<div class="tabs" role="tablist">
		<button role="tab" aria-selected={tab === 'planets'} class:active={tab === 'planets'} onclick={() => (tab = 'planets')}>Planets <span class="badge">{galaxy.planets.length}</span></button>
		<button role="tab" aria-selected={tab === 'sectors'} class:active={tab === 'sectors'} onclick={() => (tab = 'sectors')}>Sectors <span class="badge">{galaxy.sectors.length}</span></button>
		<button role="tab" aria-selected={tab === 'biomes'} class:active={tab === 'biomes'} onclick={() => (tab = 'biomes')}>Biomes <span class="badge">{galaxy.biomes.length}</span></button>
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
					selected={selected === NEW ? '' : selected}
					draft={selected ? { id: selected === NEW ? draft.id || NEW : draft.id, position: draft.position } : null}
					draftLinks={selected ? draft.links : null}
					picking={draft.picking}
					onselect={select}
					onpick={pick}
				/>
				{#if draft.picking}<p class="muted small">Click the map where the planet should be.</p>{/if}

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
				{#key selected}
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
	{:else if tab === 'sectors'}
		<NamedList kind="sectors" entries={galaxy.sectors} usage={usage.sectors} onchanged={(g) => changed(g)} />
	{:else}
		<NamedList kind="biomes" entries={galaxy.biomes} usage={usage.biomes} onchanged={(g) => changed(g)} />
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
	.small {
		font-size: 0.85rem;
	}
	.warn {
		color: var(--warn);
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
	.list tr {
		cursor: pointer;
	}
	.list tr:hover td,
	.list tr.sel td {
		background: var(--panel-raised);
	}
</style>
