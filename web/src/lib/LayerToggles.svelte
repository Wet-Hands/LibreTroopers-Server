<script lang="ts">
	import { cap, term, word } from './site.svelte.ts';
	import type { LayerName, MapLayers } from './types.ts';

	let { layers = $bindable(), grid = false }: { layers: MapLayers; grid?: boolean } = $props();

	let names = $derived<[LayerName, string][]>([
		['sectors', cap(term('sector', 2))],
		['sector_labels', `${cap(term('sector'))} names`],
		['supply_lines', cap(term('supply_line', 2))],
		['planet_labels', `${cap(term('planet'))} names`],
		['liberation', cap(word('liberation'))],
		['grid', 'Grid']
	]);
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
