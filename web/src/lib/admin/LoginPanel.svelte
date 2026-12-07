<script lang="ts">
	import { loadKey, loginWithKey } from './keylogin.ts';
	import { setToken } from './session.svelte.ts';

	let { onlogin, notice = '' }: { onlogin: () => void; notice?: string } = $props();

	let busy = $state(false);
	let error = $state('');
	let dragging = $state(false);
	let input: HTMLInputElement;

	async function useFile(file: File | undefined) {
		if (!file) return;
		error = '';
		busy = true;
		try {
			if (file.size > 64 * 1024) throw new Error("That file is too big to be a key file.");
			const key = await loadKey(await file.text());
			const { token } = await loginWithKey(key);
			setToken(token);
			onlogin();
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

<section class="login">
	<h1>GM admin panel</h1>
	{#if notice}
		<p class="notice">{notice}</p>
	{/if}

	<label
		class="drop"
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
		<strong>{busy ? 'Logging in…' : 'Log in with your key file'}</strong>
		<span>Drop it here or click to choose it.</span>
	</label>

	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}

	<details>
		<summary>Where is my key file?</summary>
		<p>
			It is the identity key your launcher made, usually <code>identity.key</code> in the launcher's user data folder
			(on Windows <code>%APPDATA%\Godot\app_userdata\&lt;launcher&gt;</code>, on Linux
			<code>~/.local/share/godot/app_userdata/&lt;launcher&gt;</code>).
		</p>
		<p>
			The key stays in this browser: it signs a login challenge here and is never uploaded. Your account must be a
			GM.
		</p>
		<p>
			Server operators can also log in without a key: run <code>libretroopers-server admin link</code> on the server
			and open the link it prints.
		</p>
	</details>
</section>

<style>
	.login {
		max-width: 32rem;
		margin: 3rem auto;
	}
	h1 {
		margin-top: 0;
	}
	.drop {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.4rem;
		padding: 2.5rem 1rem;
		border: 2px dashed var(--line-strong);
		border-radius: 10px;
		cursor: pointer;
		text-align: center;
		transition: border-color 0.15s, background 0.15s;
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
	}
	.error {
		color: var(--bad);
	}
	.notice {
		padding: 0.6rem 0.8rem;
		border-radius: 6px;
		background: var(--panel);
		border-left: 3px solid var(--warn);
	}
	details {
		margin-top: 1.5rem;
		color: var(--muted);
	}
	summary {
		cursor: pointer;
		color: var(--text);
	}
</style>
