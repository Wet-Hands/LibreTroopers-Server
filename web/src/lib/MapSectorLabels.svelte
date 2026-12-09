<svelte:options namespace="svg" />

<!-- Sector names, drawn in the layout's style. Part of GalaxyMap's <svg>. -->
<script lang="ts">
	import { cap, term } from './site.svelte.ts';
	import type { MapLayout, MapPlanet, MapStyle, Position } from './types.ts';

	let {
		layout,
		planets,
		colors,
		sectorNames,
		sectorOwner,
		text,
		labelOverride = null
	}: {
		layout: MapLayout;
		planets: MapPlanet[];
		colors: Record<string, string>;
		sectorNames: Record<string, string>;
		sectorOwner: Record<string, string>;
		/** The text size in map units, which keeps it the same on screen. */
		text: number;
		labelOverride?: { id: string; position: Position } | null;
	} = $props();

	let style = $derived<MapStyle>(layout.style ?? 'classic');

	let labels = $derived(
		layout.sectors.map((s, i) => {
			const members = planets.filter((p) => p.sector === s.id && !p.hidden);
			const ctrl = sectorOwner[s.id];
			// The holder's worlds first, then the rest by faction.
			const owners = members.map((p) => p.owner).sort((a, b) => Number(b === ctrl) - Number(a === ctrl) || a.localeCompare(b));
			return {
				id: s.id,
				at: labelOverride?.id === s.id ? labelOverride.position : s.label_position,
				name: sectorNames[s.id] ?? s.id,
				index: i + 1,
				held: owners.filter((o) => o === ctrl).length,
				total: owners.length,
				owners
			};
		})
	);

	// Atlas's bar: one segment per world, colored by who holds it.
	function segments(owners: string[], cx: number, width: number, gap: number) {
		const w = (width - gap * (owners.length - 1)) / owners.length;
		return owners.map((o, k) => ({ x: cx - width / 2 + k * (w + gap), w, color: colors[o] ?? 'var(--muted)' }));
	}
</script>

{#each labels as l (l.id)}
	{#if style === 'atlas'}
		<text class="sector-label atlas" x={l.at.x} y={l.at.y - text * 0.35} dy="0.35em" font-size={text * 1.3} stroke-width={text * 0.3}>{l.name}</text>
		{#if l.total > 0}
			{@const width = text * Math.min(9, 2 + l.total * 1.4)}
			{#each segments(l.owners, l.at.x, width, text * 0.25) as seg, k (k)}
				<rect x={seg.x} y={l.at.y + text * 0.6} width={seg.w} height={text * 0.42} rx={text * 0.21} fill={seg.color} />
			{/each}
		{/if}
	{:else if style === 'tactical'}
		<text class="sector-label tactical-tag" x={l.at.x} y={l.at.y - text * 1.15} font-size={text * 0.62} stroke-width={text * 0.25}
			>{cap(term('sector'))} {String(l.index).padStart(2, '0')} · {l.held}/{l.total} held</text
		>
		<text class="sector-label tactical" x={l.at.x} y={l.at.y} dy="0.35em" font-size={text * 1.35} stroke-width={text * 0.3}>{l.name}</text>
	{:else if style === 'nebula'}
		<text class="sector-label nebula" x={l.at.x} y={l.at.y} dy="0.35em" font-size={text * 1.6} stroke-width={text * 0.3}>{l.name}</text>
	{:else}
		<text class="sector-label" x={l.at.x} y={l.at.y} dy="0.35em" font-size={text * 1.25} stroke-width={text * 0.3}>{l.name}</text>
	{/if}
{/each}

<style>
	.sector-label {
		fill: var(--map-sector-label);
		text-anchor: middle;
		text-transform: var(--sector-label-transform);
		letter-spacing: var(--sector-label-spacing);
		font-family: var(--font-headings);
		font-weight: 600;
		pointer-events: none;
		paint-order: stroke;
		stroke: var(--map-bg);
		stroke-linejoin: round;
	}
	.atlas {
		font-weight: 700;
		letter-spacing: 0.22em;
	}
	.tactical {
		font-weight: 700;
		letter-spacing: 0.06em;
	}
	.tactical-tag {
		fill: var(--muted);
		font-family: var(--font-mono);
		font-weight: 500;
		text-transform: uppercase;
		letter-spacing: 0.12em;
	}
	.nebula {
		font-weight: 500;
		letter-spacing: 0.3em;
		stroke: none;
	}
</style>
