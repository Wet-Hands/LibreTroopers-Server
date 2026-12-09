<svelte:options namespace="svg" />

<!--
	The sectors' territories, drawn in the layout's style, and whatever the
	style adds to the background. Part of GalaxyMap's <svg>.
-->
<script lang="ts">
	import { ringsPath } from './mapLayout.ts';
	import type { MapLayout, MapPlanet } from './types.ts';

	let {
		layout,
		planets,
		colors,
		sectorOwner,
		ours = '',
		unit,
		show = true
	}: {
		layout: MapLayout;
		planets: MapPlanet[];
		colors: Record<string, string>;
		/** The faction holding most of each sector's planets. */
		sectorOwner: Record<string, string>;
		/** The players' faction, whose front lines atlas draws. */
		ours?: string;
		/** The size planets are measured in, in map units. */
		unit: number;
		/** Whether the sectors layer is on; the background shows anyway. */
		show?: boolean;
	} = $props();

	const uid = $props.id();
	let style = $derived(layout.style ?? 'classic');
	let shaped = $derived((layout.territory_rounding ?? 0) > 0 || (layout.territory_gap ?? 0) > 0);
	let b = $derived(layout.bounds);

	let byId = $derived(new Map(planets.map((p) => [p.id, p])));
	const owner = (id: string) => byId.get(id)?.owner ?? '';
	const fill = (faction: string | undefined) => (faction && colors[faction]) || 'var(--muted)';
	// Factions get pattern and gradient ids by index, as ids can't hold any text.
	let factions = $derived(Object.keys(colors));
	const paint = (kind: string, faction: string) => `url(#${uid}-${kind}-${factions.indexOf(faction)})`;

	let sectors = $derived(
		layout.sectors.map((s) => ({
			id: s.id,
			outline: ringsPath(s.outline ?? []),
			color: fill(sectorOwner[s.id]),
			areas: (s.areas ?? []).map((a) => ({ planet: a.planet, d: ringsPath(a.rings), owner: owner(a.planet) }))
		}))
	);

	// Classic, as it always was: each planet's cell, and the borders.
	const cellsPath = (cells: [number, number][][]) => cells.map((c) => 'M' + c.map(([x, y]) => `${x} ${y}`).join('L') + 'Z').join('');
	let bordersPath = $derived(layout.sectors.flatMap((s) => s.borders.map(([a, b, c, d]) => `M${a} ${b}L${c} ${d}`)).join(''));

	// Atlas: seams between a sector's planets, and front lines where the
	// players' worlds meet anyone else's.
	let sectorOf = $derived(new Map(planets.map((p) => [p.id, p.sector ?? ''])));
	const linePath = (es: { line: [number, number, number, number] }[]) => es.map(({ line: [a, b, c, d] }) => `M${a} ${b}L${c} ${d}`).join('');
	let seams = $derived.by(() => {
		const out: Record<string, string> = {};
		for (const s of layout.sectors) {
			out[s.id] = linePath((layout.planet_edges ?? []).filter((e) => sectorOf.get(e.planets[0]) === s.id && sectorOf.get(e.planets[1]) === s.id));
		}
		return out;
	});
	let fronts = $derived(
		ours ? linePath((layout.planet_edges ?? []).filter((e) => (owner(e.planets[0]) === ours) !== (owner(e.planets[1]) === ours) && byId.has(e.planets[0]) && byId.has(e.planets[1]))) : ''
	);

	// Nebula: a fixed scatter of stars, the same on every visit.
	let stars = $derived.by(() => {
		let seed = 1234567;
		const rand = () => {
			seed = (seed * 16807) % 2147483647;
			return seed / 2147483647;
		};
		const n = Math.round(Math.min(400, Math.max(80, (b.width * b.height) / (unit * unit * 6))));
		return Array.from({ length: n }, () => ({
			x: b.x + rand() * b.width,
			y: b.y + rand() * b.height,
			r: unit * (0.03 + 0.07 * rand() ** 3),
			o: 0.25 + 0.6 * rand()
		}));
	});
</script>

{#if style === 'tactical'}
	<defs>
		<pattern id="{uid}-dots" width={unit * 1.5} height={unit * 1.5} x={b.x} y={b.y} patternUnits="userSpaceOnUse">
			<circle cx={unit * 0.75} cy={unit * 0.75} r={unit * 0.055} class="dot" />
		</pattern>
		<radialGradient id="{uid}-vignette" cx="50%" cy="45%" r="70%">
			<stop offset="0" stop-color="#000" stop-opacity="0" />
			<stop offset="1" stop-color="#000" stop-opacity="0.55" />
		</radialGradient>
		<filter id="{uid}-glow" x="-20%" y="-20%" width="140%" height="140%">
			<feGaussianBlur stdDeviation={unit * 0.27} result="blur" />
			<feMerge><feMergeNode in="blur" /><feMergeNode in="SourceGraphic" /></feMerge>
		</filter>
		{#each factions as f, i (f)}
			<pattern id="{uid}-hatch-{i}" width={unit * 0.5} height={unit * 0.5} patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
				<rect width={unit * 0.16} height={unit * 0.5} fill={colors[f]} fill-opacity="0.55" />
			</pattern>
		{/each}
	</defs>
	<rect x={b.x} y={b.y} width={b.width} height={b.height} fill="url(#{uid}-dots)" />
	<rect x={b.x} y={b.y} width={b.width} height={b.height} fill="url(#{uid}-vignette)" />
	{#if show}
		<g class="tactical">
			{#each sectors as s (s.id)}
				<path d={s.outline} fill-rule="evenodd" class="fill" style="fill: {s.color}" />
				{#each s.areas.filter((a) => a.owner && a.owner !== sectorOwner[s.id]) as a (a.planet)}
					<path d={a.d} fill-rule="evenodd" fill={paint('hatch', a.owner)} />
					<path d={a.d} fill-rule="evenodd" class="held" style="stroke: {fill(a.owner)}" />
				{/each}
				<path d={s.outline} class="edge" style="stroke: {s.color}" filter="url(#{uid}-glow)" />
			{/each}
		</g>
	{/if}
{:else if style === 'nebula'}
	<defs>
		<filter id="{uid}-soft" x="-10%" y="-10%" width="120%" height="120%">
			<feGaussianBlur stdDeviation={layout.territory_radius * 0.08} />
		</filter>
		{#each factions as f, i (f)}
			<radialGradient id="{uid}-cloud-{i}">
				<stop offset="0" stop-color={colors[f]} style="stop-opacity: min(1, calc(var(--map-territory) * 1.25))" />
				<stop offset="0.45" stop-color={colors[f]} style="stop-opacity: calc(var(--map-territory) * 0.53)" />
				<stop offset="1" stop-color={colors[f]} stop-opacity="0" />
			</radialGradient>
		{/each}
		{#each sectors as s, i (s.id)}
			<clipPath id="{uid}-clip-{i}"><path d={s.outline} clip-rule="evenodd" /></clipPath>
		{/each}
	</defs>
	<g class="stars" aria-hidden="true">
		{#each stars as st, i (i)}
			<circle cx={st.x} cy={st.y} r={st.r} opacity={st.o} />
		{/each}
	</g>
	{#if show}
		<g class="nebula">
			{#each sectors as s, i (s.id)}
				<g filter="url(#{uid}-soft)">
					<g clip-path="url(#{uid}-clip-{i})">
						<path d={s.outline} fill-rule="evenodd" class="base" style="fill: {s.color}" />
						{#each s.areas as a (a.planet)}
							{@const p = byId.get(a.planet)}
							{#if p}
								<circle cx={p.position.x} cy={p.position.y} r={layout.territory_radius * 1.15} fill={paint('cloud', a.owner)} />
							{/if}
						{/each}
					</g>
				</g>
				<path d={s.outline} class="edge" />
			{/each}
		</g>
	{/if}
{:else if style === 'atlas'}
	<defs>
		{#each sectors as s, i (s.id)}
			<clipPath id="{uid}-clip-{i}"><path d={s.outline} clip-rule="evenodd" /></clipPath>
		{/each}
	</defs>
	{#if show}
		<g class="atlas">
			{#each sectors as s, i (s.id)}
				{#each s.areas as a (a.planet)}
					<path d={a.d} fill-rule="evenodd" class="area" style="fill: {fill(a.owner)}" />
				{/each}
				<g clip-path="url(#{uid}-clip-{i})">
					<path d={seams[s.id]} class="seam" />
					<path d={s.outline} class="band" style="stroke: {s.color}" stroke-width={unit * 1.4} />
				</g>
				<path d={s.outline} class="edge" style="stroke: {s.color}" />
			{/each}
			{#if fronts}
				<path d={fronts} class="front-glow" stroke-width={unit * 0.6} />
				<path d={fronts} class="front" />
			{/if}
		</g>
	{/if}
{:else if show}
	{#if shaped}
		<g class="territories">
			{#each sectors as s (s.id)}
				<path d={s.outline} fill-rule="evenodd" style="fill: {s.color}; stroke: {s.color}" />
			{/each}
		</g>
		<path class="borders" d={sectors.map((s) => s.outline).join('')} />
	{:else}
		<g class="territories">
			{#each layout.sectors as s (s.id)}
				<path d={cellsPath(s.cells)} style="fill: {fill(sectorOwner[s.id])}; stroke: {fill(sectorOwner[s.id])}" />
			{/each}
		</g>
		<path class="borders" d={bordersPath} />
	{/if}
{/if}

<style>
	path,
	circle,
	rect {
		vector-effect: non-scaling-stroke;
	}
	.territories {
		opacity: var(--map-territory);
	}
	.territories path {
		stroke-width: 1px;
	}
	.borders {
		fill: none;
		stroke: var(--map-border);
		stroke-width: 1.2px;
	}

	.atlas .area {
		fill-opacity: var(--map-territory);
	}
	.atlas .seam {
		fill: none;
		stroke: color-mix(in srgb, var(--text) 12%, transparent);
		stroke-width: 1px;
		stroke-dasharray: 3 3;
	}
	.atlas .band {
		fill: none;
		stroke-opacity: 0.32;
		vector-effect: none;
	}
	.atlas .edge {
		fill: none;
		stroke-width: 1.6px;
	}
	.front-glow {
		fill: none;
		stroke: var(--map-front);
		stroke-opacity: 0.25;
		stroke-linecap: round;
		vector-effect: none;
	}
	.front {
		fill: none;
		stroke: var(--map-front);
		stroke-width: 2px;
		stroke-dasharray: 8 5;
		stroke-linecap: round;
	}

	.dot {
		fill: color-mix(in srgb, var(--muted) 55%, transparent);
	}
	.tactical .fill {
		fill-opacity: var(--map-territory);
	}
	.tactical .held {
		fill: none;
		stroke-width: 1px;
		stroke-dasharray: 3 3;
	}
	.tactical .edge {
		fill: none;
		stroke-width: 2px;
	}

	.stars circle {
		fill: #fff;
	}
	.nebula .base {
		fill-opacity: calc(var(--map-territory) * 0.17);
	}
	.nebula .edge {
		fill: none;
		stroke: var(--map-border);
		stroke-width: 1.2px;
		stroke-dasharray: 1 4;
		stroke-linecap: round;
	}
</style>
