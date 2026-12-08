<script lang="ts">
	// A clan's logo, or its tag on a plain tile when it has none.
	let { url = '', tag, size = 3 }: { url?: string; tag: string; size?: number } = $props();
</script>

{#if url}
	<img class="clan-logo" src={url} alt="" style="--size: {size}rem" />
{:else}
	<span class="clan-logo empty" style="--size: {size}rem" aria-hidden="true">{tag}</span>
{/if}

<style>
	.clan-logo {
		width: var(--size);
		height: var(--size);
		border-radius: 8px;
		object-fit: cover;
		flex-shrink: 0;
		background: var(--panel-raised);
	}
	.empty {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		font-family: var(--font-headings);
		font-weight: 700;
		font-size: calc(var(--size) * 0.28);
		letter-spacing: 0.04em;
		color: var(--muted);
		border: 1px solid var(--line);
	}
</style>
