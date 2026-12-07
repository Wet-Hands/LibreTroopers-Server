<script lang="ts">
	import { onMount } from 'svelte';
	import { fetchManifest } from '../manifest.ts';
	import { setToken } from '../session.svelte.ts';
	import SignIn from '../SignIn.svelte';
	import type { Manifest } from '../types.ts';

	let { onlogin, notice = '' }: { onlogin: () => void; notice?: string } = $props();

	let manifest = $state<Manifest | null>(null);
	let error = $state('');

	onMount(async () => {
		try {
			manifest = await fetchManifest();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	});
</script>

<section class="login">
	<h1>GM admin panel</h1>
	{#if notice}
		<p class="notice">{notice}</p>
	{/if}

	{#if manifest}
		<SignIn
			{manifest}
			next="/admin"
			onsignin={(s) => {
				setToken(s.token);
				onlogin();
			}}
		/>
	{:else if error}
		<p class="error-text">{error}</p>
	{/if}

	<details>
		<summary>Other ways in</summary>
		<p>On the server, run <code>libretroopers-server admin link</code> and open the link it prints.</p>
	</details>
</section>

<style>
	.login {
		max-width: 28rem;
		margin: 3rem auto;
	}
	.notice {
		padding: 0.6rem 0.8rem;
		border-radius: 6px;
		background: var(--panel);
		border-left: 3px solid var(--warn);
	}
	details {
		margin-top: 1.5rem;
		color: var(--muted);
	}
	summary {
		cursor: pointer;
		color: var(--text);
	}
</style>
