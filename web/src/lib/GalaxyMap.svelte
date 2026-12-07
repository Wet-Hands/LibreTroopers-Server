<script lang="ts">
	import type { MapPlanet, Position } from './types.ts';

	let {
		planets,
		supplyLines,
		colors,
		selected = '',
		draft = null,
		draftLinks = null,
		picking = false,
		arcs = {},
		alerts = [],
		label = 'Galaxy map',
		factionNames = {},
		onselect,
		onpick
	}: {
		planets: MapPlanet[];
		supplyLines: [string, string][];
		colors: Record<string, string>;
		selected?: string;
		/** Where the planet being edited will be, and its supply lines. */
		draft?: { id: string; position: Position } | null;
		draftLinks?: string[] | null;
		picking?: boolean;
		/** Progress rings around planets, such as liberation of enemy worlds: 0 to 100. */
		arcs?: Record<string, { value: number; color: string }>;
		/** Planets to mark as under attack. */
		alerts?: string[];
		label?: string;
		factionNames?: Record<string, string>;
		onselect: (id: string) => void;
		onpick?: (p: Position) => void;
	} = $props();

	let svg: SVGSVGElement;

	let pos = $derived.by(() => {
		const m = new Map(planets.map((p) => [p.id, p.position]));
		if (draft) m.set(draft.id, draft.position);
		return m;
	});

	let box = $derived.by(() => {
		const all = [...pos.values()];
		if (all.length === 0) return { x: -100, y: -100, w: 200, h: 200 };
		const xs = all.map((p) => p.x);
		const ys = all.map((p) => p.y);
		const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
		const pad = Math.max(40, 0.12 * Math.max(x1 - x0, y1 - y0));
		return { x: x0 - pad, y: y0 - pad, w: x1 - x0 + 2 * pad, h: y1 - y0 + 2 * pad };
	});
	let r = $derived(Math.max(box.w, box.h) * 0.018);

	// Supply lines, with the draft's links in place of the edited planet's.
	let lines = $derived.by(() => {
		let ls = supplyLines;
		if (draft && draftLinks) {
			ls = ls.filter(([a, b]) => a !== draft.id && b !== draft.id);
			ls = [...ls, ...draftLinks.map((l) => [draft.id, l] as [string, string])];
		}
		return ls.filter(([a, b]) => pos.has(a) && pos.has(b));
	});

	// An arc from 12 o'clock, clockwise, for value% of a circle of radius rr.
	function arc(value: number, rr: number): string {
		const v = Math.min(99.99, Math.max(0, value)) / 100;
		const a = v * 2 * Math.PI;
		const x = rr * Math.sin(a);
		const y = -rr * Math.cos(a);
		return `M 0 ${-rr} A ${rr} ${rr} 0 ${v > 0.5 ? 1 : 0} 1 ${x} ${y}`;
	}

	function click(e: MouseEvent) {
		if (!picking || !onpick) return;
		const ctm = svg.getScreenCTM();
		if (!ctm) return;
		const pt = new DOMPoint(e.clientX, e.clientY).matrixTransform(ctm.inverse());
		onpick({ x: Math.round(pt.x), y: Math.round(pt.y) });
	}

	function key(e: KeyboardEvent, id: string) {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			onselect(id);
		}
	}
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<svg
	bind:this={svg}
	viewBox="{box.x} {box.y} {box.w} {box.h}"
	class:picking
	onclick={click}
	role="img"
	aria-label={label}
	style="--r: {r}px"
>
	{#each lines as [a, b]}
		{@const pa = pos.get(a)!}
		{@const pb = pos.get(b)!}
		<line x1={pa.x} y1={pa.y} x2={pb.x} y2={pb.y} class:draft={draft && (a === draft.id || b === draft.id)} stroke-width={r * 0.18} />
	{/each}

	{#each planets as p (p.id)}
		{@const at = draft?.id === p.id ? draft.position : p.position}
		<g
			class="planet"
			class:selected={selected === p.id}
			transform="translate({at.x} {at.y})"
			onclick={(e) => {
				if (picking) return;
				e.stopPropagation();
				onselect(p.id);
			}}
			onkeydown={(e) => key(e, p.id)}
			role="button"
			tabindex="0"
			aria-label="{p.name}, held by {factionNames[p.owner] ?? p.owner}, {Math.round(p.liberation)}% liberated{alerts.includes(p.id) ? ', under attack' : ''}"
		>
			<circle r={r * 1.9} class="ring" stroke-width={r * 0.25} />
			{#if alerts.includes(p.id)}
				<circle r={r * 2.6} class="alert" stroke-width={r * 0.2} stroke-dasharray="{r * 0.6} {r * 0.4}" />
			{/if}
			{#if arcs[p.id]}
				<circle r={r * 1.45} class="track" stroke-width={r * 0.32} />
				{#if arcs[p.id].value > 0}
					<path d={arc(arcs[p.id].value, r * 1.45)} stroke={arcs[p.id].color} stroke-width={r * 0.32} class="progress" />
				{/if}
			{/if}
			<circle r={r} fill={colors[p.owner] ?? '#888'} />
			<text y={r * 3.2} font-size={r * 1.6} stroke-width={r * 0.4}>{p.name}</text>
			<title>{p.name}: {factionNames[p.owner] ?? p.owner}, {Math.round(p.liberation)}% liberated{alerts.includes(p.id) ? ', under attack' : ''}</title>
		</g>
	{/each}

	{#if draft && !planets.some((p) => p.id === draft.id)}
		<g class="planet selected new" transform="translate({draft.position.x} {draft.position.y})">
			<circle r={r * 1.9} class="ring" stroke-width={r * 0.25} />
			<circle r={r} />
			<text y={r * 3.2} font-size={r * 1.6} stroke-width={r * 0.4}>{draft.id || 'new planet'}</text>
		</g>
	{/if}
</svg>

<style>
	svg {
		width: 100%;
		height: auto;
		max-height: 70vh;
		aspect-ratio: 4 / 3;
		background: radial-gradient(ellipse at center, #121a26 0%, #0b0e14 75%);
		border: 1px solid var(--line);
		border-radius: 10px;
		display: block;
	}
	svg.picking {
		cursor: crosshair;
		outline: 2px dashed var(--accent);
		outline-offset: -2px;
	}
	line {
		stroke: #3a4a60;
	}
	line.draft {
		stroke: var(--accent);
		stroke-dasharray: 4 3;
	}
	.planet {
		cursor: pointer;
		outline: none;
	}
	svg.picking .planet {
		cursor: crosshair;
	}
	.ring {
		fill: none;
		stroke: transparent;
	}
	.planet:hover .ring,
	.planet:focus-visible .ring {
		stroke: #ffffff55;
	}
	.planet.selected .ring {
		stroke: var(--accent);
	}
	.track {
		fill: none;
		stroke: #ffffff1f;
	}
	.progress {
		fill: none;
		stroke-linecap: round;
	}
	.alert {
		fill: none;
		stroke: var(--bad, #ff6b6b);
		animation: pulse 2s ease-in-out infinite;
	}
	@keyframes pulse {
		50% {
			opacity: 0.35;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.alert {
			animation: none;
		}
	}
	.planet.new circle:not(.ring) {
		fill: none;
		stroke: var(--accent);
		stroke-dasharray: 3 2;
	}
	text {
		fill: var(--text);
		text-anchor: middle;
		pointer-events: none;
		paint-order: stroke;
		stroke: #0b0e14;
	}
</style>
