<script lang="ts">
	import '#lib/app.css';
	import { onMount, tick as nextFrame } from 'svelte';
	import { replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { errorMessage, get } from '#lib/api.ts';
	import { ago, when } from '#lib/admin/format.ts';
	import { factionColors } from '#lib/colors.ts';
	import GalaxyMap from '#lib/GalaxyMap.svelte';
	import HistoryChart from '#lib/HistoryChart.svelte';
	import LayerToggles from '#lib/LayerToggles.svelte';
	import { fetchMapLayout } from '#lib/mapLayout.ts';
	import { excerpt } from '#lib/markdown.ts';
	import { cap, num, site, term, word } from '#lib/site.svelte.ts';
	import type { HistoryPoint, MapLayers, MapLayout, Planet, PlanetHistory, Post, PostPage, WarEvent, WarState } from '#lib/types.ts';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
	let manifest = $derived(data.manifest);

	const REFRESH_MS = 60_000;

	let war = $state<WarState | null>(null);
	let layout = $state<MapLayout | null>(null);
	let layers = $state<MapLayers | null>(null);
	let loadError = $state('');
	let stale = $state(false);
	let selected = $state(page.url.searchParams.get('planet') ?? '');
	let history = $state<{ planet: string; points: HistoryPoint[] } | null>(null);
	let copied = $state(false);
	let latest = $state<Post[]>([]);

	async function refresh() {
		if (sections.includes('news')) {
			// The news box is extra: if it can't load, the war still shows.
			get<PostPage>('/api/v1/posts?limit=3')
				.then((p) => (latest = p.posts))
				.catch(() => {});
		}
		try {
			const w = await get<WarState>('/api/v1/war');
			const l = await fetchMapLayout(w.ruleset_version);
			if (l !== layout) {
				// A new ruleset: start from its layers, unless the viewer
				// already chose their own.
				if (!layers || !layout) layers = { ...l.layers };
				layout = l;
			}
			war = w;
			loadError = '';
			stale = false;
		} catch (err) {
			if (war) stale = true;
			else loadError = errorMessage(err);
		}
	}

	onMount(() => {
		refresh();
		const timer = setInterval(() => {
			if (!document.hidden) refresh();
		}, REFRESH_MS);
		const visible = () => {
			if (!document.hidden) refresh();
		};
		document.addEventListener('visibilitychange', visible);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', visible);
		};
	});

	// Lookups.
	let colors = $derived(war ? factionColors(war.factions) : {});
	let factionNames = $derived(Object.fromEntries((war?.factions ?? []).map((f) => [f.id, f.name])));
	let names = (list: { id: string; name: string }[] | undefined) => Object.fromEntries((list ?? []).map((e) => [e.id, e.name]));
	let sectorNames = $derived(names(war?.sectors));
	let biomeNames = $derived(names(war?.biomes));
	let biomeColors = $derived(Object.fromEntries((war?.biomes ?? []).filter((b) => b.color).map((b) => [b.id, b.color!])));
	let missionNames = $derived(names(war?.mission_types));
	let planetsById = $derived(new Map((war?.planets ?? []).map((p) => [p.id, p])));
	let ours = $derived(war?.factions.find((f) => f.kind === 'player'));
	let oursColor = $derived(layout?.colors?.liberation ?? (ours ? colors[ours.id] : 'var(--accent)'));

	let held = $derived(
		(war?.factions ?? []).map((f) => ({ ...f, color: colors[f.id], planets: war!.planets.filter((p) => p.owner === f.id).length }))
	);
	let attacked = $derived((war?.defense_events ?? []).map((e) => e.planet));
	let targets = $derived((war?.planets ?? []).filter((p) => p.attackable).map((p) => p.id));
	let arcs = $derived(
		Object.fromEntries(
			(war?.planets ?? []).filter((p) => p.liberation > 0 && p.liberation < 100).map((p) => [p.id, { value: p.liberation, color: oursColor }])
		)
	);
	// Planets where something is happening: under attack, or that the
	// players can attack now.
	const FRONTS_SHOWN = 12;
	let fronts = $derived(
		(war?.planets ?? [])
			.filter((p) => attacked.includes(p.id) || p.attackable)
			.sort((a, b) => Number(attacked.includes(b.id)) - Number(attacked.includes(a.id)) || b.liberation - a.liberation)
	);
	let events = $derived((war?.events ?? []).slice(0, 6));
	const outcomeWords: Record<string, string> = { victory: 'victory', defeat: 'defeat', ended: 'over' };

	function eventText(e: WarEvent): string {
		const planet = e.planet ? (planetsById.get(e.planet)?.name ?? e.planet) : '';
		const faction = e.faction ? (factionNames[e.faction] ?? e.faction) : '';
		switch (e.kind) {
			case 'war_started':
				return `The ${word('war')} began`;
			case 'war_paused':
				return `The ${word('war')} was paused`;
			case 'war_resumed':
				return `The ${word('war')} resumed`;
			case 'war_ended':
				return e.outcome === 'ended' ? `The ${word('war')} is over` : `The ${word('war')} ended in ${outcomeWords[e.outcome ?? 'ended']}`;
			case 'planet_captured':
				return `${planet} taken from ${faction}`;
			case 'planet_lost':
				return `${planet} lost to ${faction}`;
			case 'attack_started':
				return `${faction} attacked ${planet}`;
			case 'attack_held':
				return `${planet} held against ${faction}`;
			case 'attack_cancelled':
				return `${faction}'s attack on ${planet} ended`;
		}
		return e.kind;
	}

	let bySector = $derived(
		(war?.sectors ?? []).map((s) => ({ ...s, planets: war!.planets.filter((p) => p.sector === s.id) })).filter((s) => s.planets.length)
	);
	let neighbors = $derived.by(() => {
		const out = new Map<string, string[]>();
		for (const [a, b] of war?.supply_lines ?? []) {
			out.set(a, [...(out.get(a) ?? []), b]);
			out.set(b, [...(out.get(b) ?? []), a]);
		}
		return out;
	});

	let planet = $derived(selected ? planetsById.get(selected) : undefined);
	let planetEvent = $derived(war?.defense_events.find((e) => e.planet === selected));

	// The selected planet's history, read again whenever the war updates.
	$effect(() => {
		const id = planet?.id;
		void war?.tick;
		if (!id) return;
		let canceled = false;
		get<PlanetHistory>(`/api/v1/war/history?planet=${encodeURIComponent(id)}`)
			.then((h) => !canceled && (history = { planet: id, points: h.points }))
			.catch(() => !canceled && (history = { planet: id, points: [] }));
		return () => (canceled = true);
	});

	async function select(id: string, scroll = false) {
		selected = selected === id && !scroll ? '' : id;
		const url = new URL(page.url.href);
		if (selected) url.searchParams.set('planet', selected);
		else url.searchParams.delete('planet');
		replaceState(url, {});
		if (scroll && selected) {
			await nextFrame();
			document.getElementById('planet')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
		}
	}

	function orderText(kind: string): string {
		const s = kind.replace(/[_-]+/g, ' ');
		return s.charAt(0).toUpperCase() + s.slice(1);
	}

	function orderPlanet(params: Record<string, unknown>): Planet | undefined {
		return typeof params.planet === 'string' ? planetsById.get(params.planet) : undefined;
	}

	async function copyUrl() {
		try {
			await navigator.clipboard.writeText(manifest.public_url);
			copied = true;
			setTimeout(() => (copied = false), 2000);
		} catch {
			// Selecting the address by hand still works.
		}
	}

	let registration = $derived<Record<string, string>>({
		open: 'Anyone can join.',
		invite: 'Joining needs an invite code from a GM.',
		approval: `A GM approves each new ${term('player')}.`,
		oidc: `New ${term('player', 2)} sign up with a sign-in provider.`
	});
	let title = $derived(site.value?.title ?? manifest.name);
	let sections = $derived(site.value?.home.sections ?? ['control', 'fronts', 'news', 'join', 'sectors', 'factions']);
	let browserSignIn = $derived(manifest.auth.passkeys || manifest.auth.providers.length > 0);
</script>

<svelte:head>
	<title>{title}</title>
</svelte:head>

{#snippet control()}
	{#if war}
		<section class="control" aria-label="{cap(term('planet', 2))} held">
			<div class="bar" role="img" aria-label={held.map((f) => `${f.name}: ${f.planets}`).join(', ')}>
				{#each held as f (f.id)}
					{#if f.planets}<span style="flex: {f.planets}; background: {f.color}" title="{f.name}: {f.planets}"></span>{/if}
				{/each}
			</div>
			<ul class="legend">
				{#each held as f (f.id)}
					<li><span class="dot" style="background: {f.color}"></span>{f.name} <strong>{num(f.planets)}</strong></li>
				{/each}
			</ul>
		</section>
	{/if}
{/snippet}

{#snippet frontsCard()}
	{#if war}
		<section class="card">
			<h2>{word('fronts')}</h2>
			{#if war.major_orders.length}
				<h3>{cap(term('objective', 2))}</h3>
				<ul class="plain events">
					{#each war.major_orders as o (o.id)}
						{@const p = orderPlanet(o.params)}
						<li>
							<strong>{orderText(o.kind)}</strong>
							{#if p}<button class="link" onclick={() => select(p.id, true)}>{p.name}</button>{/if}
							<span class="muted small">Ends {ago(o.deadline)} · reward {num(o.reward)}</span>
						</li>
					{/each}
				</ul>
			{/if}
			{#if fronts.length}
				<ul class="plain events">
					{#each fronts.slice(0, FRONTS_SHOWN) as p (p.id)}
						{@const e = war.defense_events.find((d) => d.planet === p.id)}
						<li>
							<button class="link" onclick={() => select(p.id, true)}>{p.name}</button>
							{#if e}
								<span class="alert-text small">{word('under_attack')} by {factionNames[e.attacker] ?? e.attacker}, ends {ago(e.deadline)}</span>
								{@const defended = Math.min(100, (100 * e.progress) / e.target_progress)}
								<div class="meter thin"><span style="width: {defended}%; background: {oursColor}"></span></div>
								<span class="small">{num(Math.round(defended))}% {word('defended')}</span>
							{:else}
								<span class="muted small">{factionNames[p.owner] ?? p.owner}</span>
								<div class="meter thin"><span style="width: {p.liberation}%; background: {oursColor}"></span></div>
								<span class="small">{num(Math.round(p.liberation))}% {word('liberated')}</span>
							{/if}
						</li>
					{/each}
				</ul>
				{#if fronts.length > FRONTS_SHOWN}<p class="muted small">and {num(fronts.length - FRONTS_SHOWN)} more</p>{/if}
			{:else if !war.major_orders.length}
				<p class="muted">
					{#if war.status === 'preparing'}The {word('war')} hasn't started yet.{:else}No {term('planet')} is being fought over right now.{/if}
					Choose a {term('planet')} on the map to see more.
				</p>
			{/if}
			{#if events.length}
				<h3>Latest</h3>
				<ul class="plain latest">
					{#each events as e (e.id)}
						<li>
							{#if e.planet && planetsById.has(e.planet)}
								<button class="link" onclick={() => select(e.planet!, true)}>{eventText(e)}</button>
							{:else}
								<span>{eventText(e)}</span>
							{/if}
							<span class="muted small" title={when(e.at)}>{cap(term('turn'))} {num(e.tick)} · {ago(e.at)}</span>
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	{/if}
{/snippet}

{#snippet newsCard()}
	{#if latest.length}
		<section class="card news">
			<h2>{site.value?.nav.news ?? 'News'}</h2>
			<ul class="plain">
				{#each latest as p (p.id)}
					<li>
						<a href="/news/{p.id}"><strong>{p.title}</strong></a>
						<span class="muted small" title={when(p.published_at)}>{ago(p.published_at)}</span>
						<p class="small">{excerpt(p.body, 140)}</p>
					</li>
				{/each}
			</ul>
			<p class="small"><a href="/news">All {(site.value?.nav.news ?? 'News').toLowerCase()} →</a></p>
		</section>
	{/if}
{/snippet}

{#snippet joinCard()}
	<section class="card join">
		<h2>Join</h2>
		<p>{site.value?.home.join_text ?? 'Add this galaxy in the LibreTroopers launcher:'}</p>
		<div class="copy">
			<code>{manifest.public_url}</code>
			<button class="small" onclick={copyUrl}>{copied ? 'Copied' : 'Copy'}</button>
		</div>
		<p class="muted small">{registration[manifest.registration] ?? ''}</p>
		{#if browserSignIn}
			<p class="small"><a href="/login">Sign in on the website</a></p>
		{/if}
	</section>
{/snippet}

{#snippet sectorsList()}
	<h2>{cap(term('sector', 2))}</h2>
	<div class="sectors">
		{#each bySector as s (s.id)}
			<section class="card">
				<h3>{s.name}</h3>
				{#if s.description}<p class="muted small">{s.description}</p>{/if}
				<table>
					<thead><tr><th>{cap(term('planet'))}</th><th>Held by</th><th class="num">{cap(word('liberation'))}</th></tr></thead>
					<tbody>
						{#each s.planets as p (p.id)}
							<tr class:current={p.id === selected}>
								<td>
									<button class="link" onclick={() => select(p.id, true)}>{p.name}</button>
									{#if attacked.includes(p.id)}<span class="badge bad">{cap(word('under_attack'))}</span>{/if}
								</td>
								<td><span class="owner"><span class="dot" style="background: {colors[p.owner]}"></span><span>{factionNames[p.owner] ?? p.owner}</span></span></td>
								<td class="num">{num(Math.round(p.liberation))}%</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</section>
		{/each}
	</div>
{/snippet}

{#snippet factionsList()}
	<h2>{cap(term('faction', 2))}</h2>
	<div class="cards">
		{#each held as f (f.id)}
			<section class="card faction" style="border-top-color: {f.color}">
				<h3>{f.name}</h3>
				<p class="muted small">{f.kind === 'player' ? cap(term('player', 2)) : 'Enemy'} · {num(f.planets)} {term('planet', f.planets)}</p>
				{#if f.description}<p>{f.description}</p>{/if}
			</section>
		{/each}
	</div>
{/snippet}

<div class="app war">
	<header>
		<h1>{title}</h1>
		{#if war}
			<p class="status">
				{#if war.status === 'preparing'}
					<span class="badge accent">The {word('war')} hasn't started</span>
				{:else if war.status === 'ended'}
					<span class="badge {war.outcome === 'victory' ? 'good' : war.outcome === 'defeat' ? 'bad' : 'warn'}">
						{war.outcome === 'victory' ? 'Victory' : war.outcome === 'defeat' ? 'Defeat' : `The ${word('war')} is over`}
					</span>
				{:else if war.paused}
					<span class="badge warn">{cap(word('war'))} paused</span>
				{/if}
				<span>{cap(term('turn'))} {num(war.tick)}</span>
				{#if war.next_tick_at}
					<span title={when(war.next_tick_at)}>next {term('turn')} {ago(war.next_tick_at)}</span>
				{:else if war.last_tick_at}
					<span title={when(war.last_tick_at)}>last {term('turn')} {ago(war.last_tick_at)}</span>
				{/if}
				{#if site.value?.home.show_player_count ?? true}<span>{num(war.enlisted)} {term('enlisted', war.enlisted)}</span>{/if}
				{#if stale}<span class="badge bad">Can't reach the server</span>{/if}
			</p>
		{/if}
	</header>

	{#if loadError}
		<div class="card">Couldn't load the {word('war')}: {loadError}</div>
	{:else if !war}
		<p class="muted">Loading the {word('war')}…</p>
	{:else}
		{#if sections.includes('control')}{@render control()}{/if}

		<div class="layout">
			<div class="map">
				<GalaxyMap
					planets={war.planets}
					supplyLines={war.supply_lines}
					{colors}
					{factionNames}
					{layout}
					layers={layers ?? undefined}
					{biomeColors}
					{sectorNames}
					{arcs}
					alerts={attacked}
					targets={targets}
					ours={ours?.id}
					{selected}
					label="Map of {title}"
					onselect={(id) => select(id)}
				/>
				<div class="below-map">
					<p class="key muted">
						<span><span class="ring-key" style="border-color: {oursColor}"></span>{cap(word('liberation'))} progress</span>
						<span><span class="ring-key alert"></span>{cap(word('under_attack'))}</span>
						{#if layout?.style === 'atlas' && ours}
							<span><span class="line-key"></span>Front line</span>
						{/if}
						{#if (layout?.style === 'atlas' || layout?.style === 'tactical') && targets.length}
							<span><span class="ring-key target"></span>{cap(term('player', 2))} can attack</span>
						{/if}
					</p>
					{#if layers}<LayerToggles bind:layers grid={(layout?.grid_spacing ?? 0) > 0} />{/if}
				</div>
			</div>

			<aside>
				{#if planet}
					<section id="planet" class="card">
						<div class="title">
							<h2>{planet.name}</h2>
							<button class="link" onclick={() => select('')} aria-label="Close">Close</button>
						</div>
						<p class="muted">{sectorNames[planet.sector] ?? planet.sector} · {biomeNames[planet.biome] ?? planet.biome}</p>
						<p><span class="dot" style="background: {colors[planet.owner]}"></span>Held by {factionNames[planet.owner] ?? planet.owner}</p>
						<div class="meter" aria-label="{cap(word('liberation'))} {Math.round(planet.liberation)}%">
							<span style="width: {planet.liberation}%; background: {oursColor}"></span>
						</div>
						<p class="small">{cap(word('liberation'))} {num(Math.round(planet.liberation * 10) / 10)}%</p>
						{#if planet.attackable}
							<p class="small front-text">
								{war.attack_scope === 'front_line' ? 'On the front line: ' : ''}{term('player', 2)} can attack it{war.status === 'running' ? ' now' : ''}.
							</p>
						{:else if planet.owner !== ours?.id && war.attack_scope === 'front_line'}
							<p class="small muted">Behind the front line: {term('player', 2)} must take a {term('planet')} next to it first.</p>
						{/if}
						{#if planetEvent}
							<p class="alert-text">
								{cap(word('under_attack'))} by {factionNames[planetEvent.attacker] ?? planetEvent.attacker}. {cap(word('defended'))}
								{num(Math.round((100 * planetEvent.progress) / planetEvent.target_progress))}%, ends {ago(planetEvent.deadline)}.
							</p>
						{/if}
						{#if planet.description}<p>{planet.description}</p>{/if}
						{#if planet.mission_types.length}
							<h3>{cap(term('mission', 2))}</h3>
							<ul class="plain">
								{#each planet.mission_types as m}<li>{missionNames[m] ?? m}</li>{/each}
							</ul>
						{/if}
						{#if neighbors.get(planet.id)?.length}
							<h3>{cap(term('supply_line', 2))} to</h3>
							<div class="links">
								{#each neighbors.get(planet.id) ?? [] as n}
									<button class="small" onclick={() => select(n, true)}>{planetsById.get(n)?.name ?? n}</button>
								{/each}
							</div>
						{/if}
						<h3>{cap(word('liberation'))} over the last 7 days</h3>
						{#if history?.planet !== planet.id}
							<p class="muted small">Loading…</p>
						{:else if history.points.length}
							<HistoryChart points={history.points} color={oursColor} {factionNames} />
						{:else}
							<p class="muted small">No {term('turn', 2)} recorded yet.</p>
						{/if}
					</section>
				{/if}
				{#each sections as section (section)}
					{#if section === 'fronts' && !planet}
						{@render frontsCard()}
					{:else if section === 'news'}
						{@render newsCard()}
					{:else if section === 'join'}
						{@render joinCard()}
					{/if}
				{/each}
			</aside>
		</div>

		{#each sections as section (section)}
			{#if section === 'sectors'}
				{@render sectorsList()}
			{:else if section === 'factions'}
				{@render factionsList()}
			{/if}
		{/each}
	{/if}
</div>

<style>
	.war {
		max-width: 82rem;
		margin: 0 auto;
	}
	header h1 {
		margin-bottom: 0.3rem;
	}
	.status {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.3rem 1rem;
		margin: 0 0 1.2rem;
		color: var(--muted);
	}
	.control {
		margin-bottom: 1rem;
	}
	.bar {
		display: flex;
		gap: 2px;
		height: 10px;
		border-radius: 4px;
		overflow: hidden;
	}
	.legend {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1.4rem;
		list-style: none;
		margin: 0.5rem 0 0;
		padding: 0;
	}
	.dot {
		display: inline-block;
		width: 0.65rem;
		height: 0.65rem;
		border-radius: 50%;
		margin-right: 0.4rem;
		vertical-align: baseline;
	}
	.layout {
		display: grid;
		gap: 1rem;
		grid-template-columns: minmax(0, 1fr);
	}
	@media (min-width: 960px) {
		.layout {
			grid-template-columns: minmax(0, 1fr) 22rem;
			align-items: start;
		}
	}
	aside {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	aside h2 {
		margin-top: 0;
	}
	aside h3 {
		font-size: 0.9rem;
		margin: 1rem 0 0.4rem;
	}
	.title {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
	}
	.below-map {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 0.4rem 1.5rem;
		margin-top: 0.5rem;
	}
	.key {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1.2rem;
		font-size: 0.82rem;
		margin: 0;
	}
	.ring-key {
		display: inline-block;
		width: 0.7rem;
		height: 0.7rem;
		border: 2px solid;
		border-radius: 50%;
		margin-right: 0.4rem;
		vertical-align: -0.1rem;
	}
	.ring-key.alert {
		border: 2px dashed var(--bad);
	}
	.ring-key.target {
		border: 2px dashed var(--warn);
	}
	.line-key {
		display: inline-block;
		width: 1.1rem;
		border-top: 2px dashed var(--warn);
		margin-right: 0.4rem;
		vertical-align: 0.25rem;
	}
	.meter {
		height: 8px;
		background: var(--panel-raised);
		border-radius: 4px;
		overflow: hidden;
		margin: 0.6rem 0 0.25rem;
	}
	.meter.thin {
		height: 5px;
		margin: 0.3rem 0 0.15rem;
	}
	.meter span {
		display: block;
		height: 100%;
		border-radius: 4px;
	}
	.small {
		font-size: 0.85rem;
	}
	p.small {
		margin: 0;
	}
	.alert-text {
		color: var(--bad);
	}
	.front-text {
		color: var(--accent);
		margin-top: 0.3rem !important;
	}
	.latest li {
		padding: 0.35rem 0;
		display: flex;
		flex-direction: column;
	}
	.latest .link {
		text-align: left;
	}
	.plain {
		list-style: none;
		padding: 0;
		margin: 0;
	}
	.events li {
		padding: 0.55rem 0;
		border-bottom: 1px solid var(--line);
	}
	.events li:last-child {
		border-bottom: 0;
	}
	.events .link {
		margin-right: 0.4rem;
		font-weight: 600;
	}
	.links {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}
	.copy {
		display: flex;
		gap: 0.5rem;
		align-items: center;
		margin-bottom: 0.6rem;
	}
	.copy code {
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: 6px;
		padding: 0.3rem 0.5rem;
		overflow-wrap: anywhere;
		flex: 1;
	}
	.join p {
		margin: 0 0 0.5rem;
	}
	.news li {
		padding: 0.5rem 0;
		border-bottom: 1px solid var(--line);
	}
	.news li a {
		margin-right: 0.4rem;
	}
	.news li p {
		margin: 0.2rem 0 0;
	}
	.news > p {
		margin: 0.6rem 0 0;
	}
	.sectors {
		display: grid;
		gap: 1rem;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 22rem), 1fr));
	}
	.sectors h3,
	.faction h3 {
		margin: 0 0 0.3rem;
	}
	.sectors table {
		margin-top: 0.4rem;
		font-size: 0.9rem;
	}
	.sectors tr.current td {
		background: var(--panel-raised);
	}
	.owner {
		display: flex;
		align-items: baseline;
	}
	.owner .dot {
		flex: none;
	}
	.sectors .badge {
		margin-left: 0.3rem;
	}
	.num {
		text-align: right;
		white-space: nowrap;
	}
	.faction {
		border-top: 3px solid;
	}
	.faction p {
		margin: 0.3rem 0 0;
	}
</style>
