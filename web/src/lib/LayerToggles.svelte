<script lang="ts">
	import type { LayerName, MapLayers } from './types.ts';

	let { layers = $bindable(), grid = false }: { layers: MapLayers; grid?: boolean } = $props();

	const names: [LayerName, string][] = [
		['sectors', 'Sectors'],
		['sector_labels', 'Sector names'],
		['supply_lines', 'Supply lines'],
		['planet_labels', 'Planet names'],
		['liberation', 'Liberation'],
		['grid', 'Grid']
	];
</script>

<fieldset class="layers">
	<legend>Show</legend>
	{#each names as [key, text] (key)}
		{#if key !== 'grid' || grid}
			<label><input type="checkbox" bind:checked={layers[key]} />{text}</label>
		{/if}
	{/each}
</fieldset>

<style>
	.layers {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.3rem 0.9rem;
		border: 0;
		margin: 0;
		padding: 0;
		font-size: 0.82rem;
		color: var(--muted);
	}
	legend {
		float: left;
		padding: 0;
		margin-right: 0.2rem;
	}
	label {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		cursor: pointer;
	}
</style>
