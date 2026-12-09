<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import AuditList from '#lib/admin/AuditList.svelte';
	import { act, ago, hoursText } from '#lib/admin/format.ts';
	import { can, panel, refreshOverview } from '#lib/admin/state.svelte.ts';
	import type { AuditPage } from '#lib/types.ts';

	let recent = $state<AuditPage | null>(null);
	let o = $derived(panel.overview);

	async function load() {
		await act(async () => {
			await refreshOverview();
			if (can('view_audit')) recent = await get<AuditPage>('/api/v1/admin/audit?limit=8');
		});
	}

	async function setPaused(paused: boolean) {
		if (paused && !confirm('Pause the war?')) return;
		await act(() => api('PUT', '/api/v1/admin/war/paused', { paused }), paused ? 'War paused' : 'War resumed');
		await load();
	}

	onMount(load);
</script>

{#if o}
	<h1>Overview</h1>

	{#if o.warnings.length}
		<div class="warnings card">
			<strong>Warnings</strong>
			<ul>
				{#each o.warnings as w}<li>{w}</li>{/each}
			</ul>
		</div>
	{/if}

	<div class="cards">
		<div class="card">
			<div class="label">Active players</div>
			<div class="big">{o.players.active}</div>
			<div class="muted">
				{o.players.gms} administrator{o.players.gms === 1 ? '' : 's'} · {o.players.banned} banned
			</div>
			{#if o.players.pending}
				{#if can('approve_players')}
					<a class="button primary-link" href="/admin/players?status=pending">{o.players.pending} waiting for approval</a>
				{:else}
					<div class="muted">{o.players.pending} waiting for approval</div>
				{/if}
			{/if}
		</div>

		<div class="card">
			<div class="label">Registration</div>
			<div class="big cap">{o.registration}</div>
			{#if can('manage_settings', 'manage_signin')}<a href="/admin/settings">Change</a>{/if}
		</div>

		<div class="card">
			<div class="label">War</div>
			<div class="big">
				{#if o.war.status === 'preparing'}<span class="badge accent">Not started</span>
				{:else if o.war.status === 'ended'}<span class="badge bad">Ended</span>
				{:else if o.war.paused}<span class="badge warn">Paused</span>
				{:else}Turn {o.war.tick}{/if}
			</div>
			<div class="muted">
				Every {hoursText(o.war.turn_hours)}
				{#if o.war.status === 'running' && !o.war.paused}· next turn {ago(o.war.next_tick_at)}{/if} · {o.war.planets} planets
			</div>
			{#if can('manage_war')}
				{#if o.war.status === 'running'}
					<button class="small" onclick={() => setPaused(!o.war.paused)}>{o.war.paused ? 'Resume war' : 'Pause war'}</button>
				{/if}
				<a href="/admin/war">{o.war.status === 'preparing' ? 'Set up and start the war' : 'Run the war'}</a>
			{/if}
		</div>

		<div class="card">
			<div class="label">Ruleset</div>
			<div class="big">{o.ruleset.version}</div>
			<div class="muted">
				{o.ruleset.name}
				{#if o.ruleset.edited}· <span class="badge accent">edited</span>{/if}
			</div>
			{#if can('manage_galaxy')}<a href="/admin/galaxy">Edit the galaxy</a>{/if}
		</div>
	</div>

	{#if recent}
		<h2>Recent activity</h2>
		<AuditList entries={recent.entries} />
		<p><a href="/admin/audit">Full audit log</a></p>
	{/if}

	<p class="muted version">Server {o.server_version}</p>
{/if}

<style>
	.warnings {
		border-left: 3px solid var(--warn);
		margin-bottom: 1rem;
	}
	.warnings ul {
		margin: 0.4rem 0 0;
		padding-left: 1.2rem;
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
	.cap {
		text-transform: capitalize;
	}
	.card a,
	.card button {
		margin-top: 0.6rem;
	}
	.primary-link {
		color: var(--warn);
	}
	.version {
		margin-top: 2rem;
		font-size: 0.85rem;
	}
</style>
