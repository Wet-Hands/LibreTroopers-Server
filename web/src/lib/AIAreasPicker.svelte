<script lang="ts">
	// Chooses the areas an AI assistant may read or write, out of those
	// the player's roles allow. Writing an area includes reading it.
	import { allowedAreas } from '#lib/ai.ts';
	import type { AIArea, AIAreaMode } from '#lib/types.ts';

	let { areas, scopes = $bindable() }: { areas: AIArea[]; scopes: string[] } = $props();

	let shown = $derived(allowedAreas(areas));

	function set(scope: string, on: boolean) {
		scopes = on ? [...new Set([...scopes, scope])] : scopes.filter((s) => s !== scope);
	}

	function toggle(a: AIArea, mode: 'read' | 'write', on: boolean) {
		const m = a[mode]!;
		set(m.scope, on);
		// Writing includes reading: tick or untick them together.
		if (mode === 'write' && on && a.read?.allowed) set(a.read.scope, true);
		if (mode === 'read' && !on && a.write) set(a.write.scope, false);
	}

	function writes(a: AIArea) {
		return !!a.write && scopes.includes(a.write.scope);
	}
</script>

{#snippet box(a: AIArea, mode: 'read' | 'write', m: AIAreaMode | undefined)}
	{#if m?.allowed}
		<label class="box" title={m.help}>
			<input
				type="checkbox"
				aria-label={m.label}
				checked={scopes.includes(m.scope) || (mode === 'read' && writes(a))}
				disabled={mode === 'read' && writes(a)}
				onchange={(e) => toggle(a, mode, e.currentTarget.checked)}
			/>
			{#if !m.tools}<span class="muted tiny">no tools yet</span>{/if}
		</label>
	{:else}
		<span class="muted" aria-hidden="true">—</span>
	{/if}
{/snippet}

<table class="areas">
	<thead><tr><th>It may use</th><th>Read</th><th>Write</th></tr></thead>
	<tbody>
		{#each shown as a (a.id)}
			<tr>
				<td>
					<span>{a.label}</span>
					<span class="muted small">{a.read?.allowed ? a.read.help : a.write?.help}</span>
				</td>
				<td>{@render box(a, 'read', a.read)}</td>
				<td>{@render box(a, 'write', a.write)}</td>
			</tr>
		{/each}
	</tbody>
</table>

<style>
	.areas {
		width: 100%;
		border-collapse: collapse;
		margin: 0.3rem 0 0.6rem;
	}
	th {
		text-align: left;
		font-weight: normal;
		color: var(--muted);
		font-size: 0.85rem;
	}
	th:not(:first-child),
	td:not(:first-child) {
		text-align: center;
		width: 4.5rem;
	}
	td {
		border-top: 1px solid var(--line);
		padding: 0.35rem 0;
		vertical-align: top;
	}
	td:first-child {
		display: flex;
		flex-direction: column;
	}
	.box {
		display: inline-flex;
		flex-direction: column;
		align-items: center;
	}
	.small {
		font-size: 0.85rem;
	}
	.tiny {
		font-size: 0.72rem;
	}
</style>
