<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, hoursText, when } from '#lib/admin/format.ts';
	import { can, refreshOverview } from '#lib/admin/state.svelte.ts';
	import { cap, term } from '#lib/site.svelte.ts';
	import type { AdminAttack, AdminWar, EnemyRules, WarOutcome, WarRules, WarTurnResult } from '#lib/types.ts';

	type Tab = 'attacks' | 'front' | 'enemies' | 'end';

	let war = $state<AdminWar | null>(null);
	let tab = $state<Tab>('attacks');
	let busy = $state(false);
	let draft = $state<WarRules | null>(null);
	let lastTurn = $state<WarTurnResult | null>(null);
	let now = $state(Date.now());

	let endDialog = $state<HTMLDialogElement>();
	let endOutcome = $state<WarOutcome>('ended');
	let prepareDialog = $state<HTMLDialogElement>();
	let resetPlanets = $state(true);

	// The start-an-attack form.
	let atkPlanet = $state('');
	let atkAttacker = $state('');
	let atkHours = $state<number | null>(null);
	let atkTarget = $state<number | null>(null);

	let planetNames = $derived(Object.fromEntries((war?.planets ?? []).map((p) => [p.id, p.name])));
	let factionNames = $derived(Object.fromEntries((war?.factions ?? []).map((f) => [f.id, f.name])));
	let player = $derived(war?.factions.find((f) => f.kind === 'player'));
	let enemies = $derived((war?.factions ?? []).filter((f) => f.kind === 'enemy'));
	let ours = $derived((war?.planets ?? []).filter((p) => p.owner === player?.id));
	let targets = $derived(ours.filter((p) => !p.under_attack));
	let front = $derived((war?.planets ?? []).filter((p) => p.attackable));
	let active = $derived((war?.attacks ?? []).filter((a) => a.status === 'active'));
	let past = $derived((war?.attacks ?? []).filter((a) => a.status !== 'active'));
	let dirty = $derived(!!war && !!draft && JSON.stringify(draft) !== JSON.stringify(war.rules));
	let atkDefaults = $derived(draft && atkAttacker ? draft.enemies[atkAttacker] : null);

	function apply(w: AdminWar) {
		war = w;
		draft = structuredClone(w.rules);
		if (!atkAttacker || !w.factions.some((f) => f.id === atkAttacker)) atkAttacker = w.factions.find((f) => f.kind === 'enemy')?.id ?? '';
	}

	async function load() {
		const out = await act(() => get<AdminWar>('/api/v1/admin/war'));
		if (out.ok) {
			if (dirty) {
				// Keep the GM's unsaved rule changes.
				const keep = draft;
				apply(out.value);
				draft = keep;
			} else apply(out.value);
		}
	}

	async function action(method: string, path: string, body: unknown, done: string) {
		busy = true;
		const out = await act(() => api<AdminWar>(method, path, body), done);
		busy = false;
		if (out.ok) {
			if (!path.endsWith('/rules')) lastTurn = null;
			apply(out.value);
			await act(refreshOverview);
		}
		return out.ok;
	}

	async function start() {
		if (!confirm(`Start the war? A ${term('turn')} ends every ${hoursText(war?.turn_hours ?? 12)} from now.`)) return;
		await action('POST', '/api/v1/admin/war/start', undefined, 'The war has started');
	}

	async function setPaused(paused: boolean) {
		busy = true;
		const out = await act(() => api('PUT', '/api/v1/admin/war/paused', { paused }), paused ? 'War paused' : 'War resumed');
		busy = false;
		if (out.ok) await load();
	}

	async function runTurn() {
		busy = true;
		const out = await act(() => api<WarTurnResult>('POST', '/api/v1/admin/war/turn'), `${cap(term('turn'))} played`);
		busy = false;
		if (out.ok) {
			lastTurn = out.value;
			await load();
		}
	}

	async function end(e: SubmitEvent) {
		e.preventDefault();
		if (await action('POST', '/api/v1/admin/war/end', { outcome: endOutcome }, 'The war has ended')) endDialog?.close();
	}

	async function prepare(e: SubmitEvent) {
		e.preventDefault();
		if (await action('POST', '/api/v1/admin/war/prepare', { reset_planets: resetPlanets }, 'Ready for a new war')) prepareDialog?.close();
	}

	async function saveRules() {
		if (!draft) return;
		await action('PUT', '/api/v1/admin/war/rules', draft, 'Rules saved');
	}

	async function startAttack(e: SubmitEvent) {
		e.preventDefault();
		const body: Record<string, unknown> = { planet: atkPlanet, attacker: atkAttacker };
		if (atkHours) body.duration_hours = Number(atkHours);
		if (atkTarget) body.target = Number(atkTarget);
		busy = true;
		const out = await act(() => api<AdminAttack>('POST', '/api/v1/admin/war/attacks', body), 'Attack started');
		busy = false;
		if (out.ok) {
			atkPlanet = '';
			await load();
		}
	}

	async function extend(a: AdminAttack, hours: number) {
		const deadline = new Date(new Date(a.deadline).getTime() + hours * 3600_000).toISOString();
		const out = await act(() => api('PATCH', `/api/v1/admin/war/attacks/${a.id}`, { deadline }), `Deadline moved ${hours > 0 ? 'later' : 'earlier'}`);
		if (out.ok) await load();
	}

	async function setDefense(a: AdminAttack) {
		const v = prompt(`Defense for ${planetNames[a.planet] ?? a.planet} (0 to ${a.target_progress}). Reaching ${a.target_progress} holds the planet at the next ${term('turn')}.`, String(round(a.progress)));
		if (v === null) return;
		const progress = Number(v);
		if (!Number.isFinite(progress) || progress < 0) return;
		const out = await act(() => api('PATCH', `/api/v1/admin/war/attacks/${a.id}`, { progress }), 'Defense set');
		if (out.ok) await load();
	}

	async function cancel(a: AdminAttack) {
		if (!confirm(`Call off the attack on ${planetNames[a.planet] ?? a.planet}? The planet stays the players'.`)) return;
		const out = await act(() => api('DELETE', `/api/v1/admin/war/attacks/${a.id}`), 'Attack called off');
		if (out.ok) await load();
	}

	function round(n: number) {
		return Math.round(n * 100) / 100;
	}

	function toggle(list: string[], id: string) {
		const i = list.indexOf(id);
		if (i >= 0) list.splice(i, 1);
		else list.push(id);
	}

	// end_at as the value of a datetime-local input, in local time.
	let endAtLocal = $derived.by(() => {
		const iso = draft?.end.end_at;
		if (!iso) return '';
		const d = new Date(iso);
		const pad = (n: number) => String(n).padStart(2, '0');
		return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
	});

	function setEndAt(v: string) {
		if (draft) draft.end.end_at = v ? new Date(v).toISOString() : null;
	}

	function rate(e: EnemyRules, aggression = 0) {
		return e.attacks_per_day ?? aggression * 2;
	}

	const statusText: Record<string, string> = { preparing: 'Preparing', running: 'Running', ended: 'Ended' };
	const outcomeText: Record<string, string> = { victory: 'Victory', defeat: 'Defeat', ended: 'Ended' };
	const reasonText: Record<string, string> = {
		random: 'Any of them, at random',
		newest: 'The one the players took most recently (a counterattack)',
		exposed: 'The one with the most supply lines to its planets'
	};

	onMount(() => {
		load();
		const clock = setInterval(() => (now = Date.now()), 1000);
		// The war moves on by itself: look again every half minute.
		const poll = setInterval(() => !busy && !document.hidden && load(), 30_000);
		return () => {
			clearInterval(clock);
			clearInterval(poll);
		};
	});

	function countdown(iso: string | undefined, t: number) {
		if (!iso) return '—';
		const s = Math.max(0, Math.round((new Date(iso).getTime() - t) / 1000));
		const h = Math.floor(s / 3600);
		const m = Math.floor((s % 3600) / 60);
		const sec = s % 60;
		return h ? `${h} h ${m} min` : m ? `${m} min ${sec} s` : `${sec} s`;
	}
</script>

{#if !can('manage_war')}
	<p class="empty">Your roles don't let you run the war.</p>
{:else if war && draft}
	<div class="toolbar">
		<h1>War</h1>
		<span class="badge {war.status === 'running' ? (war.paused ? 'warn' : 'good') : war.status === 'ended' ? 'bad' : 'accent'}">
			{war.status === 'running' && war.paused ? 'Paused' : statusText[war.status]}{war.outcome ? ` · ${outcomeText[war.outcome]}` : ''}
		</span>
		<span class="spacer"></span>
		{#if war.status === 'preparing'}
			<button class="primary" disabled={busy} onclick={start}>Start the war</button>
		{:else if war.status === 'running'}
			<button disabled={busy} onclick={() => setPaused(!war!.paused)}>{war.paused ? 'Resume' : 'Pause'}</button>
			<button disabled={busy} onclick={runTurn} title="Play a {term('turn')} now; the next comes a full {term('turn')} later">Play a {term('turn')} now</button>
			<button class="danger" disabled={busy} onclick={() => endDialog?.showModal()}>End the war…</button>
		{:else}
			<button class="primary" disabled={busy} onclick={() => prepareDialog?.showModal()}>Prepare a new war…</button>
		{/if}
	</div>

	{#if war.status === 'preparing'}
		<p class="intro">
			The war hasn't started. Set the rules below, then start it: a {term('turn')} ends every {hoursText(war.turn_hours)} from then on.
			<button class="link" disabled={busy} onclick={() => prepareDialog?.showModal()}>Put every planet back to its starting owner…</button>
		</p>
	{/if}

	<div class="cards">
		<div class="card">
			<div class="label">{cap(term('turn'))}</div>
			<div class="big">{war.tick}</div>
			<div class="muted">
				{#if war.started_at}This war started on {term('turn')} {war.started_tick}, {ago(war.started_at)}{:else}Not started{/if}
			</div>
		</div>
		<div class="card">
			<div class="label">Next {term('turn')}</div>
			<div class="big">
				{#if war.status !== 'running'}—{:else if war.paused}<span class="badge warn">Paused</span>{:else}{countdown(war.next_tick_at, now)}{/if}
			</div>
			<div class="muted">
				Every {hoursText(war.turn_hours)} · last {ago(war.last_tick_at)}
			</div>
		</div>
		<div class="card">
			<div class="label">Pace</div>
			<div class="big">× {war.war_speed}</div>
			<div class="muted">
				Tuned for {war.expected_players} players · {war.active_players} active in the last day
				{#if can('manage_settings')}· <a href="/admin/settings">Change</a>{/if}
			</div>
		</div>
		<div class="card">
			<div class="label">Waiting for the next {term('turn')}</div>
			<div class="big">{war.pending_contributions}</div>
			<div class="muted">{term('mission')} results</div>
		</div>
	</div>

	{#if lastTurn}
		<p class="card turn-result">
			<strong>{cap(term('turn'))} {lastTurn.tick}:</strong>
			{lastTurn.contributions} result{lastTurn.contributions === 1 ? '' : 's'} counted
			{#if lastTurn.captured.length}· took {lastTurn.captured.map((id) => planetNames[id] ?? id).join(', ')}{/if}
			{#if lastTurn.lost.length}· lost {lastTurn.lost.map((id) => planetNames[id] ?? id).join(', ')}{/if}
			{#if lastTurn.attacks_begun}· {lastTurn.attacks_begun} new attack{lastTurn.attacks_begun === 1 ? '' : 's'}{/if}
			{#if lastTurn.attacks_held}· {lastTurn.attacks_held} held{/if}
			{#if lastTurn.ended}· the war ended ({outcomeText[lastTurn.outcome ?? 'ended']}){/if}
			<button class="link" onclick={() => (lastTurn = null)}>Dismiss</button>
		</p>
	{/if}

	<div class="tabs" role="tablist">
		<button role="tab" aria-selected={tab === 'attacks'} class:active={tab === 'attacks'} onclick={() => (tab = 'attacks')}>Attacks ({active.length})</button>
		<button role="tab" aria-selected={tab === 'front'} class:active={tab === 'front'} onclick={() => (tab = 'front')}>Front line</button>
		<button role="tab" aria-selected={tab === 'enemies'} class:active={tab === 'enemies'} onclick={() => (tab = 'enemies')}>Enemy attacks</button>
		<button role="tab" aria-selected={tab === 'end'} class:active={tab === 'end'} onclick={() => (tab = 'end')}>Ending</button>
	</div>

	{#if tab === 'attacks'}
		<section>
			{#if war.status === 'running'}
				<form class="card attack-form" onsubmit={startAttack}>
					<h2>Start an attack</h2>
					<p class="muted small">An enemy attacks a planet the players hold. Missions there add to its defense; if it isn't defended by the deadline, the enemy takes it.</p>
					<div class="row">
						<label class="field">
							<span>Planet</span>
							<select bind:value={atkPlanet} required>
								<option value="" disabled>Choose…</option>
								{#each targets as p (p.id)}<option value={p.id}>{p.name}{p.hidden ? ' (hidden)' : ''}</option>{/each}
							</select>
						</label>
						<label class="field">
							<span>Attacker</span>
							<select bind:value={atkAttacker} required>
								{#each enemies as f (f.id)}<option value={f.id}>{f.name}</option>{/each}
							</select>
						</label>
						<label class="field">
							<span>Hours to defend</span>
							<input type="number" min="0.05" step="any" bind:value={atkHours} placeholder={String(atkDefaults?.duration_hours ?? 48)} />
						</label>
						<label class="field">
							<span>Defense needed</span>
							<input type="number" min="0.01" step="any" bind:value={atkTarget} placeholder={String(atkDefaults?.target ?? 100)} />
						</label>
					</div>
					<button class="primary" disabled={busy || !atkPlanet}>Start the attack</button>
					{#if !targets.length}<span class="muted small">The players hold no planet that isn't already under attack.</span>{/if}
				</form>
			{/if}

			<h2>Under attack now</h2>
			{#if active.length}
				<div class="table-wrap">
					<table>
						<thead><tr><th>Planet</th><th>Attacker</th><th>Defense</th><th>Deadline</th><th>Started</th><th></th></tr></thead>
						<tbody>
							{#each active as a (a.id)}
								<tr>
									<td>{planetNames[a.planet] ?? a.planet}</td>
									<td>{factionNames[a.attacker] ?? a.attacker}</td>
									<td>
										{round(a.progress)} / {round(a.target_progress)}
										<div class="meter"><span style="width: {Math.min(100, (100 * a.progress) / a.target_progress)}%"></span></div>
									</td>
									<td title={when(a.deadline)}>{ago(a.deadline)}</td>
									<td class="muted small">{a.source === 'gm' ? `by ${a.started_by ?? 'a GM'}` : 'on its own'}, {term('turn')} {a.started_tick}</td>
									<td class="actions">
										<button class="small" onclick={() => extend(a, 6)}>+6 h</button>
										<button class="small" onclick={() => extend(a, 24)}>+1 day</button>
										<button class="small" onclick={() => setDefense(a)}>Set defense</button>
										<button class="small danger" onclick={() => cancel(a)}>Call off</button>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p class="muted">No planet is under attack.</p>
			{/if}

			{#if past.length}
				<h2>Earlier attacks</h2>
				<div class="table-wrap">
					<table>
						<thead><tr><th>Planet</th><th>Attacker</th><th>Result</th><th>Ended</th><th>Started</th></tr></thead>
						<tbody>
							{#each past as a (a.id)}
								<tr>
									<td>{planetNames[a.planet] ?? a.planet}</td>
									<td>{factionNames[a.attacker] ?? a.attacker}</td>
									<td>
										<span class="badge {a.status === 'held' ? 'good' : a.status === 'lost' ? 'bad' : ''}">
											{a.status === 'held' ? 'Held' : a.status === 'lost' ? 'Lost' : 'Called off'}
										</span>
									</td>
									<td title={when(a.resolved_at)}>{ago(a.resolved_at)}</td>
									<td class="muted small">{a.source === 'gm' ? `by ${a.started_by ?? 'a GM'}` : 'on its own'}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	{:else if tab === 'front'}
		<section class="card">
			<h2>Which planets players can attack</h2>
			<label class="choice">
				<input type="radio" bind:group={draft.attack_scope} value="front_line" />
				<span>
					<strong>The front line</strong>
					<small>Enemy planets with a supply line to a planet the players hold. Taking one moves the front.</small>
				</span>
			</label>
			<label class="choice">
				<input type="radio" bind:group={draft.attack_scope} value="any" />
				<span>
					<strong>Any enemy planet</strong>
					<small>Supply lines don't limit where players fight.</small>
				</span>
			</label>
			<p class="muted small">
				Resistance only lowers the liberation of planets players can attack: the rest keep theirs until they're in reach. {cap(term('mission', 2))}
				elsewhere have no effect.
			</p>
			<h3>Players can attack now ({front.length})</h3>
			{#if front.length}
				<p class="chips">{#each front as p (p.id)}<span class="badge">{p.name} · {round(p.liberation)}%</span>{/each}</p>
			{:else}
				<p class="muted">None.</p>
			{/if}
			{#if draft.attack_scope !== war.rules.attack_scope}<p class="muted small">This list changes once you save.</p>{/if}
		</section>
	{:else if tab === 'enemies'}
		<section>
			<p class="muted">
				Each enemy can start attacks on its own. You can always start attacks by hand on the Attacks tab, whatever is set here. Until players can play
				{term('mission', 2)}, nothing defends a planet, so automatic attacks will take every planet they reach.
			</p>
			{#each enemies as f (f.id)}
				{@const e = draft.enemies[f.id]}
				{#if e}
					<div class="card enemy" style="border-left-color: {f.color ?? 'var(--line)'}">
						<div class="enemy-head">
							<h2>{f.name}</h2>
							<label class="switch"><input type="checkbox" bind:checked={e.automatic} /> Attacks on its own</label>
						</div>
						<fieldset disabled={!e.automatic}>
							<legend>When</legend>
							<div class="row">
								<label class="field">
									<span>Attacks a day, on average</span>
									<input
										type="number"
										min="0"
										max="1000"
										step="any"
										value={e.attacks_per_day ?? ''}
										placeholder="{round(rate(e, f.aggression))} (from aggression {f.aggression ?? 0})"
										oninput={(ev) => {
											const v = (ev.currentTarget as HTMLInputElement).value;
											e.attacks_per_day = v === '' ? null : Number(v);
										}}
									/>
									<small>Empty: 2 × its aggression.</small>
								</label>
								<label class="field">
									<span>At most at once</span>
									<input type="number" min="1" max="100" bind:value={e.max_active} />
								</label>
								<label class="field">
									<span>Hours between attacks, at least</span>
									<input type="number" min="0" step="any" bind:value={e.hours_between} />
								</label>
								<label class="field">
									<span>First attack, hours after the war starts</span>
									<input type="number" min="0" step="any" bind:value={e.start_after_hours} />
								</label>
							</div>
							<legend>Where</legend>
							<div class="row">
								<label class="field">
									<span>Targets</span>
									<select bind:value={e.targeting}>
										<option value="border">Planets next to its own (by supply line)</option>
										<option value="any">Any planet the players hold</option>
									</select>
								</label>
								<label class="field">
									<span>Picks</span>
									<select bind:value={e.choice}>
										{#each Object.entries(reasonText) as [v, label]}<option value={v}>{label}</option>{/each}
									</select>
								</label>
							</div>
							<div class="field">
								<span>Never attacks on its own</span>
								<div class="checklist">
									{#each war.planets as p (p.id)}
										<label><input type="checkbox" checked={e.protected.includes(p.id)} onchange={() => toggle(e.protected, p.id)} /> {p.name}</label>
									{/each}
								</div>
							</div>
						</fieldset>
						<fieldset>
							<legend>Each attack (also for attacks you start for it)</legend>
							<div class="row">
								<label class="field">
									<span>Hours to defend</span>
									<input type="number" min="0.05" step="any" bind:value={e.duration_hours} />
								</label>
								<label class="field">
									<span>Defense needed</span>
									<input type="number" min="0.01" step="any" bind:value={e.target} />
									<small>In liberation's units: what {term('mission', 2)} would add to liberation.</small>
								</label>
								<label class="field">
									<span>Defense lost an hour</span>
									<input type="number" min="0" step="any" bind:value={e.decay_per_hour} />
								</label>
								<label class="field">
									<span>Liberation after a loss</span>
									<input type="number" min="0" max="99" step="any" bind:value={e.loss_liberation} />
									<small>Of the planet, once the enemy holds it.</small>
								</label>
							</div>
						</fieldset>
					</div>
				{/if}
			{:else}
				<p class="muted">The ruleset has no enemy factions.</p>
			{/each}
		</section>
	{:else}
		<section class="card">
			<h2>When the war ends</h2>
			<p class="muted">With nothing ticked, the war goes on until you end it.</p>
			<label class="choice">
				<input type="checkbox" bind:checked={draft.end.capture_all} />
				<span><strong>Victory</strong> when the players hold every planet</span>
			</label>
			<div class="field">
				<span>Victory when the players hold all of these</span>
				<div class="checklist">
					{#each war.planets as p (p.id)}
						<label><input type="checkbox" checked={draft.end.victory_planets.includes(p.id)} onchange={() => toggle(draft!.end.victory_planets, p.id)} /> {p.name}</label>
					{/each}
				</div>
			</div>
			<label class="choice">
				<input type="checkbox" bind:checked={draft.end.no_planets_left} />
				<span><strong>Defeat</strong> when the players hold no planet</span>
			</label>
			<div class="field">
				<span>Defeat when an enemy takes any of these, such as the players' home world</span>
				<div class="checklist">
					{#each war.planets as p (p.id)}
						<label><input type="checkbox" checked={draft.end.defeat_planets.includes(p.id)} onchange={() => toggle(draft!.end.defeat_planets, p.id)} /> {p.name}</label>
					{/each}
				</div>
			</div>
			<div class="row">
				<label class="field">
					<span>End after this many {term('turn', 2)}</span>
					<input type="number" min="0" bind:value={draft.end.max_turns} />
					<small>0: no limit. Counted from the {term('turn')} the war started.</small>
				</label>
				<label class="field">
					<span>End at</span>
					<input type="datetime-local" value={endAtLocal} onchange={(ev) => setEndAt((ev.currentTarget as HTMLInputElement).value)} />
					<small>Empty: no end date.</small>
				</label>
			</div>
		</section>
	{/if}

	{#if tab !== 'attacks'}
		<div class="save-bar">
			<button class="primary" disabled={busy || !dirty} onclick={saveRules}>Save rules</button>
			<button disabled={busy || !dirty} onclick={() => (draft = structuredClone($state.snapshot(war!.rules)))}>Undo changes</button>
			<span class="muted small">
				{#if dirty}Not saved.{:else if war.rules_updated_at}Last changed by {war.rules_updated_by ?? 'a GM'} {ago(war.rules_updated_at)}.{/if}
				Takes effect at the next {term('turn')}.
			</span>
		</div>
	{/if}

	<dialog bind:this={endDialog}>
		<form onsubmit={end}>
			<h2>End the war</h2>
			<p>Its attacks are called off and the map stays as it is. Players see the outcome on the website.</p>
			<label class="choice"><input type="radio" bind:group={endOutcome} value="victory" /> <span>Victory for the players</span></label>
			<label class="choice"><input type="radio" bind:group={endOutcome} value="defeat" /> <span>Defeat for the players</span></label>
			<label class="choice"><input type="radio" bind:group={endOutcome} value="ended" /> <span>Neither: it's over</span></label>
			<div class="buttons">
				<button type="button" onclick={() => endDialog?.close()}>Cancel</button>
				<button class="danger solid" disabled={busy}>End the war</button>
			</div>
		</form>
	</dialog>

	<dialog bind:this={prepareDialog}>
		<form onsubmit={prepare}>
			<h2>{war.status === 'ended' ? 'Prepare a new war' : 'Reset the planets'}</h2>
			<p>
				{war.status === 'ended' ? 'The galaxy goes back to preparing, until you start the new war.' : ''}
				{cap(term('turn'))} numbers carry on from the last war.
			</p>
			<label class="choice">
				<input type="checkbox" bind:checked={resetPlanets} />
				<span>Put every planet back to its starting owner and liberation, from the ruleset</span>
			</label>
			<div class="buttons">
				<button type="button" onclick={() => prepareDialog?.close()}>Cancel</button>
				<button class="primary" disabled={busy || (war.status !== 'ended' && !resetPlanets)}>{war.status === 'ended' ? 'Prepare' : 'Reset'}</button>
			</div>
		</form>
	</dialog>
{:else}
	<p class="muted">Loading…</p>
{/if}

<style>
	.toolbar h1 {
		margin: 0;
	}
	.intro {
		margin-top: 0;
	}
	.label {
		color: var(--muted);
		font-size: 0.85rem;
	}
	.big {
		font-size: 1.6rem;
		font-weight: 600;
		margin: 0.2rem 0;
	}
	.cards {
		margin-bottom: 1rem;
	}
	.turn-result {
		margin: 0 0 1rem;
	}
	.small {
		font-size: 0.85rem;
	}
	.attack-form {
		margin-bottom: 1rem;
	}
	.attack-form h2 {
		margin-top: 0;
	}
	.row {
		flex-wrap: wrap;
	}
	.row > .field {
		min-width: 11rem;
	}
	.meter {
		height: 5px;
		background: var(--panel-raised);
		border-radius: 3px;
		overflow: hidden;
		margin-top: 0.25rem;
		max-width: 8rem;
	}
	.meter span {
		display: block;
		height: 100%;
		background: var(--good);
	}
	.choice {
		display: flex;
		gap: 0.6rem;
		align-items: flex-start;
		margin: 0.6rem 0;
	}
	.choice span {
		display: flex;
		flex-direction: column;
		gap: 0.1rem;
	}
	.choice small {
		color: var(--muted);
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem;
	}
	.enemy {
		border-left: 4px solid;
		margin-bottom: 1rem;
	}
	.enemy-head {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
	}
	.enemy-head h2 {
		margin: 0;
	}
	.switch {
		display: flex;
		gap: 0.4rem;
		align-items: center;
		font-weight: 600;
	}
	fieldset {
		border: 0;
		padding: 0;
		margin: 0.8rem 0 0;
		min-width: 0;
	}
	fieldset:disabled {
		opacity: 0.55;
	}
	legend {
		font-weight: 600;
		font-size: 0.9rem;
		margin-bottom: 0.4rem;
		padding: 0;
	}
	.checklist {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1rem;
		max-height: 10rem;
		overflow-y: auto;
		padding: 0.4rem 0.6rem;
		border: 1px solid var(--line);
		border-radius: 6px;
		background: var(--bg);
	}
	.checklist label {
		display: flex;
		gap: 0.35rem;
		align-items: center;
		color: var(--text);
		font-size: 0.9rem;
	}
	.save-bar {
		position: sticky;
		bottom: 0;
		display: flex;
		flex-wrap: wrap;
		gap: 0.6rem;
		align-items: center;
		padding: 0.8rem 0;
		background: var(--bg);
		border-top: 1px solid var(--line);
		margin-top: 1rem;
	}
</style>
