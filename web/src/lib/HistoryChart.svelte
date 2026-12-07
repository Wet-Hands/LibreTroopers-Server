<script lang="ts">
	import { day, when } from './admin/format.ts';
	import { cap, num, term, word } from './site.svelte.ts';
	import type { HistoryPoint } from './types.ts';

	let {
		points,
		color,
		factionNames
	}: {
		points: HistoryPoint[];
		color: string;
		factionNames: Record<string, string>;
	} = $props();

	const H = 150;
	const M = { top: 8, right: 8, bottom: 22, left: 34 };

	let width = $state(320);
	let hover = $state<number | null>(null);

	let times = $derived(points.map((p) => new Date(p.recorded_at).getTime()));
	let t0 = $derived(times[0] ?? 0);
	let t1 = $derived(times[times.length - 1] ?? 1);
	let x = $derived((t: number) => M.left + (t1 > t0 ? ((t - t0) / (t1 - t0)) * (width - M.left - M.right) : (width - M.left - M.right) / 2));
	const y = (v: number) => M.top + (1 - v / 100) * (H - M.top - M.bottom);

	let path = $derived(points.map((p, i) => `${i ? 'L' : 'M'} ${x(times[i]).toFixed(1)} ${y(p.liberation).toFixed(1)}`).join(' '));

	// Where the planet changed hands.
	let captures = $derived(points.flatMap((p, i) => (i > 0 && p.owner !== points[i - 1].owner ? [{ i, owner: p.owner }] : [])));

	const short = (t: number) => day(t);
	const full = (t: number) => when(new Date(t).toISOString());

	function move(e: PointerEvent) {
		const box = (e.currentTarget as SVGElement).getBoundingClientRect();
		const px = e.clientX - box.left;
		let best = 0;
		for (let i = 1; i < points.length; i++) {
			if (Math.abs(x(times[i]) - px) < Math.abs(x(times[best]) - px)) best = i;
		}
		hover = best;
	}
</script>

<div class="chart" bind:clientWidth={width}>
	<svg {width} height={H} role="img" aria-label="{cap(word('liberation'))} over time" onpointermove={move} onpointerleave={() => (hover = null)}>
		{#each [0, 50, 100] as v}
			<line class="grid" x1={M.left} x2={width - M.right} y1={y(v)} y2={y(v)} />
			<text class="axis" x={M.left - 6} y={y(v)} dy="0.32em" text-anchor="end">{v}%</text>
		{/each}
		{#each captures as c}
			<line class="capture" x1={x(times[c.i])} x2={x(times[c.i])} y1={M.top} y2={H - M.bottom} />
		{/each}
		<path d={path} stroke={color} />
		{#if points.length === 1}
			<circle cx={x(times[0])} cy={y(points[0].liberation)} r="4" fill={color} />
		{/if}
		<text class="axis" x={M.left} y={H - 6}>{short(t0)}</text>
		{#if t1 > t0}
			<text class="axis" x={width - M.right} y={H - 6} text-anchor="end">{short(t1)}</text>
		{/if}
		{#if hover !== null}
			{@const hx = x(times[hover])}
			<line class="crosshair" x1={hx} x2={hx} y1={M.top} y2={H - M.bottom} />
			<circle cx={hx} cy={y(points[hover].liberation)} r="4.5" fill={color} class="marker" />
		{/if}
	</svg>
	{#if hover !== null}
		{@const p = points[hover]}
		<div class="tip" style="left: {Math.min(Math.max(x(times[hover]), 70), width - 70)}px">
			<strong>{num(Math.round(p.liberation * 10) / 10)}%</strong>
			<span>{factionNames[p.owner] ?? p.owner}</span>
			<span class="muted">{full(times[hover])}</span>
		</div>
	{/if}
</div>

{#if captures.length}
	<ul class="captures">
		{#each captures as c}
			<li>{factionNames[c.owner] ?? c.owner} took the {term('planet')} on {full(times[c.i])}</li>
		{/each}
	</ul>
{/if}

<details>
	<summary>Show as a table</summary>
	<div class="table-wrap">
		<table>
			<thead><tr><th>Time</th><th>{cap(word('liberation'))}</th><th>Held by</th></tr></thead>
			<tbody>
				{#each [...points].reverse() as p (p.tick)}
					<tr><td>{full(new Date(p.recorded_at).getTime())}</td><td>{num(Math.round(p.liberation * 10) / 10)}%</td><td>{factionNames[p.owner] ?? p.owner}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</details>

<style>
	.chart {
		position: relative;
	}
	svg {
		display: block;
		touch-action: pan-y;
	}
	path {
		fill: none;
		stroke-width: 2;
		stroke-linejoin: round;
	}
	.grid {
		stroke: var(--line);
	}
	.capture {
		stroke: var(--muted);
		stroke-dasharray: 3 3;
	}
	.crosshair {
		stroke: var(--muted);
	}
	.marker {
		stroke: var(--panel);
		stroke-width: 2;
	}
	.axis {
		fill: var(--muted);
		font-size: 11px;
	}
	.tip {
		position: absolute;
		top: 0;
		transform: translateX(-50%);
		background: var(--panel-raised);
		border: 1px solid var(--line-strong);
		border-radius: 6px;
		padding: 0.3rem 0.55rem;
		font-size: 0.8rem;
		display: flex;
		flex-direction: column;
		pointer-events: none;
		white-space: nowrap;
	}
	.captures {
		margin: 0.5rem 0 0;
		padding-left: 1.1rem;
		font-size: 0.85rem;
	}
	details {
		margin-top: 0.5rem;
		font-size: 0.85rem;
	}
	summary {
		cursor: pointer;
		color: var(--muted);
	}
	details .table-wrap {
		max-height: 14rem;
		overflow: auto;
		margin-top: 0.4rem;
	}
</style>
