<script lang="ts">
	import { page } from '$app/state';
</script>

<svelte:head>
	<title>{page.status === 404 ? 'Not found' : 'Something went wrong'}</title>
</svelte:head>

<div class="app error">
	{#if page.status === 404}
		<h1>Page not found</h1>
		<p>There's nothing at {page.url.pathname}.</p>
	{:else}
		<h1>Something went wrong</h1>
		<p>This page ran into a problem in your browser:</p>
		<pre class="mono">{page.error?.message ?? 'Unknown error'}</pre>
		<p class="muted">If it keeps happening, tell the galaxy's GMs what it says, and which browser and version you use.</p>
	{/if}
	<p class="actions">
		<button onclick={() => location.reload()}>Reload</button>
		<a href="/">Back to the map</a>
	</p>
</div>

<style>
	.error {
		max-width: 40rem;
		margin: 2rem auto;
	}
	pre {
		white-space: pre-wrap;
		background: var(--panel);
		border: 1px solid var(--line);
		border-radius: 8px;
		padding: 0.8rem 1rem;
	}
	.actions {
		display: flex;
		gap: 1rem;
		align-items: center;
	}
</style>
