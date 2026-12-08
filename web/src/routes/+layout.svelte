<script lang="ts">
	import '#lib/app.css';
	import { site } from '#lib/site.svelte.ts';

	let { children } = $props();

	let s = $derived(site.value);
</script>

<nav>
	<a class="brand" href="/">
		{#if s?.logo_url}<img src={s.logo_url} alt="" />{/if}
		{#if s?.title}<span>{s.title}</span>{/if}
	</a>
	<span class="spacer"></span>
	<a href="/">{s?.nav.map ?? 'War map'}</a>
	<a href="/news">{s?.nav.news ?? 'News'}</a>
	<a href="/clans">{s?.nav.clans ?? 'Clans'}</a>
	<a href="/account">{s?.nav.account ?? 'Account'}</a>
	<a href="/admin">{s?.nav.admin ?? 'Admin'}</a>
</nav>

<main>
	{@render children()}
</main>

{#if s?.footer_links.length}
	<footer>
		{#each s.footer_links as l, i (i)}
			<a href={l.url} rel={l.url.startsWith('/') ? undefined : 'noopener'}>{l.label}</a>
		{/each}
	</footer>
{/if}

<style>
	:global(body) {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--font-size);
		background: var(--bg);
		color: var(--text);
	}
	nav {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.75rem 1.5rem;
		border-bottom: 1px solid var(--line);
		flex-wrap: wrap;
	}
	nav a {
		color: inherit;
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		text-decoration: none;
		font-family: var(--font-headings);
		font-weight: 600;
	}
	.brand img {
		height: 1.9rem;
		width: auto;
		max-width: 8rem;
		object-fit: contain;
	}
	nav .spacer {
		flex: 1;
	}
	main {
		padding: 1.5rem;
	}
	footer {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: 0.5rem 1.5rem;
		padding: 1.5rem;
		border-top: 1px solid var(--line);
		font-size: 0.9rem;
	}
	footer a {
		color: var(--muted);
	}
</style>
