<script lang="ts">
	import '#lib/app.css';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import LoginPanel from '#lib/admin/LoginPanel.svelte';
	import Toasts from '#lib/admin/Toasts.svelte';
	import { session, setToken, takeLinkToken } from '#lib/session.svelte.ts';
	import { panel, refreshOverview } from '#lib/admin/state.svelte.ts';
	import { site, suppressCustomCss } from '#lib/site.svelte.ts';

	let { children } = $props();

	type View = 'checking' | 'login' | 'ready' | 'error';
	let view = $state<View>('checking');
	let notice = $state('');

	async function check() {
		if (!session.token) {
			view = 'login';
			return;
		}
		view = 'checking';
		try {
			await refreshOverview();
			notice = '';
			view = 'ready';
		} catch (err) {
			if (err instanceof ApiError && err.status === 403) {
				notice = "That account isn't a GM. Ask a GM to make you one.";
				setToken('');
				view = 'login';
			} else if (err instanceof ApiError && err.status === 401) {
				notice = 'Your session has ended. Log in again.';
				view = 'login';
			} else {
				notice = err instanceof Error ? err.message : String(err);
				view = 'error';
			}
		}
	}

	async function logout() {
		try {
			await api('POST', '/api/v1/auth/logout');
		} catch {
			// The session is forgotten either way.
		}
		setToken('');
		panel.overview = null;
		notice = 'You have logged out.';
		view = 'login';
	}

	onMount(() => {
		takeLinkToken();
		check();
	});

	// The GMs' custom CSS stays out of the admin panel unless they allow it,
	// so a mistake in it can't lock them out.
	$effect(() => {
		suppressCustomCss(!site.value?.custom_css_admin);
		return () => suppressCustomCss(false);
	});

	// Another tab, an expired session or a ban ends the session mid-use.
	$effect(() => {
		if (!session.token && view === 'ready') {
			notice = 'Your session has ended. Log in again.';
			view = 'login';
		}
	});

	const links = [
		{ href: '/admin', label: 'Overview' },
		{ href: '/admin/players', label: 'Players' },
		{ href: '/admin/invites', label: 'Invites' },
		{ href: '/admin/galaxy', label: 'Galaxy' },
		{ href: '/admin/posts', label: 'Posts' },
		{ href: '/admin/settings', label: 'Settings' },
		{ href: '/admin/signin', label: 'Sign-in' },
		{ href: '/admin/ai', label: 'AI assistants' },
		{ href: '/admin/audit', label: 'Audit log' }
	];

	function active(href: string) {
		const path = page.url.pathname.replace(/\/$/, '');
		return href === '/admin' ? path === '/admin' : path.startsWith(href);
	}

	let me = $derived(panel.overview?.me);
</script>

<svelte:head>
	<title>Admin · {site.value?.title ?? panel.overview?.galaxy_name ?? 'LibreTroopers'}</title>
</svelte:head>

<div class="app">
	{#if view === 'checking'}
		<p class="muted center">Loading…</p>
	{:else if view === 'login'}
		<LoginPanel onlogin={check} {notice} />
	{:else if view === 'error'}
		<div class="center">
			<p class="error-text">{notice}</p>
			<button onclick={check}>Try again</button>
		</div>
	{:else}
		<div class="shell">
			<aside>
				<div class="galaxy">{panel.overview?.galaxy_name}</div>
				<nav aria-label="Admin">
					{#each links as l}
						<a href={l.href} class:active={active(l.href)} aria-current={active(l.href) ? 'page' : undefined}>
							{l.label}
							{#if l.href === '/admin/players' && panel.overview?.players.pending}
								<span class="badge warn" title="Waiting for approval">{panel.overview.players.pending}</span>
							{/if}
						</a>
					{/each}
				</nav>
				<div class="me">
					<div>{me?.name || 'GM'}</div>
					{#if me && me.id !== 'console'}<a href="/account">Your account</a>{/if}
					<button class="link" onclick={logout}>Log out</button>
				</div>
			</aside>
			<section class="content">
				{@render children()}
			</section>
		</div>
	{/if}
	<Toasts />
</div>

<style>
	.center {
		text-align: center;
		margin-top: 4rem;
	}
	.shell {
		display: grid;
		grid-template-columns: 12rem 1fr;
		gap: 2rem;
		align-items: start;
	}
	aside {
		position: sticky;
		top: 1rem;
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	.galaxy {
		font-weight: 600;
		font-size: 1.05rem;
	}
	nav {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
	}
	nav a {
		display: flex;
		justify-content: space-between;
		align-items: center;
		padding: 0.45rem 0.7rem;
		border-radius: 6px;
		color: var(--muted);
		text-decoration: none;
	}
	nav a:hover {
		color: var(--text);
		background: var(--panel);
	}
	nav a.active {
		color: var(--text);
		background: var(--panel-raised);
	}
	.me {
		border-top: 1px solid var(--line);
		padding-top: 0.8rem;
		font-size: 0.9rem;
	}
	.content {
		min-width: 0;
	}
	@media (max-width: 760px) {
		.shell {
			grid-template-columns: 1fr;
			gap: 1rem;
		}
		aside {
			position: static;
		}
		nav {
			flex-direction: row;
			flex-wrap: wrap;
		}
	}
</style>
