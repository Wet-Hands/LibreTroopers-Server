<script lang="ts">
	import { dismiss, toasts } from './state.svelte.ts';
</script>

<div class="toasts" aria-live="polite">
	{#each toasts as t (t.id)}
		<div class="toast {t.kind}" role={t.kind === 'error' ? 'alert' : 'status'}>
			<span>{t.text}</span>
			{#if t.detail}
				<ul>
					{#each t.detail as d}<li>{d}</li>{/each}
				</ul>
			{/if}
			<button class="x" aria-label="Dismiss" onclick={() => dismiss(t.id)}>×</button>
		</div>
	{/each}
</div>

<style>
	.toasts {
		position: fixed;
		right: 1rem;
		bottom: 1rem;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		z-index: 50;
		max-width: min(28rem, calc(100vw - 2rem));
	}
	.toast {
		position: relative;
		padding: 0.7rem 2.2rem 0.7rem 0.9rem;
		border-radius: 8px;
		background: var(--panel-raised);
		border-left: 4px solid var(--good);
		box-shadow: 0 6px 24px #0008;
	}
	.toast.error {
		border-left-color: var(--bad);
	}
	ul {
		margin: 0.4rem 0 0;
		padding-left: 1.1rem;
		color: var(--muted);
	}
	.x {
		position: absolute;
		top: 0.3rem;
		right: 0.4rem;
		background: none;
		border: 0;
		color: var(--muted);
		font-size: 1.2rem;
		cursor: pointer;
	}
</style>
