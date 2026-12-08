<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { stateBadges, stateLabels, writer } from '#lib/admin/posts.ts';
	import type { AdminPost } from '#lib/types.ts';

	type Tab = 'all' | AdminPost['state'];
	const tabs: { id: Tab; label: string }[] = [
		{ id: 'all', label: 'All' },
		{ id: 'scheduled', label: 'Scheduled' },
		{ id: 'published', label: 'Published' },
		{ id: 'draft', label: 'Drafts' },
		{ id: 'archived', label: 'Archived' }
	];

	let posts = $state<AdminPost[] | null>(null);
	let tab = $state<Tab>('all');

	async function load() {
		const out = await act(() => get<{ posts: AdminPost[] }>('/api/v1/admin/posts'));
		if (out.ok) posts = out.value.posts;
	}

	onMount(load);

	let counts = $derived(
		Object.fromEntries(tabs.map((t) => [t.id, (posts ?? []).filter((p) => t.id === 'all' || p.state === t.id).length]))
	);
	let shown = $derived.by(() => {
		const list = (posts ?? []).filter((p) => tab === 'all' || p.state === tab);
		// Scheduled posts in the order they'll go out.
		if (tab === 'scheduled') return [...list].sort((a, b) => (a.publish_at ?? '').localeCompare(b.publish_at ?? ''));
		return list;
	});
</script>

<div class="toolbar">
	<h1>Posts</h1>
	<span class="spacer"></span>
	<button class="primary" onclick={() => goto('/admin/posts/new')}>New post</button>
</div>
<p class="muted">News for the galaxy's players, on the website's News page and home page. Save a post as a draft, publish it now, or schedule it for later.</p>

<div class="tabs" role="tablist">
	{#each tabs as t (t.id)}
		<button role="tab" aria-selected={tab === t.id} class:active={tab === t.id} onclick={() => (tab = t.id)}>
			{t.label}
			{#if posts && t.id !== 'all'}<span class="muted">{counts[t.id]}</span>{/if}
		</button>
	{/each}
</div>

{#if posts === null}
	<p class="muted">Loading…</p>
{:else if shown.length === 0}
	<div class="table-wrap empty">
		{#if posts.length === 0}No posts yet. <a href="/admin/posts/new">Write the first one</a>.{:else}No posts here.{/if}
	</div>
{:else}
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th>Title</th><th>Status</th><th>Goes out</th><th>Last changed</th></tr>
			</thead>
			<tbody>
				{#each shown as p (p.id)}
					<tr>
						<td>
							<a href="/admin/posts/{p.id}">{p.title}</a>
							{#if p.pinned}<span class="badge accent">Pinned</span>{/if}
						</td>
						<td><span class="badge {stateBadges[p.state]}">{stateLabels[p.state]}</span></td>
						<td title={when(p.publish_at)}>
							{#if p.state === 'scheduled' || p.state === 'published'}
								{when(p.publish_at)}
							{:else if p.state === 'draft' && p.publish_at}
								<span class="muted">Planned {when(p.publish_at)}</span>
							{:else}
								<span class="muted">—</span>
							{/if}
						</td>
						<td title={when(p.updated_at)}>{ago(p.updated_at)} by {writer(p.updated_by, p.updated_by_name)}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<style>
	.toolbar h1 {
		margin: 0;
	}
	td .badge {
		margin-left: 0.4rem;
	}
	td:nth-child(2) .badge {
		margin-left: 0;
	}
</style>
