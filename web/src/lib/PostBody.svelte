<script lang="ts">
	import { renderMarkdown } from './markdown.ts';

	let { body }: { body: string } = $props();

	// renderMarkdown escapes raw HTML, so this is safe.
	let html = $derived(renderMarkdown(body));
</script>

<div class="post-body">{@html html}</div>

<style>
	.post-body {
		line-height: 1.6;
		overflow-wrap: anywhere;
	}
	.post-body :global(:first-child) {
		margin-top: 0;
	}
	.post-body :global(:last-child) {
		margin-bottom: 0;
	}
	.post-body :global(h1),
	.post-body :global(h2),
	.post-body :global(h3),
	.post-body :global(h4) {
		font-family: var(--font-headings);
		margin: 1.2em 0 0.4em;
		line-height: 1.25;
	}
	.post-body :global(h1) {
		font-size: 1.35rem;
	}
	.post-body :global(h2) {
		font-size: 1.2rem;
	}
	.post-body :global(h3),
	.post-body :global(h4) {
		font-size: 1.05rem;
	}
	.post-body :global(img) {
		max-width: 100%;
		height: auto;
		border-radius: 6px;
	}
	.post-body :global(blockquote) {
		margin: 0.8em 0;
		padding: 0.1em 0 0.1em 0.9em;
		border-left: 3px solid var(--line-strong);
		color: var(--muted);
	}
	.post-body :global(pre) {
		padding: 0.7em 0.9em;
		background: var(--panel-raised);
		border-radius: 6px;
		overflow-x: auto;
	}
	.post-body :global(code) {
		font-family: var(--font-mono);
		font-size: 0.92em;
	}
	.post-body :global(:not(pre) > code) {
		padding: 0.1em 0.3em;
		background: var(--panel-raised);
		border-radius: 4px;
	}
	.post-body :global(hr) {
		border: 0;
		border-top: 1px solid var(--line);
		margin: 1.2em 0;
	}
	.post-body :global(table) {
		border-collapse: collapse;
	}
	.post-body :global(th),
	.post-body :global(td) {
		border: 1px solid var(--line);
		padding: 0.3em 0.6em;
	}
</style>
