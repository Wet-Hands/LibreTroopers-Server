<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, errorMessage, get } from '#lib/api.ts';
	import ClanLogo from '#lib/ClanLogo.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { site } from '#lib/site.svelte.ts';
	import type { ClanDetail, ClanList, Profile } from '#lib/types.ts';

	let list = $state<ClanList | null>(null);
	let me = $state<Profile | null>(null);
	let loadError = $state('');
	let search = $state('');
	let code = $state('');
	let codeError = $state('');
	let busy = $state(false);

	const modes = { open: 'Open to all', request: 'Asks to join', invite: 'Invite only' };

	onMount(async () => {
		try {
			list = await get<ClanList>('/api/v1/clans');
		} catch (err) {
			loadError = errorMessage(err);
		}
		if (session.token) {
			try {
				me = await get<Profile>('/api/v1/me');
			} catch {
				me = null;
			}
		}
	});

	let shown = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return (list?.clans ?? []).filter((c) => !q || c.name.toLowerCase().includes(q) || c.tag.toLowerCase().includes(q));
	});

	async function joinWithCode(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		codeError = '';
		try {
			const c = await api<ClanDetail>('POST', '/api/v1/clans/join', { code: code.trim() });
			await goto(`/clans/${c.id}`);
		} catch (err) {
			codeError = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	let heading = $derived(site.value?.nav.clans ?? 'Clans');
</script>

<svelte:head>
	<title>{heading} · {site.value?.title ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app clans">
	<div class="top">
		<h1>{heading}</h1>
		<span class="spacer"></span>
		{#if me?.clan}
			<a class="button" href="/clans/{me.clan.id}">Your clan: [{me.clan.tag}] {me.clan.name}</a>
		{:else if me?.permissions.includes('found_clans')}
			<a class="button primary" href="/clans/new">Found a clan</a>
		{/if}
	</div>
	<p class="muted">Groups of players fighting together. Each player can be in one clan.</p>

	{#if me && !me.clan}
		<form class="card code" onsubmit={joinWithCode}>
			<label class="field">
				<span>Have an invite code?</span>
				<input bind:value={code} placeholder="C-XXXXXXXX" autocomplete="off" />
			</label>
			<button type="submit" disabled={busy || !code.trim()}>Join</button>
			{#if codeError}<p class="error-text small">{codeError}</p>{/if}
		</form>
	{:else if !session.token}
		<p class="small"><a href="/login?next=/clans">Sign in</a> to found or join a clan.</p>
	{/if}

	{#if loadError}
		<div class="card">Couldn't load the clans: {loadError}</div>
	{:else if list === null}
		<p class="muted">Loading…</p>
	{:else if list.clans.length === 0}
		<p class="muted">No clans yet.</p>
	{:else}
		{#if list.clans.length > 6}
			<input type="search" class="search" placeholder="Search by name or tag" bind:value={search} aria-label="Search clans" />
		{/if}
		<div class="grid">
			{#each shown as c (c.id)}
				<a class="card clan" href="/clans/{c.id}">
					<ClanLogo url={c.logo_url} tag={c.tag} />
					<span class="info">
						<strong>[{c.tag}] {c.name}</strong>
						<span class="muted small">{c.members} / {list.max_members} members · {modes[c.join_mode]}</span>
					</span>
				</a>
			{/each}
		</div>
	{/if}
</div>

<style>
	.clans {
		max-width: 60rem;
		margin: 0 auto;
	}
	.top {
		display: flex;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	.top h1 {
		margin: 0;
	}
	.spacer {
		flex: 1;
	}
	.button.primary {
		background: var(--accent);
		color: var(--on-accent, #fff);
		border-color: var(--accent);
	}
	.code {
		display: flex;
		align-items: flex-end;
		gap: 0.8rem;
		flex-wrap: wrap;
		margin-bottom: 1rem;
	}
	.code .field {
		margin: 0;
	}
	.code p {
		flex-basis: 100%;
		margin: 0;
	}
	.search {
		width: min(24rem, 100%);
		margin-bottom: 0.8rem;
	}
	.grid {
		display: grid;
		gap: 0.8rem;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 18rem), 1fr));
	}
	.clan {
		display: flex;
		align-items: center;
		gap: 0.8rem;
		color: inherit;
		text-decoration: none;
	}
	.clan:hover {
		border-color: var(--line-strong);
	}
	.info {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		min-width: 0;
	}
</style>
