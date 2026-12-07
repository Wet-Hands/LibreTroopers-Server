<script lang="ts">
	// The ways to sign in the galaxy offers: passkeys, the GM's sign-in
	// providers and launcher key files.
	import { errorMessage } from './api.ts';
	import KeyFile from './KeyFile.svelte';
	import { loginWithKey } from './keylogin.ts';
	import { passkeyLogin, passkeysSupported, startProvider } from './signin.ts';
	import type { Manifest, Session } from './types.ts';

	let {
		manifest,
		next = '',
		onsignin
	}: {
		manifest: Manifest;
		/** Where to come back to after a provider sign-in, which leaves the page. */
		next?: string;
		onsignin: (session: Session) => void;
	} = $props();

	let busy = $state('');
	let error = $state('');
	let canPasskey = $derived(manifest.auth.passkeys && passkeysSupported());

	async function run(what: string, fn: () => Promise<void>) {
		error = '';
		busy = what;
		try {
			await fn();
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = '';
		}
	}

	const withPasskey = () => run('passkey', async () => onsignin(await passkeyLogin()));
	const withProvider = (id: string) => run(id, () => startProvider(id, next || undefined));
</script>

<div class="signin">
	{#if canPasskey || manifest.auth.providers.length}
		<div class="methods">
			{#if canPasskey}
				<button class="method primary" disabled={!!busy} onclick={withPasskey}>
					{busy === 'passkey' ? 'Waiting for your passkey…' : 'Sign in with a passkey'}
				</button>
			{/if}
			{#each manifest.auth.providers as p (p.id)}
				<button class="method" disabled={!!busy} onclick={() => withProvider(p.id)}>
					{busy === p.id ? `Going to ${p.name}…` : `Continue with ${p.name}`}
				</button>
			{/each}
		</div>
		<div class="or"><span>or use your launcher's key file</span></div>
	{/if}

	<KeyFile label="Sign in with your key file" busyLabel="Signing in…" onkey={async (key) => onsignin(await loginWithKey(key))} />

	{#if error}
		<p class="error-text" role="alert">{error}</p>
	{/if}
</div>

<style>
	.signin {
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
	}
	.methods {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}
	.method {
		padding: 0.65rem 1rem;
		font-size: 1rem;
	}
	.or {
		display: flex;
		align-items: center;
		gap: 0.7rem;
		color: var(--muted);
		font-size: 0.88rem;
	}
	.or::before,
	.or::after {
		content: '';
		flex: 1;
		border-top: 1px solid var(--line);
	}
</style>
