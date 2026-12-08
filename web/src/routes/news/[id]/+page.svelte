<script lang="ts">
	import { page } from '$app/state';
	import { ApiError, errorMessage, get } from '#lib/api.ts';
	import { when } from '#lib/admin/format.ts';
	import PostBody from '#lib/PostBody.svelte';
	import { edited } from '#lib/posts.ts';
	import { site } from '#lib/site.svelte.ts';
	import type { Post } from '#lib/types.ts';

	let post = $state<Post | null>(null);
	let loadError = $state('');

	$effect(() => {
		const id = page.params.id;
		post = null;
		loadError = '';
		get<Post>(`/api/v1/posts/${encodeURIComponent(id ?? '')}`)
			.then((p) => (post = p))
			.catch((err) => {
				loadError =
					err instanceof ApiError && (err.status === 404 || err.status === 400)
						? "This post doesn't exist, or hasn't been published yet."
						: `Couldn't load the post: ${errorMessage(err)}`;
			});
	});

	let news = $derived(site.value?.nav.news ?? 'News');
</script>

<svelte:head>
	<title>{post?.title ?? news} · {site.value?.title ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app news">
	<p><a href="/news">← All {news.toLowerCase()}</a></p>
	{#if post}
		<article>
			<h1>{post.title}</h1>
			<p class="meta muted small">
				{#if post.pinned}<span class="badge accent">Pinned</span>{/if}
				<time datetime={post.published_at}>{when(post.published_at)}</time>
				{#if edited(post)}<span>· edited {when(post.updated_at)}</span>{/if}
			</p>
			<PostBody body={post.body} />
		</article>
	{:else if loadError}
		<div class="card">{loadError}</div>
	{:else}
		<p class="muted">Loading…</p>
	{/if}
</div>

<style>
	.news {
		max-width: 46rem;
		margin: 0 auto;
	}
	h1 {
		margin-bottom: 0.2rem;
	}
	.meta {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin: 0 0 1.2rem;
	}
</style>
