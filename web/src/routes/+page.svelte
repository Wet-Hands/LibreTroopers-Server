<script lang="ts">
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<svelte:head>
	<title>{data.manifest.name} · LibreTroopers</title>
</svelte:head>

<h1>{data.manifest.name}</h1>
<p>Registration: {data.manifest.registration}</p>

<!-- The live galaxy map, major order, war feed and planet pages go here. -->
<p>The war map is not built yet.</p>
