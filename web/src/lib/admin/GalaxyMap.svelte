<script lang="ts">
	import type { AdminPlanet, Position } from '../types.ts';

	let {
		planets,
		supplyLines,
		colors,
		selected = '',
		draft = null,
		draftLinks = null,
		picking = false,
		onselect,
		onpick
	}: {
		planets: AdminPlanet[];
		supplyLines: [string, string][];
		colors: Record<string, string>;
		selected?: string;
		/** Where the planet being edited will be, and its supply lines. */
		draft?: { id: string; position: Position } | null;
		draftLinks?: string[] | null;
		picking?: boolean;
		onselect: (id: string) => void;
		onpick: (p: Position) => void;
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

	function click(e: MouseEvent) {
		if (!picking) return;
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
	aria-label="Galaxy map"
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
			aria-label="{p.name}, held by {p.owner}, {Math.round(p.liberation)}% liberated"
		>
			<circle r={r * 1.9} class="ring" stroke-width={r * 0.25} />
			<circle r={r} fill={colors[p.owner] ?? '#888'} />
			<text y={r * 3.2} font-size={r * 1.6} stroke-width={r * 0.4}>{p.name}</text>
			<title>{p.name} ({p.id}) — {p.owner}, {Math.round(p.liberation)}% liberated</title>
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
