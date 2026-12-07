<script lang="ts">
	import { ago, shortFingerprint, when } from './format.ts';
	import type { AuditEntry } from '../types.ts';

	let { entries }: { entries: AuditEntry[] } = $props();

	const special: Record<string, string> = { cli: 'Command line', server: 'Server', console: 'Server console' };

	function actor(e: AuditEntry): string {
		return e.actor_name || special[e.actor] || shortFingerprint(e.actor);
	}

	function value(v: unknown): string {
		if (v === null || v === undefined) return '—';
		if (typeof v === 'string') return v.length === 64 && /^[0-9a-f]+$/.test(v) ? shortFingerprint(v) : v;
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
						<td title={e.actor}>{actor(e)}</td>
						<td><code>{e.action}</code></td>
						<td class="details">
							{#each Object.entries(e.details ?? {}) as [k, v]}
								<span class="kv" title={typeof v === 'string' ? v : JSON.stringify(v)}><span class="muted">{k}</span> {value(v)}</span>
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
