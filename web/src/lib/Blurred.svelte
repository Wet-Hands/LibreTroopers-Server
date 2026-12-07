<script lang="ts">
	import { copy } from './admin/format.ts';

	// A value people shouldn't see over someone's shoulder or in a screen
	// share, such as a key fingerprint: blurred until clicked.
	let {
		value,
		short = true,
		what = 'Fingerprint',
		suffix = ''
	}: {
		value: string;
		/** Show the start and end only. */
		short?: boolean;
		/** What it is, for the buttons' labels and the copy message. */
		what?: string;
		/** Text after the value, shown even while blurred. */
		suffix?: string;
	} = $props();

	let shown = $state(false);
	let text = $derived(short && value.length > 16 ? `${value.slice(0, 8)}…${value.slice(-6)}` : value);
</script>

<span class="blurred">
	<button type="button" class="link mono value" class:hidden={!shown} aria-label={shown ? `Hide ${what.toLowerCase()} ${text}` : `Show ${what.toLowerCase()}`} title={shown ? 'Hide' : 'Show'} onclick={() => (shown = !shown)}>
		<span aria-hidden={!shown}>{text}</span>
	</button>{suffix}
	{#if shown}
		<button type="button" class="link copy" onclick={() => copy(value, `${what} copied`)}>Copy</button>
	{/if}
</span>

<style>
	.blurred {
		white-space: nowrap;
	}
	.value span {
		transition: filter 0.15s;
	}
	.value.hidden span {
		filter: blur(5px);
		user-select: none;
		-webkit-user-select: none;
	}
	.copy {
		margin-left: 0.4rem;
		font-size: 0.85em;
	}
	@media (prefers-reduced-motion: reduce) {
		.value span {
			transition: none;
		}
	}
</style>
