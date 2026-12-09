<script lang="ts">
	import MapSectorLabels from './MapSectorLabels.svelte';
	import MapTerritories from './MapTerritories.svelte';
	import { word } from './site.svelte.ts';
	import type { MapLayers, MapLayout, MapPlanet, MapRect, MapStyle, Position } from './types.ts';

	const DEFAULT_LAYERS: MapLayers = { sectors: true, sector_labels: true, supply_lines: true, planet_labels: true, liberation: true, grid: false };

	let {
		planets,
		supplyLines,
		colors,
		layout = null,
		layers,
		biomeColors = {},
		sectorNames = {},
		selected = '',
		draft = null,
		draftLinks = null,
		picking = false,
		arcs = {},
		alerts = [],
		targets = [],
		ours = '',
		label = 'Galaxy map',
		factionNames = {},
		overlay = null,
		labelOverride = null,
		onselect,
		onpick,
		onview
	}: {
		planets: MapPlanet[];
		supplyLines: [string, string][];
		colors: Record<string, string>;
		/** How to draw the map. Without it the map fits the planets. */
		layout?: MapLayout | null;
		/** Which layers show; the layout's defaults if left out. */
		layers?: MapLayers;
		biomeColors?: Record<string, string>;
		sectorNames?: Record<string, string>;
		selected?: string;
		/** Where the planet being edited will be, and its supply lines. */
		draft?: { id: string; position: Position } | null;
		draftLinks?: string[] | null;
		picking?: boolean;
		/** Progress rings around planets, such as liberation of enemy worlds: 0 to 100. */
		arcs?: Record<string, { value: number; color: string }>;
		/** Planets to mark as under attack. */
		alerts?: string[];
		/** Planets the players can attack now, which some styles mark. */
		targets?: string[];
		/** The players' faction, for the front lines some styles draw. */
		ours?: string;
		label?: string;
		factionNames?: Record<string, string>;
		/** A shape being drawn, such as a sector border. */
		overlay?: { points: Position[]; closed: boolean } | null;
		/** A sector label being moved, shown at its new place. */
		labelOverride?: { id: string; position: Position } | null;
		onselect: (id: string) => void;
		onpick?: (p: Position) => void;
		/** Told where the map is looking whenever that changes. */
		onview?: (v: { center: Position; zoom: number; area: MapRect }) => void;
	} = $props();

	let svg = $state<SVGSVGElement>();

	let shown = $derived(layers ?? layout?.layers ?? DEFAULT_LAYERS);
	let style = $derived<MapStyle>(layout?.style ?? 'classic');
	const uid = $props.id();

	let pos = $derived.by(() => {
		const m = new Map(planets.map((p) => [p.id, p.position]));
		if (draft) m.set(draft.id, draft.position);
		return m;
	});

	// The area the map covers: the layout's, or the planets with a margin.
	let bounds = $derived.by((): MapRect => {
		if (layout) return layout.bounds;
		const all = [...pos.values()];
		if (all.length === 0) return { x: -100, y: -100, width: 200, height: 200 };
		const xs = all.map((p) => p.x);
		const ys = all.map((p) => p.y);
		const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
		const pad = Math.max(40, 0.12 * Math.max(x1 - x0, y1 - y0));
		return { x: x0 - pad, y: y0 - pad, width: x1 - x0 + 2 * pad, height: y1 - y0 + 2 * pad };
	});
	// The size planets and labels are measured in.
	let unit = $derived(Math.max(bounds.width, bounds.height) * 0.018);
	let scale = $derived(layout?.planet_scale ?? 1);
	let maxZoom = $derived(layout?.max_zoom ?? 6);

	// --- Zoom and pan ---------------------------------------------------

	let view = $state({ cx: 0, cy: 0, zoom: 1 });
	let startView = $derived.by(() => {
		const v = layout?.view;
		return v
			? { cx: v.center.x, cy: v.center.y, zoom: v.zoom }
			: { cx: bounds.x + bounds.width / 2, cy: bounds.y + bounds.height / 2, zoom: 1 };
	});
	// Start again whenever the bounds or the starting view change.
	let viewKey = $derived(JSON.stringify([bounds, startView]));
	let lastKey = '';
	$effect(() => {
		if (viewKey !== lastKey) {
			lastKey = viewKey;
			setView(startView.cx, startView.cy, startView.zoom);
		}
	});

	function setView(cx: number, cy: number, zoom: number) {
		zoom = Math.min(Math.max(zoom, 1), maxZoom);
		const hw = bounds.width / zoom / 2;
		const hh = bounds.height / zoom / 2;
		view = {
			zoom,
			cx: Math.min(Math.max(cx, bounds.x + hw), bounds.x + bounds.width - hw),
			cy: Math.min(Math.max(cy, bounds.y + hh), bounds.y + bounds.height - hh)
		};
	}

	/** Zooms so that world point p stays where it is on screen. */
	function zoomAt(p: Position, zoom: number) {
		zoom = Math.min(Math.max(zoom, 1), maxZoom);
		const k = view.zoom / zoom;
		setView(p.x - (p.x - view.cx) * k, p.y - (p.y - view.cy) * k, zoom);
	}

	let box = $derived({ w: bounds.width / view.zoom, h: bounds.height / view.zoom });
	$effect(() => {
		onview?.({
			center: { x: view.cx, y: view.cy },
			zoom: view.zoom,
			area: { x: view.cx - box.w / 2, y: view.cy - box.h / 2, width: box.w, height: box.h }
		});
	});
	let viewBox = $derived(`${view.cx - box.w / 2} ${view.cy - box.h / 2} ${box.w} ${box.h}`);
	// Text keeps its size on screen as the map zooms.
	let text = $derived(unit / view.zoom);

	function toWorld(clientX: number, clientY: number): Position | null {
		const ctm = svg?.getScreenCTM();
		if (!ctm) return null;
		const pt = new DOMPoint(clientX, clientY).matrixTransform(ctm.inverse());
		return { x: pt.x, y: pt.y };
	}

	const pointers = new Map<number, { x: number; y: number }>();
	let gesture: { x: number; y: number; cx: number; cy: number; zoom: number; dist: number; perPx: number } | null = null;
	let moved = false;
	let dragging = $state(false);

	function pointerdown(e: PointerEvent) {
		if (e.pointerType === 'mouse' && e.button !== 0) return;
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		const ctm = svg?.getScreenCTM();
		const pts = [...pointers.values()];
		const mid = { x: pts.reduce((s, p) => s + p.x, 0) / pts.length, y: pts.reduce((s, p) => s + p.y, 0) / pts.length };
		const dist = pts.length > 1 ? Math.hypot(pts[0].x - pts[1].x, pts[0].y - pts[1].y) : 0;
		gesture = { ...mid, cx: view.cx, cy: view.cy, zoom: view.zoom, dist, perPx: ctm ? 1 / ctm.a : 1 };
		if (pointers.size === 1) moved = false;
	}

	function pointermove(e: PointerEvent) {
		if (!pointers.has(e.pointerId) || !gesture) return;
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		const pts = [...pointers.values()];
		if (pts.length === 1) {
			const dx = e.clientX - gesture.x;
			const dy = e.clientY - gesture.y;
			if (!moved && Math.hypot(dx, dy) < 5) return;
			if (!moved) {
				moved = true;
				dragging = true;
				svg?.setPointerCapture(e.pointerId);
			}
			setView(gesture.cx - dx * gesture.perPx, gesture.cy - dy * gesture.perPx, view.zoom);
		} else if (pts.length === 2 && gesture.dist > 0) {
			moved = true;
			const dist = Math.hypot(pts[0].x - pts[1].x, pts[0].y - pts[1].y);
			const mid = toWorld((pts[0].x + pts[1].x) / 2, (pts[0].y + pts[1].y) / 2);
			if (mid) zoomAt(mid, gesture.zoom * (dist / gesture.dist));
		}
	}

	function pointerup(e: PointerEvent) {
		pointers.delete(e.pointerId);
		if (pointers.size === 0) {
			gesture = null;
			dragging = false;
		} else {
			// Carry on panning with the finger that's left.
			const [p] = [...pointers.values()];
			const ctm = svg?.getScreenCTM();
			gesture = { x: p.x, y: p.y, cx: view.cx, cy: view.cy, zoom: view.zoom, dist: 0, perPx: ctm ? 1 / ctm.a : 1 };
		}
	}

	// Ctrl + scroll (and trackpad pinches, which browsers send that way)
	// zooms; plain scrolling still scrolls the page.
	$effect(() => {
		const el = svg;
		if (!el) return;
		const wheel = (e: WheelEvent) => {
			if (!e.ctrlKey && !e.metaKey) return;
			e.preventDefault();
			const p = toWorld(e.clientX, e.clientY);
			if (p) zoomAt(p, view.zoom * Math.exp(-e.deltaY * 0.01));
		};
		el.addEventListener('wheel', wheel, { passive: false });
		return () => el.removeEventListener('wheel', wheel);
	});

	function click(e: MouseEvent) {
		if (moved) {
			moved = false;
			return;
		}
		if (!picking || !onpick) return;
		const p = toWorld(e.clientX, e.clientY);
		if (p) onpick({ x: Math.round(p.x), y: Math.round(p.y) });
	}

	function planetClick(e: MouseEvent, id: string) {
		if (picking) return;
		e.stopPropagation();
		if (moved) {
			moved = false;
			return;
		}
		onselect(id);
	}

	function key(e: KeyboardEvent, id: string) {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			onselect(id);
		}
	}

	// --- Drawing ---------------------------------------------------------

	// Supply lines, with the draft's links in place of the edited planet's.
	let lines = $derived.by(() => {
		let ls = supplyLines;
		if (draft && draftLinks) {
			ls = ls.filter(([a, b]) => a !== draft.id && b !== draft.id);
			ls = [...ls, ...draftLinks.map((l) => [draft.id, l] as [string, string])];
		}
		return ls.filter(([a, b]) => pos.has(a) && pos.has(b));
	});

	// The layout's colors, or the website theme's.
	let mapStyle = $derived.by(() => {
		const c = layout?.colors ?? {};
		const vars: [string, string | undefined][] = [
			['--map-bg', layout?.background.color],
			['--map-supply', c.supply_lines],
			['--map-border', c.borders],
			['--map-sector-label', c.sector_labels],
			['--map-attack', c.attack],
			['--map-selection', c.selection],
			['--map-territory', typeof layout?.territory_opacity === 'number' ? String(layout.territory_opacity) : undefined]
		];
		return vars
			.filter(([, v]) => v)
			.map(([k, v]) => `${k}: ${v}`)
			.join('; ');
	});

	// Each sector takes the color of the faction holding most of its
	// planets; with a tie it has none. The server works out the war state's
	// sector owners the same way (sectorOwners in internal/api).
	let sectorOwner = $derived.by(() => {
		const counts = new Map<string, Map<string, number>>();
		for (const p of planets) {
			if (p.hidden || !p.sector) continue;
			const byOwner = counts.get(p.sector) ?? new Map<string, number>();
			byOwner.set(p.owner, (byOwner.get(p.owner) ?? 0) + 1);
			counts.set(p.sector, byOwner);
		}
		const out: Record<string, string> = {};
		for (const [sector, byOwner] of counts) {
			const sorted = [...byOwner].sort((a, b) => b[1] - a[1]);
			if (sorted.length === 1 || sorted[0][1] > sorted[1][1]) out[sector] = sorted[0][0];
		}
		return out;
	});
	let targetSet = $derived(new Set(targets));

	let gridLines = $derived.by(() => {
		const sp = layout?.grid_spacing ?? 0;
		if (!sp || !shown.grid) return [];
		const out: { x1: number; y1: number; x2: number; y2: number }[] = [];
		const b = bounds;
		if (b.width / sp > 400 || b.height / sp > 400) return out;
		for (let x = Math.ceil(b.x / sp) * sp; x <= b.x + b.width; x += sp) out.push({ x1: x, y1: b.y, x2: x, y2: b.y + b.height });
		for (let y = Math.ceil(b.y / sp) * sp; y <= b.y + b.height; y += sp) out.push({ x1: b.x, y1: y, x2: b.x + b.width, y2: y });
		return out;
	});

	function radius(p: MapPlanet) {
		return unit * scale * (p.size ?? 1);
	}

	// An arc from 12 o'clock, clockwise, for value% of a circle of radius rr.
	function arc(value: number, rr: number): string {
		const v = Math.min(99.99, Math.max(0, value)) / 100;
		const a = v * 2 * Math.PI;
		return `M 0 ${-rr} A ${rr} ${rr} 0 ${v > 0.5 ? 1 : 0} 1 ${rr * Math.sin(a)} ${-rr * Math.cos(a)}`;
	}
</script>

<div class="galaxy-map {style}" style={mapStyle}>
	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
	<svg
		bind:this={svg}
		{viewBox}
		class:picking
		class:dragging
		class:zoomed={view.zoom > 1}
		style="aspect-ratio: {bounds.width} / {bounds.height}"
		onclick={click}
		onpointerdown={pointerdown}
		onpointermove={pointermove}
		onpointerup={pointerup}
		onpointercancel={pointerup}
		role="img"
		aria-label={label}
	>
		<rect class="bg" x={bounds.x} y={bounds.y} width={bounds.width} height={bounds.height} fill="var(--map-bg)" />
		{#if layout?.background.image_url}
			<image
				href={layout.background.image_url}
				x={bounds.x}
				y={bounds.y}
				width={bounds.width}
				height={bounds.height}
				preserveAspectRatio="xMidYMid slice"
				opacity={layout.background.image_opacity}
			/>
		{/if}
		{#each gridLines as g}
			<line class="grid" {...g} />
		{/each}

		{#if layout}
			<MapTerritories {layout} {planets} {colors} {sectorOwner} {ours} unit={unit * scale} show={shown.sectors} />
		{/if}
		{#if style === 'nebula'}
			<defs>
				<filter id="{uid}-core" x="-100%" y="-100%" width="300%" height="300%">
					<feGaussianBlur stdDeviation={unit * scale * 0.3} />
				</filter>
			</defs>
		{/if}

		{#if shown.supply_lines || draft}
			{#each lines as [a, b]}
				{@const pa = pos.get(a)!}
				{@const pb = pos.get(b)!}
				{@const isDraft = !!draft && (a === draft.id || b === draft.id)}
				{#if shown.supply_lines || isDraft}
					<line class="supply" x1={pa.x} y1={pa.y} x2={pb.x} y2={pb.y} class:draft={isDraft} />
				{/if}
			{/each}
		{/if}

		{#if layout && shown.sector_labels}
			<MapSectorLabels {layout} {planets} {colors} {sectorNames} {sectorOwner} {text} {labelOverride} />
		{/if}

		{#each planets as p (p.id)}
			{@const at = draft?.id === p.id ? draft.position : p.position}
			{@const r = radius(p)}
			<g
				class="planet"
				class:selected={selected === p.id}
				class:hidden={p.hidden}
				transform="translate({at.x} {at.y})"
				onclick={(e) => planetClick(e, p.id)}
				onkeydown={(e) => key(e, p.id)}
				role="button"
				tabindex="0"
				aria-label="{p.name}, held by {factionNames[p.owner] ?? p.owner}, {Math.round(p.liberation)}% {word('liberated')}{alerts.includes(p.id) ? `, ${word('under_attack')}` : ''}"
			>
				<circle r={r * 1.9} class="ring" stroke-width={r * 0.25} />
				{#if targetSet.has(p.id) && style === 'atlas'}
					<circle r={r * 2.15} class="target" />
				{:else if targetSet.has(p.id) && style === 'tactical'}
					<path d="M{-r * 2.3} 0h{r * 0.7}M{r * 2.3} 0h{-r * 0.7}M0 {-r * 2.3}v{r * 0.7}M0 {r * 2.3}v{-r * 0.7}" class="target" />
				{/if}
				{#if alerts.includes(p.id)}
					<circle r={r * 2.6} class="alert" stroke-width={r * 0.2} stroke-dasharray="{r * 0.6} {r * 0.4}" />
				{/if}
				{#if shown.liberation && arcs[p.id]}
					<circle r={r * 1.45} class="track" stroke-width={r * 0.32} />
					{#if arcs[p.id].value > 0}
						<path d={arc(arcs[p.id].value, r * 1.45)} stroke={arcs[p.id].color} stroke-width={r * 0.32} class="progress" />
					{/if}
				{/if}
				{#if style === 'tactical'}
					<circle r={r * 1.05} class="body" fill="var(--map-bg)" stroke={colors[p.owner] ?? '#888'} stroke-width={r * 0.2} />
					<circle r={r * 0.45} fill={colors[p.owner] ?? '#888'} />
				{:else if style === 'nebula'}
					<circle r={r * 0.9} class="body" fill={colors[p.owner] ?? '#888'} filter="url(#{uid}-core)" />
					<circle r={r * 0.55} fill="#fff" />
					<circle r={r * 0.55} fill={colors[p.owner] ?? '#888'} fill-opacity="0.45" />
				{:else}
					{@const ring = p.biome ? biomeColors[p.biome] : undefined}
					<circle
						r={r}
						class="body"
						fill={colors[p.owner] ?? '#888'}
						stroke={ring ?? (style === 'atlas' ? 'var(--map-bg)' : undefined)}
						stroke-width={ring ? r * 0.28 : style === 'atlas' ? r * 0.3 : 0}
					/>
				{/if}
				{#if shown.planet_labels || selected === p.id}
					{@const size = style === 'tactical' ? 0.95 : style === 'atlas' ? 1.3 : 1.45}
					<text class="planet-label" y={r * 1.3 + text * (style === 'classic' ? 1.35 : 1.6)} font-size={text * size} stroke-width={text * 0.35}>{p.name}</text>
				{/if}
				<title>{p.name}: {factionNames[p.owner] ?? p.owner}, {Math.round(p.liberation)}% {word('liberated')}{alerts.includes(p.id) ? `, ${word('under_attack')}` : ''}{p.hidden ? ' (hidden)' : ''}</title>
			</g>
		{/each}

		{#if draft && !planets.some((p) => p.id === draft.id)}
			<g class="planet selected new" transform="translate({draft.position.x} {draft.position.y})">
				<circle r={unit * scale * 1.9} class="ring" stroke-width={unit * scale * 0.25} />
				<circle r={unit * scale} class="body" />
				<text class="planet-label" y={unit * scale * 1.3 + text * 1.35} font-size={text * 1.45} stroke-width={text * 0.35}>{draft.id || 'new planet'}</text>
			</g>
		{/if}

		{#if overlay && overlay.points.length}
			{@const pts = overlay.points.map((p) => `${p.x},${p.y}`).join(' ')}
			{#if overlay.closed}
				<polygon class="overlay" points={pts} />
			{:else}
				<polyline class="overlay" points={pts} />
			{/if}
			{#each overlay.points as p}
				<circle class="overlay-point" cx={p.x} cy={p.y} r={text * 0.45} />
			{/each}
		{/if}
	</svg>

	<div class="controls">
		<button type="button" onclick={() => setView(view.cx, view.cy, view.zoom * 1.5)} disabled={view.zoom >= maxZoom} aria-label="Zoom in" title="Zoom in (or Ctrl + scroll)">+</button>
		<button type="button" onclick={() => setView(view.cx, view.cy, view.zoom / 1.5)} disabled={view.zoom <= 1} aria-label="Zoom out" title="Zoom out">−</button>
		<button type="button" onclick={() => setView(startView.cx, startView.cy, startView.zoom)} aria-label="Reset view" title="Back to the starting view">⟲</button>
	</div>
</div>

<style>
	.galaxy-map {
		position: relative;
		--map-bg: var(--bg);
		--map-supply: color-mix(in srgb, var(--muted) 45%, var(--bg));
		--map-border: color-mix(in srgb, var(--text) 25%, transparent);
		--map-sector-label: color-mix(in srgb, var(--text) 50%, transparent);
		--map-attack: var(--bad);
		--map-front: var(--warn);
		--map-selection: var(--accent);
		--map-territory: 0.17;
	}
	/* Each style's own defaults; the layout's colors still win. */
	.galaxy-map.atlas {
		--map-supply: color-mix(in srgb, var(--text) 35%, transparent);
		--map-sector-label: color-mix(in srgb, var(--text) 85%, transparent);
	}
	.galaxy-map.tactical {
		--map-supply: color-mix(in srgb, var(--accent) 45%, var(--muted));
		--map-sector-label: var(--text);
	}
	.galaxy-map.nebula {
		--map-supply: color-mix(in srgb, #fff 40%, transparent);
		--map-border: color-mix(in srgb, #fff 35%, transparent);
		--map-sector-label: color-mix(in srgb, #fff 78%, transparent);
	}
	svg {
		width: 100%;
		height: auto;
		max-height: 75vh;
		background: var(--map-bg);
		border: 1px solid var(--line);
		border-radius: 10px;
		display: block;
		touch-action: pan-y;
		user-select: none;
		-webkit-user-select: none;
	}
	svg.zoomed {
		touch-action: none;
		cursor: grab;
	}
	svg.dragging {
		cursor: grabbing;
	}
	svg.picking {
		cursor: crosshair;
		outline: 2px dashed var(--accent);
		outline-offset: -2px;
	}
	.grid {
		stroke: color-mix(in srgb, var(--text) 7%, transparent);
		stroke-width: 1px;
		vector-effect: non-scaling-stroke;
	}
	.supply {
		stroke: var(--map-supply);
		stroke-width: 1.5px;
		vector-effect: non-scaling-stroke;
	}
	.tactical .supply {
		stroke-dasharray: 1 4;
		stroke-linecap: round;
	}
	.nebula .supply {
		stroke-width: 1px;
	}
	.supply.draft {
		stroke: var(--accent);
		stroke-dasharray: 5 4;
	}
	.planet {
		cursor: pointer;
		outline: none;
	}
	svg.picking .planet {
		cursor: crosshair;
	}
	.planet.hidden {
		opacity: 0.45;
	}
	.ring {
		fill: none;
		stroke: transparent;
	}
	.planet:hover .ring,
	.planet:focus-visible .ring {
		stroke: color-mix(in srgb, var(--text) 35%, transparent);
	}
	.planet.selected .ring {
		stroke: var(--map-selection);
	}
	.planet.new .body {
		fill: none;
		stroke: var(--accent);
		stroke-dasharray: 3 2;
		vector-effect: non-scaling-stroke;
	}
	.track {
		fill: none;
		stroke: color-mix(in srgb, var(--text) 12%, transparent);
	}
	.progress {
		fill: none;
		stroke-linecap: round;
	}
	.alert {
		fill: none;
		stroke: var(--map-attack);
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
	.planet-label {
		fill: var(--text);
		text-anchor: middle;
		pointer-events: none;
		paint-order: stroke;
		stroke: var(--map-bg);
		stroke-linejoin: round;
	}
	.atlas .planet-label {
		font-weight: 500;
	}
	.tactical .planet-label {
		font-family: var(--font-mono);
		font-weight: 500;
		text-transform: uppercase;
		letter-spacing: 0.08em;
	}
	.nebula .planet-label {
		font-family: var(--font-headings);
		font-weight: 600;
		letter-spacing: 0.04em;
	}
	.target {
		fill: none;
		stroke: var(--map-front);
		stroke-width: 1.5px;
		vector-effect: non-scaling-stroke;
	}
	.atlas circle.target {
		stroke-dasharray: 4 3;
	}
	.overlay {
		fill: color-mix(in srgb, var(--accent) 15%, transparent);
		stroke: var(--accent);
		stroke-width: 2px;
		stroke-dasharray: 6 4;
		vector-effect: non-scaling-stroke;
		pointer-events: none;
	}
	polyline.overlay {
		fill: none;
	}
	.overlay-point {
		fill: var(--accent);
		pointer-events: none;
	}
	.controls {
		position: absolute;
		top: 0.6rem;
		right: 0.6rem;
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}
	.controls button {
		width: 2rem;
		height: 2rem;
		padding: 0;
		font-size: 1.1rem;
		line-height: 1;
		color: var(--text);
		background: color-mix(in srgb, var(--panel-raised) 85%, transparent);
		border: 1px solid var(--line-strong);
		border-radius: 6px;
		cursor: pointer;
	}
	.controls button:disabled {
		opacity: 0.4;
		cursor: default;
	}
</style>
