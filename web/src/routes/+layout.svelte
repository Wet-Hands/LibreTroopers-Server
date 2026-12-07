<script lang="ts">
	let { children } = $props();
</script>

<nav>
	<a href="/">War map</a>
	<span class="spacer"></span>
	<a href="/account">Account</a>
	<a href="/admin">Admin</a>
</nav>

<main>
	{@render children()}
</main>

<style>
	:global(body) {
		margin: 0;
		font-family: system-ui, sans-serif;
		background: #0b0e14;
		color: #e6e6e6;
	}
	nav {
		display: flex;
		gap: 1rem;
		padding: 0.75rem 1.5rem;
		border-bottom: 1px solid #222a36;
	}
	nav a {
		color: inherit;
	}
	nav .spacer {
		flex: 1;
	}
	main {
		padding: 1.5rem;
	}
</style>
