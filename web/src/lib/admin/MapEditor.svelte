<script lang="ts">
	import { api } from '../api.ts';
	import GalaxyMap from '../GalaxyMap.svelte';
	import LayerToggles from '../LayerToggles.svelte';
	import { STYLE_DEFAULTS } from '../mapLayout.ts';
	import { act } from './format.ts';
	import type { AdminGalaxy, MapColors, MapLayers, MapLayout, MapRect, MapSettings, MapStartView, MapStyle, Position } from '../types.ts';

	let {
		galaxy,
		layout,
		colors,
		biomeColors,
		sectorNames,
		onchanged
	}: {
		galaxy: AdminGalaxy;
		/** The saved map, as the server draws it. */
		layout: MapLayout;
		colors: Record<string, string>;
		biomeColors: Record<string, string>;
		sectorNames: Record<string, string>;
		onchanged: (g: AdminGalaxy) => void;
	} = $props();

	const COLOR_FIELDS: [keyof MapColors, string, string][] = [
		['supply_lines', 'Supply lines', '#4a5a72'],
		['borders', 'Sector borders', '#59616e'],
		['sector_labels', 'Sector names', '#8f96a0'],
		['liberation', 'Liberation rings', '#4da3ff'],
		['attack', 'Under attack', '#ff6b6b'],
		['selection', 'Selected planet', '#4ea1ff']
	];
	const STYLES: [MapStyle, string, string][] = [
		['classic', 'Classic', 'Tinted cells with thin borders.'],
		['atlas', 'Atlas', "Each world's ground in its holder's color, a band in the sector holder's color, and the front line."],
		['tactical', 'Tactical', 'Glowing outlines on a dark grid; worlds held against their sector are hatched.'],
		['nebula', 'Nebula', 'Soft clouds of light around each world, among the stars.']
	];
	const DEFAULT_LAYERS: MapLayers = { sectors: true, sector_labels: true, supply_lines: true, planet_labels: true, liberation: true, grid: false };
	const round = (v: number) => Math.round(v * 100) / 100;
	const roundRect = (r: MapRect): MapRect => ({ x: round(r.x), y: round(r.y), width: round(r.width), height: round(r.height) });

	// The page re-creates the editor after each save ({#key}), so the form
	// starts from the saved settings once.
	function initial() {
		const m = galaxy.map;
		const l = layout;
		return {
			bgCustom: !!m.background?.color,
			bgColor: m.background?.color ?? l.background.color ?? '#0b0e14',
			opacity: m.background?.image_opacity ?? 1,
			boundsCustom: !!m.bounds,
			bounds: roundRect(m.bounds ?? l.bounds),
			gridOn: !!m.grid,
			gridSpacing: m.grid?.spacing ?? round(Math.max(l.bounds.width, l.bounds.height) / 10),
			planetScale: m.planet_scale ?? 1,
			radiusCustom: !!m.territory_radius,
			radius: round(m.territory_radius ?? l.territory_radius),
			layers: { ...DEFAULT_LAYERS, ...(m.layers ?? {}), grid: m.layers?.grid ?? !!m.grid },
			viewCustom: !!m.view,
			view: m.view ? { center: { ...m.view.center }, zoom: m.view.zoom } : { center: { x: 0, y: 0 }, zoom: 1 },
			maxZoom: m.max_zoom ?? 6,
			colors: Object.fromEntries(COLOR_FIELDS.map(([k, , fallback]) => [k, { custom: !!m.colors?.[k], value: m.colors?.[k] ?? fallback }])) as Record<keyof MapColors, { custom: boolean; value: string }>,
			style: m.style ?? 'classic',
			roundingCustom: m.territory_rounding !== undefined,
			rounding: round(m.territory_rounding ?? l.territory_rounding),
			gapCustom: m.territory_gap !== undefined,
			gap: round(m.territory_gap ?? l.territory_gap),
			// null follows the style.
			territoryOpacity: (m.territory_opacity ?? null) as number | null
		};
	}
	let form = $state(initial());
	let busy = $state(false);
	let seen = $state<{ center: Position; zoom: number; area: MapRect } | null>(null);

	function settings(form: ReturnType<typeof initial>): MapSettings {
		const s: MapSettings = {};
		const bg: NonNullable<MapSettings['background']> = {};
		if (form.bgCustom) bg.color = form.bgColor;
		if (Number(form.opacity) !== 1) bg.image_opacity = Number(form.opacity);
		if (Object.keys(bg).length) s.background = bg;
		if (form.boundsCustom) s.bounds = { x: Number(form.bounds.x), y: Number(form.bounds.y), width: Number(form.bounds.width), height: Number(form.bounds.height) };
		if (form.gridOn && Number(form.gridSpacing) > 0) s.grid = { spacing: Number(form.gridSpacing) };
		if (Number(form.planetScale) !== 1) s.planet_scale = Number(form.planetScale);
		if (form.radiusCustom && Number(form.radius) > 0) s.territory_radius = Number(form.radius);
		const layerDefaults = { ...DEFAULT_LAYERS, grid: !!s.grid };
		const changed = (Object.keys(form.layers) as (keyof MapLayers)[]).filter((k) => form.layers[k] !== layerDefaults[k]);
		if (changed.length) s.layers = Object.fromEntries(changed.map((k) => [k, form.layers[k]]));
		if (form.viewCustom) s.view = { center: { x: round(form.view.center.x), y: round(form.view.center.y) }, zoom: round(Number(form.view.zoom)) };
		if (Number(form.maxZoom) !== 6) s.max_zoom = Number(form.maxZoom);
		const colors: MapColors = {};
		for (const [k] of COLOR_FIELDS) if (form.colors[k].custom) colors[k] = form.colors[k].value;
		if (Object.keys(colors).length) s.colors = colors;
		if (form.territoryOpacity !== null) s.territory_opacity = Number(form.territoryOpacity);
		if (form.style !== 'classic') s.style = form.style;
		if (form.roundingCustom && Number(form.rounding) >= 0) s.territory_rounding = Number(form.rounding);
		if (form.gapCustom && Number(form.gap) >= 0) s.territory_gap = Number(form.gap);
		return s;
	}

	// The saved settings as this form would write them, to tell whether
	// anything changed.
	const savedSettings = settings(initial());
	const stable = (v: unknown) =>
		JSON.stringify(v, (_k, x) => (x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).sort(([a], [b]) => a.localeCompare(b))) : x));
	let dirty = $derived(stable(settings(form)) !== stable(savedSettings));

	// What the style would use, for the settings left to it.
	let styleDefaults = $derived(STYLE_DEFAULTS[form.style]);
	let opacity = $derived(form.territoryOpacity ?? styleDefaults.opacity);
	let reach = $derived(form.radiusCustom && Number(form.radius) > 0 ? Number(form.radius) : layout.territory_radius);
	let ours = $derived(galaxy.factions.find((f) => f.kind === 'player')?.id ?? '');

	// What the preview shows: the saved map with the form's settings on top.
	// Territories only change once the server works them out again.
	let preview = $derived.by((): MapLayout => {
		const bounds = form.boundsCustom ? { x: Number(form.bounds.x), y: Number(form.bounds.y), width: Math.max(1, Number(form.bounds.width)), height: Math.max(1, Number(form.bounds.height)) } : layout.bounds;
		const view: MapStartView = form.viewCustom
			? { center: form.view.center, zoom: Math.max(1, Number(form.view.zoom)) }
			: { center: { x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 }, zoom: 1 };
		return {
			...layout,
			bounds,
			background: { ...layout.background, color: form.bgCustom ? form.bgColor : undefined, image_opacity: Number(form.opacity) },
			grid_spacing: form.gridOn ? Number(form.gridSpacing) || 0 : 0,
			planet_scale: Math.min(4, Math.max(0.25, Number(form.planetScale) || 1)),
			layers: { ...form.layers },
			view,
			max_zoom: Math.max(1, Number(form.maxZoom) || 1),
			colors: Object.fromEntries(COLOR_FIELDS.filter(([k]) => form.colors[k].custom).map(([k]) => [k, form.colors[k].value])),
			territory_opacity: Number(opacity),
			style: form.style
		};
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		const out = await act(() => api<AdminGalaxy>('PUT', '/api/v1/admin/galaxy/map', settings(form)), 'Map saved');
		busy = false;
		if (out.ok) onchanged(out.value);
	}

	async function upload(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		busy = true;
		const out = await act(() => api<AdminGalaxy>('PUT', '/api/v1/admin/galaxy/map/background', file), 'Background image saved');
		busy = false;
		if (out.ok) onchanged(out.value);
	}

	async function removeImage() {
		if (!confirm('Remove the background image?')) return;
		busy = true;
		const out = await act(() => api<AdminGalaxy>('DELETE', '/api/v1/admin/galaxy/map/background'), 'Background image removed');
		busy = false;
		if (out.ok) onchanged(out.value);
	}

	function useView() {
		if (!seen) return;
		form.viewCustom = true;
		form.view = { center: { x: round(seen.center.x), y: round(seen.center.y) }, zoom: round(seen.zoom) };
	}

	function useArea() {
		if (!seen) return;
		form.boundsCustom = true;
		form.bounds = roundRect(seen.area);
		form.viewCustom = false;
	}
</script>

<div class="map-editor">
	<div class="preview">
		<GalaxyMap
			planets={galaxy.planets}
			supplyLines={galaxy.supply_lines}
			{colors}
			layout={preview}
			{biomeColors}
			{sectorNames}
			{ours}
			label="Map preview"
			onselect={() => {}}
			onview={(v) => (seen = v)}
		/>
		<p class="muted small">
			A preview of your changes. Sector shapes, rounding and gaps follow once you save. Zoom with the buttons or Ctrl + scroll, and drag to move.
		</p>
	</div>

	<form class="card settings" onsubmit={save}>
		<h2>Style</h2>
		<fieldset class="styles">
			<legend class="sr-only">Map style</legend>
			{#each STYLES as [id, name, about] (id)}
				<label class="style" class:chosen={form.style === id}>
					<input type="radio" name="style" value={id} bind:group={form.style} />
					<span><strong>{name}</strong><small class="muted">{about}</small></span>
				</label>
			{/each}
		</fieldset>
		<div class="row">
			<label class="check" title="How much sector corners are rounded, in map units">
				<input type="checkbox" bind:checked={form.roundingCustom} onchange={() => (form.rounding = round(styleDefaults.rounding * reach))} /> Own corner rounding
			</label>
			{#if form.roundingCustom}
				<input type="number" min="0" step="any" bind:value={form.rounding} aria-label="Corner rounding" />
			{:else}
				<input type="number" value={round(styleDefaults.rounding * reach)} disabled aria-label="Corner rounding" />
			{/if}
		</div>
		{#if !form.roundingCustom}<small class="muted">From the style, in map units.</small>{/if}
		<div class="row">
			<label class="check" title="Space left between neighboring sectors, in map units">
				<input type="checkbox" bind:checked={form.gapCustom} onchange={() => (form.gap = round(styleDefaults.gap * reach))} /> Own gap between sectors
			</label>
			{#if form.gapCustom}
				<input type="number" min="0" step="any" bind:value={form.gap} aria-label="Gap between sectors" />
			{:else}
				<input type="number" value={round(styleDefaults.gap * reach)} disabled aria-label="Gap between sectors" />
			{/if}
		</div>
		{#if !form.gapCustom}<small class="muted">From the style, in map units.</small>{/if}
		<label class="field">
			<span>Sector tint: {Math.round(Number(opacity) * 100)}%{form.territoryOpacity === null ? " (the style's)" : ''}</span>
			<input type="range" min="0" max="1" step="0.01" value={opacity} oninput={(e) => (form.territoryOpacity = Number(e.currentTarget.value))} />
		</label>
		{#if form.territoryOpacity !== null}
			<button type="button" class="small" onclick={() => (form.territoryOpacity = null)}>Use the style's tint</button>
		{/if}

		<h2>Background</h2>
		<div class="row">
			<label class="check"><input type="checkbox" bind:checked={form.bgCustom} /> Own color</label>
			<input type="color" bind:value={form.bgColor} disabled={!form.bgCustom} aria-label="Background color" />
		</div>
		<div class="field">
			<span>Image</span>
			{#if galaxy.map.background?.image}
				<div class="row">
					<code class="file">{galaxy.map.background.image}</code>
					<button type="button" class="small danger" disabled={busy} onclick={removeImage}>Remove</button>
				</div>
			{/if}
			<label class="button small upload">
				{galaxy.map.background?.image ? 'Replace image' : 'Upload image'}
				<input type="file" accept="image/png,image/jpeg,image/webp" onchange={upload} disabled={busy} />
			</label>
			<small class="muted">PNG, JPEG or WebP, up to 8 MiB. It is stretched over the map area and sent to launchers with the ruleset.</small>
		</div>
		<label class="field">
			<span>Image opacity: {Math.round(Number(form.opacity) * 100)}%</span>
			<input type="range" min="0" max="1" step="0.05" bind:value={form.opacity} />
		</label>

		<h2>Area</h2>
		<div class="radios">
			<label><input type="radio" name="bounds" value={false} bind:group={form.boundsCustom} /> Fit the planets</label>
			<label><input type="radio" name="bounds" value={true} bind:group={form.boundsCustom} /> Set it</label>
		</div>
		{#if form.boundsCustom}
			<div class="grid4">
				<label class="field"><span>X</span><input type="number" step="any" bind:value={form.bounds.x} /></label>
				<label class="field"><span>Y</span><input type="number" step="any" bind:value={form.bounds.y} /></label>
				<label class="field"><span>Width</span><input type="number" step="any" min="1" bind:value={form.bounds.width} /></label>
				<label class="field"><span>Height</span><input type="number" step="any" min="1" bind:value={form.bounds.height} /></label>
			</div>
		{/if}
		<button type="button" class="small" onclick={useArea} disabled={!seen}>Use what the preview shows</button>

		<h2>Planets and sectors</h2>
		<label class="field">
			<span>Planet size: {Number(form.planetScale).toFixed(2)}×</span>
			<input type="range" min="0.25" max="4" step="0.05" bind:value={form.planetScale} />
		</label>
		<div class="row">
			<label class="check" title="How far a sector's territory reaches from its planets, in map units">
				<input type="checkbox" bind:checked={form.radiusCustom} /> Own territory reach
			</label>
			<input type="number" min="1" step="any" bind:value={form.radius} disabled={!form.radiusCustom} aria-label="Territory reach" />
		</div>
		{#if !form.radiusCustom}<small class="muted">Automatic: {Math.round(layout.territory_radius)} map units.</small>{/if}

		<h2>Colors</h2>
		<p class="muted small">Colors left automatic follow the website's theme (liberation rings: the players' faction).</p>
		{#each COLOR_FIELDS as [k, label] (k)}
			<div class="row">
				<label class="check"><input type="checkbox" bind:checked={form.colors[k].custom} /> {label}</label>
				<span class="spacer"></span>
				<input type="color" bind:value={form.colors[k].value} disabled={!form.colors[k].custom} aria-label="{label} color" />
			</div>
		{/each}

		<h2>Grid</h2>
		<div class="row">
			<label class="check"><input type="checkbox" bind:checked={form.gridOn} onchange={() => (form.layers.grid = form.gridOn)} /> Grid every</label>
			<input type="number" min="1" step="any" bind:value={form.gridSpacing} disabled={!form.gridOn} aria-label="Grid spacing" />
			<span class="muted small">map units</span>
		</div>

		<h2>When the map opens</h2>
		<LayerToggles bind:layers={form.layers} grid={form.gridOn} />
		<div class="radios">
			<label><input type="radio" name="view" value={false} bind:group={form.viewCustom} /> Show the whole area</label>
			<label><input type="radio" name="view" value={true} bind:group={form.viewCustom} /> Start zoomed in</label>
		</div>
		{#if form.viewCustom}
			<p class="muted small">Center {round(form.view.center.x)}, {round(form.view.center.y)} at {round(Number(form.view.zoom))}×</p>
		{/if}
		<button type="button" class="small" onclick={useView} disabled={!seen}>Start where the preview is</button>
		<label class="field">
			<span>Furthest zoom: {form.maxZoom}×</span>
			<input type="range" min="1" max="20" step="0.5" bind:value={form.maxZoom} />
		</label>

		<div class="buttons">
			<button type="button" disabled={busy || !dirty} onclick={() => (form = initial())}>Undo changes</button>
			<button type="submit" class="primary" disabled={busy || !dirty}>Save map</button>
		</div>
	</form>
</div>

<style>
	.map-editor {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 22rem;
		gap: 1rem;
		align-items: start;
	}
	@media (max-width: 1100px) {
		.map-editor {
			grid-template-columns: 1fr;
		}
	}
	.preview {
		position: sticky;
		top: 1rem;
	}
	.settings h2 {
		font-size: 0.95rem;
		margin: 1.2rem 0 0.5rem;
	}
	.settings h2:first-child {
		margin-top: 0;
	}
	.row {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin-bottom: 0.4rem;
	}
	.row input[type='number'] {
		width: 7rem;
	}
	.spacer {
		flex: 1;
	}
	.check,
	.radios label {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
	}
	.radios {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1rem;
		margin-bottom: 0.5rem;
	}
	.styles {
		border: 0;
		padding: 0;
		margin: 0 0 0.6rem;
		display: grid;
		gap: 0.4rem;
	}
	.style {
		display: flex;
		gap: 0.5rem;
		align-items: flex-start;
		padding: 0.45rem 0.6rem;
		border: 1px solid var(--line);
		border-radius: 6px;
		cursor: pointer;
	}
	.style.chosen {
		border-color: var(--accent);
	}
	.style input {
		margin-top: 0.2rem;
	}
	.style span {
		display: grid;
		gap: 0.1rem;
	}
	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0 0 0 0);
		white-space: nowrap;
	}
	.grid4 {
		display: grid;
		grid-template-columns: repeat(2, 1fr);
		gap: 0 0.5rem;
	}
	.grid4 input {
		width: 100%;
	}
	input[type='range'] {
		width: 100%;
	}
	input[type='color'] {
		width: 2.4rem;
		height: 1.9rem;
		padding: 0.1rem;
	}
	.upload {
		position: relative;
		overflow: hidden;
		margin: 0.2rem 0 0.3rem;
		align-self: flex-start;
	}
	.upload input {
		position: absolute;
		inset: 0;
		opacity: 0;
		cursor: pointer;
	}
	.file {
		overflow-wrap: anywhere;
	}
	.small {
		font-size: 0.82rem;
	}
	small {
		display: block;
		font-size: 0.8rem;
	}
	.buttons {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
		margin-top: 1.2rem;
	}
</style>
