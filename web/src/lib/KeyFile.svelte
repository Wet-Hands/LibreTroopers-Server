<script lang="ts">
	// Picks a launcher key file and hands the loaded key to onkey. The key
	// stays in the browser.
	import { loadKey, type LoadedKey } from './keylogin.ts';

	let {
		label,
		busyLabel = 'Working…',
		onkey,
		compact = false
	}: { label: string; busyLabel?: string; onkey: (key: LoadedKey) => Promise<void>; compact?: boolean } = $props();

	let busy = $state(false);
	let error = $state('');
	let dragging = $state(false);
	let input: HTMLInputElement;

	async function useFile(file: File | undefined) {
		if (!file) return;
		error = '';
		busy = true;
		try {
			if (file.size > 64 * 1024) throw new Error('That file is too big to be a key file.');
			await onkey(await loadKey(await file.text()));
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
			input.value = '';
		}
	}

	function drop(e: DragEvent) {
		e.preventDefault();
		dragging = false;
		useFile(e.dataTransfer?.files[0]);
	}
</script>

<label
	class="drop"
	class:compact
	class:dragging
	class:busy
	ondragover={(e) => {
		e.preventDefault();
		dragging = true;
	}}
	ondragleave={() => (dragging = false)}
	ondrop={drop}
>
	<input bind:this={input} type="file" accept=".key,.pem,text/plain" disabled={busy} onchange={(e) => useFile(e.currentTarget.files?.[0])} />
	<strong>{busy ? busyLabel : label}</strong>
	<span>identity.key</span>
</label>
{#if error}
	<p class="error-text" role="alert">{error}</p>
{/if}

<style>
	.drop {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.3rem;
		padding: 1.6rem 1rem;
		border: 2px dashed var(--line-strong);
		border-radius: 10px;
		cursor: pointer;
		text-align: center;
		transition:
			border-color 0.15s,
			background 0.15s;
	}
	.drop.compact {
		padding: 0.9rem 1rem;
	}
	.drop:hover,
	.drop.dragging {
		border-color: var(--accent);
		background: var(--panel);
	}
	.drop.busy {
		cursor: progress;
		opacity: 0.7;
	}
	.drop input {
		position: absolute;
		width: 1px;
		height: 1px;
		opacity: 0;
	}
	.drop span {
		color: var(--muted);
		font-size: 0.9em;
	}
</style>
