<script lang="ts">
	import Blurred from '../Blurred.svelte';
	import { ago, when } from './format.ts';
	import type { AuditEntry } from '../types.ts';

	let { entries }: { entries: AuditEntry[] } = $props();

	const special: Record<string, string> = { cli: 'Command line', server: 'Server', console: 'Server console' };

	// Key fingerprints, and the IDs of accounts that are named after one.
	const secret = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{64}$/.test(v);

	function value(v: unknown): string {
		if (v === null || v === undefined) return '—';
		if (typeof v === 'string') return v;
		return JSON.stringify(v);
	}
</script>

{#if entries.length === 0}
	<div class="table-wrap empty">Nothing yet.</div>
{:else}
	<div class="table-wrap">
		<table>
			<thead>
				<tr><th>When</th><th>Who</th><th>What</th><th>Details</th></tr>
			</thead>
			<tbody>
				{#each entries as e (e.id)}
					<tr>
						<td title={when(e.at)} class="nowrap">{ago(e.at)}</td>
						<td>
							{#if e.actor_name || special[e.actor]}{e.actor_name || special[e.actor]}{:else if secret(e.actor)}<Blurred value={e.actor} what="ID" />{:else}{e.actor}{/if}
						</td>
						<td><code>{e.action}</code></td>
						<td class="details">
							{#each Object.entries(e.details ?? {}) as [k, v]}
								<span class="kv"><span class="muted">{k}</span> {#if secret(v)}<Blurred value={v} />{:else}{value(v)}{/if}</span>
							{/each}
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<style>
	.nowrap {
		white-space: nowrap;
	}
	.details {
		font-size: 0.85rem;
	}
	.kv {
		display: inline-block;
		margin-right: 0.8rem;
	}
</style>
