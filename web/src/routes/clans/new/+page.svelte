<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, errorMessage } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { site } from '#lib/site.svelte.ts';
	import type { ClanDetail, JoinMode } from '#lib/types.ts';

	let name = $state('');
	let tag = $state('');
	let description = $state('');
	let joinMode = $state<JoinMode>('request');
	let error = $state('');
	let busy = $state(false);

	// Suggests a tag from the name's initials until one is typed.
	let tagTouched = $state(false);
	$effect(() => {
		if (tagTouched) return;
		const initials = name
			.split(/\s+/)
			.map((w) => w.replace(/[^A-Za-z0-9]/g, '').charAt(0))
			.join('')
			.toUpperCase()
			.slice(0, 5);
		tag = initials.length >= 2 ? initials : name.replace(/[^A-Za-z0-9]/g, '').toUpperCase().slice(0, 3);
	});

	async function found(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const c = await api<ClanDetail>('POST', '/api/v1/clans', { name, tag, description, join_mode: joinMode });
			await goto(`/clans/${c.id}`);
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>Found a clan · {site.value?.title ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app new">
	<p><a href="/clans">← {site.value?.nav.clans ?? 'Clans'}</a></p>
	<h1>Found a clan</h1>
	{#if !session.token}
		<p><a href="/login?next=/clans/new">Sign in</a> to found a clan.</p>
	{:else}
		<form class="card" onsubmit={found}>
			<label class="field">
				<span>Name</span>
				<input bind:value={name} minlength="3" maxlength="32" required placeholder="Orion Rangers" />
			</label>
			<label class="field">
				<span>Tag</span>
				<input class="tag" bind:value={tag} oninput={() => (tagTouched = true)} maxlength="5" required pattern="[A-Za-z0-9]{'{'}2,5{'}'}" />
				<small>2 to 5 letters and digits, shown as [{tag.toUpperCase() || 'TAG'}] next to members' names.</small>
			</label>
			<label class="field">
				<span>Description</span>
				<textarea bind:value={description} rows="4" maxlength="1000" placeholder="What your clan is about."></textarea>
			</label>
			<fieldset>
				<legend>Who can join</legend>
				<label><input type="radio" bind:group={joinMode} value="open" /> Anyone, at once</label>
				<label><input type="radio" bind:group={joinMode} value="request" /> Players who ask, once you accept them</label>
				<label><input type="radio" bind:group={joinMode} value="invite" /> Only players with an invite code</label>
			</fieldset>
			{#if error}<p class="error-text">{error}</p>{/if}
			<button type="submit" class="primary" disabled={busy}>Found the clan</button>
			<p class="muted small">You lead the clan. You can change all of this later.</p>
		</form>
	{/if}
</div>

<style>
	.new {
		max-width: 36rem;
		margin: 0 auto;
	}
	input:not([type='radio']),
	textarea {
		width: 100%;
		box-sizing: border-box;
	}
	.tag {
		max-width: 8rem;
		text-transform: uppercase;
	}
	fieldset {
		border: 1px solid var(--line);
		border-radius: 8px;
		padding: 0.5rem 0.8rem;
		margin: 0 0 1rem;
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
	}
	legend {
		color: var(--muted);
		font-size: 0.85rem;
	}
</style>
