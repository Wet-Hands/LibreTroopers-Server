<script lang="ts">
	// A role's name in its color, as a small pill.
	let { name, color = '', ended = false, title = '' }: { name: string; color?: string; ended?: boolean; title?: string } = $props();
</script>

<span class="role-badge" class:ended style={color ? `--role: ${color}` : ''} {title}>{name}</span>

<style>
	.role-badge {
		--role: var(--muted);
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		padding: 0.05rem 0.5rem;
		border-radius: 999px;
		border: 1px solid color-mix(in srgb, var(--role) 55%, transparent);
		background: color-mix(in srgb, var(--role) 16%, transparent);
		color: var(--text);
		font-size: 0.8rem;
		line-height: 1.5;
		white-space: nowrap;
	}
	.role-badge::before {
		content: '';
		width: 0.5rem;
		height: 0.5rem;
		border-radius: 50%;
		background: var(--role);
	}
	.ended {
		opacity: 0.55;
		text-decoration: line-through;
	}
</style>
