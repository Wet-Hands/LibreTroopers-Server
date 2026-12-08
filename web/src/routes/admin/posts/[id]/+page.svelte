<script lang="ts">
	import { beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { fromLocalInput, stateBadges, stateLabels, timeZone, toLocalInput, writer } from '#lib/admin/posts.ts';
	import { can, panel } from '#lib/admin/state.svelte.ts';
	import PostBody from '#lib/PostBody.svelte';
	import type { AdminPost, PostDraft } from '#lib/types.ts';

	const MAX_TITLE = 200;
	const MAX_BODY = 40_000;

	let id = $derived(page.params.id ?? 'new');
	let isNew = $derived(id === 'new');

	let post = $state<AdminPost | null>(null);
	let loaded = $state(false);
	let title = $state('');
	let body = $state('');
	let pinned = $state(false);
	let scheduleAt = $state('');
	let view = $state<'write' | 'preview'>('write');
	let busy = $state(false);

	// What the form held when it was loaded or last saved.
	let saved = $state('');
	const snapshot = () => JSON.stringify([title, body, pinned, scheduleAt]);
	let dirty = $derived(loaded && snapshot() !== saved);

	function fill(p: AdminPost | null) {
		post = p;
		title = p?.title ?? '';
		body = p?.body ?? '';
		pinned = p?.pinned ?? false;
		scheduleAt = p && (p.state === 'scheduled' || p.state === 'draft') ? toLocalInput(p.publish_at) : '';
		saved = snapshot();
		loaded = true;
	}

	// Loads the post whenever the address changes, and only then: fill
	// reads the form, which mustn't make typing reload it.
	$effect(() => {
		const current = id;
		untrack(() => {
			if (current === 'new') {
				fill(null);
				return;
			}
			if (post?.id === Number(current)) return; // just saved as new
			loaded = false;
			act(() => get<AdminPost>(`/api/v1/admin/posts/${encodeURIComponent(current)}`)).then((out) => {
				if (out.ok && id === current) fill(out.value);
			});
		});
	});

	let current = $derived<AdminPost['state']>(post?.state ?? 'draft');
	// Without Publish posts, only drafts of one's own can be changed.
	let canPublish = $derived(can('publish_posts'));
	let editable = $derived(canPublish || !post || (post.status === 'draft' && post.created_by === panel.overview?.me.id));
	let scheduleIso = $derived(fromLocalInput(scheduleAt));
	let scheduleInPast = $derived(scheduleIso !== null && new Date(scheduleIso).getTime() < Date.now());
	let bytes = $derived(new TextEncoder().encode(body).length);
	let problem = $derived(
		!title.trim()
			? 'Give the post a title.'
			: title.trim().length > MAX_TITLE
				? `The title is too long (at most ${MAX_TITLE} characters).`
				: bytes > MAX_BODY
					? 'The post is too long.'
					: ''
	);

	async function send(draft: Omit<PostDraft, 'title' | 'body' | 'pinned'>, done: string) {
		if (problem) return;
		if (draft.status === 'published' && !body.trim()) {
			act(() => Promise.reject(new Error('Write something before publishing.')));
			return;
		}
		busy = true;
		const full: PostDraft = { title, body, pinned, ...draft };
		const out = await act(
			() => (isNew ? api<AdminPost>('POST', '/api/v1/admin/posts', full) : api<AdminPost>('PUT', `/api/v1/admin/posts/${id}`, full)),
			done
		);
		busy = false;
		if (!out.ok) return;
		fill(out.value);
		if (isNew) await goto(`/admin/posts/${out.value.id}`, { replaceState: true });
	}

	// The actions each state offers.
	const saveDraft = () => send({ status: 'draft', publish_at: scheduleIso }, 'Draft saved');
	const publishNow = () => send({ status: 'published', publish_now: true }, 'Published');
	const schedule = () => send({ status: 'published', publish_at: scheduleIso }, `Scheduled for ${when(scheduleIso)}`);
	const saveChanges = () =>
		send({ status: 'published', publish_at: current === 'scheduled' ? scheduleIso : post?.publish_at }, 'Saved');
	const toDrafts = () =>
		send({ status: 'draft', publish_at: current === 'scheduled' ? scheduleIso : null }, 'Moved to drafts: players no longer see it');
	const archive = () => send({ status: 'archived' }, 'Archived: players no longer see it');

	async function remove() {
		if (!post || !confirm(`Delete "${post.title}" for good? Archiving hides it and keeps it.`)) return;
		busy = true;
		const out = await act(() => api('DELETE', `/api/v1/admin/posts/${post!.id}`), 'Post deleted');
		busy = false;
		if (out.ok) {
			saved = snapshot();
			await goto('/admin/posts');
		}
	}

	beforeNavigate((nav) => {
		if (dirty && !busy && !confirm('Leave without saving your changes?')) nav.cancel();
	});
	$effect(() => {
		if (!dirty) return;
		const warn = (e: BeforeUnloadEvent) => e.preventDefault();
		window.addEventListener('beforeunload', warn);
		return () => window.removeEventListener('beforeunload', warn);
	});
</script>

<p><a href="/admin/posts">← Posts</a></p>

{#if !loaded}
	<p class="muted">Loading…</p>
{:else}
	<div class="heading">
		<h1>{isNew ? 'New post' : 'Edit post'}</h1>
		{#if post}
			<span class="badge {stateBadges[current]}">{stateLabels[current]}</span>
			{#if dirty}<span class="badge">Unsaved changes</span>{/if}
		{/if}
	</div>
	{#if post}
		<p class="muted small">
			{#if current === 'published'}Published {when(post.publish_at)}.{:else if current === 'scheduled'}Goes out {when(post.publish_at)} ({ago(post.publish_at)}).{:else if current === 'archived'}Hidden from players.{:else}Only GMs can see drafts.{/if}
			Written by {writer(post.created_by, post.created_by_name)} {ago(post.created_at)}{#if post.updated_at !== post.created_at}, last changed by {writer(post.updated_by, post.updated_by_name)} {ago(post.updated_at)}{/if}.
			{#if current === 'published'}<a href="/news/{post.id}">See it on the website</a>{/if}
		</p>
	{/if}

	<div class="editor card">
		<label class="field">
			<span>Title</span>
			<input bind:value={title} maxlength={MAX_TITLE} required placeholder="What happened?" />
		</label>

		<div class="tabs" role="tablist">
			<button role="tab" aria-selected={view === 'write'} class:active={view === 'write'} onclick={() => (view = 'write')}>Write</button>
			<button role="tab" aria-selected={view === 'preview'} class:active={view === 'preview'} onclick={() => (view = 'preview')}>Preview</button>
		</div>
		{#if view === 'write'}
			<textarea bind:value={body} rows="16" aria-label="Post" placeholder="Write the post here."></textarea>
			<p class="muted small help">
				Markdown: **bold**, *italic*, [link text](https://example.com), # Heading, - list item, &gt; quote, ![image](https://…).
				{#if bytes > MAX_BODY * 0.8}<span class:error-text={bytes > MAX_BODY}>{bytes.toLocaleString()} of {MAX_BODY.toLocaleString()} bytes.</span>{/if}
			</p>
		{:else}
			<div class="preview">
				{#if title.trim()}<h2>{title}</h2>{/if}
				{#if body.trim()}<PostBody {body} />{:else}<p class="muted">Nothing to preview yet.</p>{/if}
			</div>
		{/if}

		<label class="check">
			<input type="checkbox" bind:checked={pinned} />
			Pin to the top of the news
		</label>

		{#if current !== 'published' && current !== 'archived'}
			<label class="field schedule">
				<span>{current === 'scheduled' ? 'Goes out at' : 'Schedule for'}</span>
				<input type="datetime-local" bind:value={scheduleAt} />
				<small>
					Your time zone: {timeZone}.
					{#if scheduleInPast}<span class="error-text">That time has passed.</span>{:else if current === 'draft' && scheduleIso}A draft doesn't go out until you press Schedule.{/if}
				</small>
			</label>
		{/if}

		{#if problem && (title || body)}<p class="error-text small">{problem}</p>{/if}

		<div class="actions">
			{#if !canPublish}
				{#if editable}
					<button class="primary" onclick={saveDraft} disabled={busy || !!problem || (!dirty && !isNew)}>Save draft</button>
					<span class="muted small">Someone who can publish posts sends it out.</span>
				{:else}
					<span class="muted small">Only someone who can publish posts can change this post.</span>
				{/if}
			{:else if current === 'draft'}
				<button class="primary" onclick={publishNow} disabled={busy || !!problem}>Publish now</button>
				<button onclick={schedule} disabled={busy || !!problem || !scheduleIso || scheduleInPast} title={scheduleIso ? '' : 'Pick a time first'}>Schedule</button>
				<button onclick={saveDraft} disabled={busy || !!problem || (!dirty && !isNew)}>Save draft</button>
			{:else if current === 'scheduled'}
				<button class="primary" onclick={saveChanges} disabled={busy || !!problem || !scheduleIso || scheduleInPast || !dirty}>Save</button>
				<button onclick={publishNow} disabled={busy || !!problem}>Publish now</button>
				<button onclick={toDrafts} disabled={busy || !!problem}>Move to drafts</button>
			{:else if current === 'published'}
				<button class="primary" onclick={saveChanges} disabled={busy || !!problem || !dirty}>Save</button>
				<button onclick={toDrafts} disabled={busy || !!problem}>Unpublish</button>
				<button onclick={archive} disabled={busy || !!problem}>Archive</button>
			{:else}
				<button class="primary" onclick={publishNow} disabled={busy || !!problem}>Publish again</button>
				<button onclick={toDrafts} disabled={busy || !!problem}>Move to drafts</button>
				<button onclick={saveDraft} disabled={busy || !!problem || !dirty}>Save</button>
			{/if}
			<span class="spacer"></span>
			{#if post && editable}<button class="danger" onclick={remove} disabled={busy}>Delete</button>{/if}
		</div>
	</div>
{/if}

<style>
	.heading {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	.heading h1 {
		margin: 0;
	}
	.editor {
		max-width: 52rem;
	}
	.editor input:not([type='checkbox']),
	.editor textarea {
		width: 100%;
		box-sizing: border-box;
	}
	textarea {
		font-family: var(--font-mono);
		font-size: 0.92rem;
		line-height: 1.5;
		resize: vertical;
	}
	.help {
		margin: 0.3rem 0 0.8rem;
	}
	.preview {
		min-height: 12rem;
		padding: 0.8rem 1rem;
		border: 1px solid var(--line);
		border-radius: 6px;
		margin-bottom: 0.8rem;
	}
	.preview h2 {
		margin-top: 0;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 0.4rem 0 0.8rem;
	}
	.schedule input {
		max-width: 16rem;
	}
	.actions {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		align-items: center;
		margin-top: 0.8rem;
	}
	.actions .spacer {
		flex: 1;
	}
</style>
