<script lang="ts">
	import { onMount } from 'svelte';
	import { errorMessage, get } from '#lib/api.ts';
	import { when } from '#lib/admin/format.ts';
	import PostBody from '#lib/PostBody.svelte';
	import { edited } from '#lib/posts.ts';
	import { site } from '#lib/site.svelte.ts';
	import type { Post, PostPage } from '#lib/types.ts';

	const PAGE = 10;

	let posts = $state<Post[] | null>(null);
	let total = $state(0);
	let loading = $state(false);
	let loadError = $state('');

	async function more() {
		loading = true;
		try {
			const page = await get<PostPage>(`/api/v1/posts?limit=${PAGE}&offset=${posts?.length ?? 0}`);
			// Skip any post already shown, in case one was published meanwhile.
			const seen = new Set(posts?.map((p) => p.id));
			posts = [...(posts ?? []), ...page.posts.filter((p) => !seen.has(p.id))];
			total = page.total;
			loadError = '';
		} catch (err) {
			loadError = errorMessage(err);
		} finally {
			loading = false;
		}
	}

	onMount(more);

	let heading = $derived(site.value?.nav.news ?? 'News');
</script>

<svelte:head>
	<title>{heading} · {site.value?.title ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app news">
	<h1>{heading}</h1>
	{#if posts === null}
		{#if loadError}
			<div class="card">Couldn't load the news: {loadError}</div>
		{:else}
			<p class="muted">Loading…</p>
		{/if}
	{:else if posts.length === 0}
		<p class="muted">Nothing has been posted yet.</p>
	{:else}
		{#each posts as p (p.id)}
			<article class="card">
				<h2><a href="/news/{p.id}">{p.title}</a></h2>
				<p class="meta muted small">
					{#if p.pinned}<span class="badge accent">Pinned</span>{/if}
					<time datetime={p.published_at}>{when(p.published_at)}</time>
					{#if edited(p)}<span title="Edited {when(p.updated_at)}">· edited</span>{/if}
				</p>
				<PostBody body={p.body} />
			</article>
		{/each}
		{#if loadError}<p class="error-text">Couldn't load more: {loadError}</p>{/if}
		{#if posts.length < total}
			<button onclick={more} disabled={loading}>{loading ? 'Loading…' : 'Older posts'}</button>
		{/if}
	{/if}
</div>

<style>
	.news {
		max-width: 46rem;
		margin: 0 auto;
	}
	article {
		margin-bottom: 1.2rem;
	}
	article h2 {
		margin: 0 0 0.2rem;
	}
	article h2 a {
		color: inherit;
		text-decoration: none;
	}
	article h2 a:hover {
		text-decoration: underline;
	}
	.meta {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin: 0 0 0.9rem;
	}
</style>
