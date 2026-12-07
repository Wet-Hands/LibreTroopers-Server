<script lang="ts">
	import { onMount } from 'svelte';
	import { get } from '#lib/admin/api.ts';
	import AuditList from '#lib/admin/AuditList.svelte';
	import { act } from '#lib/admin/format.ts';
	import type { AuditEntry, AuditPage } from '#lib/admin/types.ts';

	let entries = $state<AuditEntry[]>([]);
	let next = $state<number | undefined>(undefined);
	let loaded = $state(false);
	let busy = $state(false);
	let filter = $state('');

	let shown = $derived.by(() => {
		const q = filter.trim().toLowerCase();
		if (!q) return entries;
		return entries.filter((e) =>
			[e.action, e.actor, e.actor_name ?? '', JSON.stringify(e.details)].some((s) => s.toLowerCase().includes(q))
		);
	});

	async function more() {
		busy = true;
		const q = next ? `?limit=100&before=${next}` : '?limit=100';
		const out = await act(() => get<AuditPage>('/api/v1/admin/audit' + q));
		busy = false;
		loaded = true;
		if (!out.ok) return;
		entries = [...entries, ...out.value.entries];
		next = out.value.next_before;
	}

	onMount(more);
</script>

<h1>Audit log</h1>
<p class="muted">Everything GMs, the command line and the server change, newest first.</p>

<div class="toolbar">
	<input type="search" placeholder="Filter loaded entries" bind:value={filter} aria-label="Filter" />
</div>

{#if loaded}
	<AuditList entries={shown} />
	{#if next}
		<p><button onclick={more} disabled={busy}>{busy ? 'Loading…' : 'Load older'}</button></p>
	{/if}
{:else}
	<p class="muted">Loading…</p>
{/if}

<style>
	input[type='search'] {
		width: min(24rem, 100%);
	}
</style>
