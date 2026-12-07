<script lang="ts">
	import { contrast, onColor } from '../contrast.ts';

	/** The scheme's colours as they stand in the form, saved or not. */
	let { colors }: { colors: Record<string, string> } = $props();

	let c = $derived((name: string) => colors[name] ?? '#888888');
	let style = $derived(
		[
			['--bg', c('background')],
			['--panel', c('panel')],
			['--panel-raised', c('panel_raised')],
			['--line', c('line')],
			['--text', c('text')],
			['--muted', c('muted')],
			['--accent', c('accent')],
			['--on-accent', onColor(c('accent'))],
			['--good', c('good')],
			['--warn', c('warn')],
			['--bad', c('bad')]
		]
			.map(([k, v]) => `${k}: ${v}`)
			.join('; ')
	);

	// Pairs people read, and the contrast each needs (WCAG AA).
	let checks = $derived(
		[
			{ what: 'Text on the page', fg: 'text', bg: 'background', need: 4.5 },
			{ what: 'Text on cards', fg: 'text', bg: 'panel', need: 4.5 },
			{ what: 'Secondary text on cards', fg: 'muted', bg: 'panel', need: 4.5 },
			{ what: 'Links on the page', fg: 'accent', bg: 'background', need: 4.5 },
			{ what: 'Text on buttons', fg: 'text', bg: 'panel_raised', need: 4.5 },
			{ what: 'Good on cards', fg: 'good', bg: 'panel', need: 3 },
			{ what: 'Warning on cards', fg: 'warn', bg: 'panel', need: 3 },
			{ what: 'Bad on cards', fg: 'bad', bg: 'panel', need: 3 }
		].map((x) => ({ ...x, ratio: contrast(c(x.fg), c(x.bg)) }))
	);
	let weak = $derived(checks.filter((x) => x.ratio < x.need));
</script>

<div class="preview" {style}>
	<div class="page">
		<div class="card">
			<strong>Planet Ochre</strong>
			<p>Held by The Brood. <span class="muted">Last turn 3 minutes ago.</span></p>
			<p><a href={'#'} onclick={(e) => e.preventDefault()}>A link</a></p>
			<div class="line">
				<span class="btn primary">Save</span>
				<span class="btn">Cancel</span>
				<span class="badge good">Active</span>
				<span class="badge warn">Waiting</span>
				<span class="badge bad">Banned</span>
			</div>
		</div>
	</div>
</div>
{#if weak.length}
	<ul class="warnings">
		{#each weak as w}
			<li>{w.what}: {w.ratio.toFixed(1)}:1, hard to read (aim for at least {w.need}:1).</li>
		{/each}
	</ul>
{:else}
	<p class="ok">All text stands out enough from its background.</p>
{/if}

<style>
	.preview {
		border-radius: 8px;
		overflow: hidden;
		border: 1px solid var(--line);
	}
	.page {
		background: var(--bg);
		color: var(--text);
		padding: 1rem;
	}
	.card {
		background: var(--panel);
		border: 1px solid var(--line);
		border-radius: 8px;
		padding: 0.8rem 1rem;
	}
	.card p {
		margin: 0.35rem 0;
	}
	.muted {
		color: var(--muted);
	}
	a {
		color: var(--accent);
	}
	.line {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		align-items: center;
		margin-top: 0.5rem;
	}
	.btn {
		background: var(--panel-raised);
		border: 1px solid color-mix(in srgb, var(--muted) 40%, transparent);
		border-radius: 6px;
		padding: 0.25rem 0.7rem;
		color: var(--text);
	}
	.btn.primary {
		background: var(--accent);
		border-color: var(--accent);
		color: var(--on-accent);
		font-weight: 600;
	}
	.badge {
		border-radius: 999px;
		padding: 0 0.5rem;
		font-size: 0.8rem;
		border: 1px solid;
	}
	.badge.good {
		color: var(--good);
	}
	.badge.warn {
		color: var(--warn);
	}
	.badge.bad {
		color: var(--bad);
	}
	.warnings {
		color: var(--warn);
		font-size: 0.85rem;
		margin: 0.5rem 0 0;
		padding-left: 1.1rem;
	}
	.ok {
		color: var(--muted);
		font-size: 0.85rem;
		margin: 0.5rem 0 0;
	}
</style>
