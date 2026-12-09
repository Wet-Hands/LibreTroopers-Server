<script lang="ts">
	import '#lib/app.css';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import LoginPanel from '#lib/admin/LoginPanel.svelte';
	import Toasts from '#lib/admin/Toasts.svelte';
	import { session, setToken, takeLinkToken } from '#lib/session.svelte.ts';
	import { can, panel, refreshOverview } from '#lib/admin/state.svelte.ts';
	import type { Permission } from '#lib/types.ts';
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
				notice = "That account's roles don't include the admin panel. Ask a GM for a role that does.";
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

	// Each page, and the permissions that open it.
	const allLinks: { href: string; label: string; perms: Permission[] }[] = [
		{ href: '/admin', label: 'Overview', perms: [] },
		{ href: '/admin/players', label: 'Players', perms: ['approve_players', 'ban_players', 'manage_accounts', 'manage_roles'] },
		{ href: '/admin/roles', label: 'Roles', perms: ['manage_roles'] },
		{ href: '/admin/invites', label: 'Invites', perms: ['manage_invites'] },
		{ href: '/admin/war', label: 'War', perms: ['manage_war'] },
		{ href: '/admin/galaxy', label: 'Galaxy', perms: ['manage_galaxy', 'manage_war'] },
		{ href: '/admin/posts', label: 'Posts', perms: ['write_posts', 'publish_posts'] },
		{ href: '/admin/settings', label: 'Settings', perms: ['manage_settings', 'manage_signin'] },
		{ href: '/admin/signin', label: 'Sign-in', perms: ['manage_signin'] },
		{ href: '/admin/ai', label: 'AI assistants', perms: ['manage_ai'] },
		{ href: '/admin/audit', label: 'Audit log', perms: ['view_audit'] }
	];
	let links = $derived(allLinks.filter((l) => l.perms.length === 0 || can(...l.perms)));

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
