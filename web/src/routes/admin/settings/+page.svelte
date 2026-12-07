<script lang="ts">
	import { onMount } from 'svelte';
	import { api, errorMessage, get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import SettingField from '#lib/admin/SettingField.svelte';
	import { notify, refreshOverview } from '#lib/admin/state.svelte.ts';
	import ThemePreview from '#lib/admin/ThemePreview.svelte';
	import { fontStack, reloadSite } from '#lib/site.svelte.ts';
	import type { AdminSetting, AdminSettings, SettingValue } from '#lib/types.ts';

	let data = $state<AdminSettings | null>(null);
	let values = $state<Record<string, SettingValue>>({});
	let names = $state<Record<string, string>>({});
	let busy = $state('');

	// A snapshot is a plain deep copy, safe to edit without touching the saved value.
	const copy = (v: SettingValue): SettingValue => $state.snapshot(v) as SettingValue;

	async function load() {
		const out = await act(() => get<AdminSettings>('/api/v1/admin/settings'));
		if (!out.ok) return;
		data = out.value;
		values = Object.fromEntries(out.value.settings.map((s) => [s.key, copy(s.value)]));
		const ps = await act(() => get<{ players: { id: string; name: string }[] }>('/api/v1/admin/players'));
		if (ps.ok) names = Object.fromEntries(ps.value.players.map((p) => [p.id, p.name]));
	}

	let groups = $derived.by(() => {
		const out: { name: string; settings: AdminSetting[] }[] = [];
		for (const s of data?.settings ?? []) {
			let g = out.find((x) => x.name === s.group);
			if (!g) out.push((g = { name: s.group, settings: [] }));
			g.settings.push(s);
		}
		return out;
	});

	const slug = (name: string) => 'g-' + name.toLowerCase().replace(/[^a-z0-9]+/g, '-');

	function parse(s: AdminSetting): SettingValue {
		const v = values[s.key];
		if (s.kind === 'boolean') return v === true;
		if (s.kind === 'integer' || s.kind === 'number') return Number(v);
		if (s.kind === 'term' || s.kind === 'list' || s.kind === 'links') return $state.snapshot(v) as SettingValue;
		return String(v);
	}

	function dirty(s: AdminSetting) {
		return JSON.stringify(parse(s)) !== JSON.stringify(s.value);
	}

	function replace(updated: AdminSetting) {
		if (!data) return;
		const i = data.settings.findIndex((x) => x.key === updated.key);
		if (i >= 0) data.settings[i] = updated;
		values[updated.key] = copy(updated.value);
	}

	async function changed(site: boolean) {
		act(refreshOverview);
		if (site) await reloadSite();
	}

	/** Saves every changed setting in the group. */
	async function saveGroup(e: SubmitEvent, settings: AdminSetting[]) {
		e.preventDefault();
		const todo = settings.filter(dirty);
		if (!todo.length) return;
		busy = 'save';
		let saved = 0;
		const failed: string[] = [];
		for (const s of todo) {
			try {
				replace(await api<AdminSetting>('PUT', `/api/v1/admin/settings/${s.key}`, { value: parse(s) }));
				saved++;
			} catch (err) {
				failed.push(`${s.label}: ${errorMessage(err)}`);
			}
		}
		busy = '';
		if (saved) notify(saved === 1 ? `${todo[0].label} saved` : `${saved} settings saved`);
		if (failed.length) notify(failed.length === 1 ? failed[0] : `${failed.length} settings weren't saved`, 'error', failed.length > 1 ? failed : undefined);
		await changed(todo.some((s) => s.site));
	}

	function undoGroup(settings: AdminSetting[]) {
		for (const s of settings) values[s.key] = copy(s.value);
	}

	async function reset(s: AdminSetting) {
		const out = await act(() => api<AdminSetting>('DELETE', `/api/v1/admin/settings/${s.key}`), s.site ? `${s.label} back to the default` : `${s.label} back to the config value`);
		if (out.ok) {
			replace(out.value);
			await changed(s.site);
		}
	}

	async function resetGroup(name: string, settings: AdminSetting[]) {
		const todo = settings.filter((s) => s.overridden);
		if (!todo.length || !confirm(`Put all ${todo.length} changed settings in ${name} back to their defaults?`)) return;
		busy = 'reset';
		for (const s of todo) {
			try {
				replace(await api<AdminSetting>('DELETE', `/api/v1/admin/settings/${s.key}`));
			} catch (err) {
				notify(`${s.label}: ${errorMessage(err)}`, 'error');
			}
		}
		busy = '';
		notify(`${name} back to the defaults`);
		await changed(todo.some((s) => s.site));
	}

	async function upload(s: AdminSetting, file: File) {
		busy = s.key;
		const out = await act(() => api<AdminSetting>('PUT', `/api/v1/admin/settings/${s.key}/file`, file), `${s.label} uploaded`);
		busy = '';
		if (out.ok) {
			replace(out.value);
			await changed(true);
		}
	}

	async function clearImage(s: AdminSetting) {
		busy = s.key;
		const out = await act(() => api<AdminSetting>('PUT', `/api/v1/admin/settings/${s.key}`, { value: '' }), `${s.label} removed`);
		busy = '';
		if (out.ok) {
			replace(out.value);
			await changed(true);
		}
	}

	function who(by: string | undefined) {
		if (!by) return '';
		if (by === 'console') return 'the server console';
		return names[by] || by.slice(0, 8);
	}

	/** A value short enough to show as the default or config value. */
	function shown(s: AdminSetting): string {
		const v = s.config_value;
		if (['image', 'list', 'links', 'text'].includes(s.kind)) return '';
		if (s.kind === 'term') {
			const t = v as { one: string; other: string };
			return `${t.one} / ${t.other}`;
		}
		if (v === '') return s.kind === 'font' ? 'same as the text font' : 'none';
		return String(v);
	}

	// The colour scheme a group previews.
	function palette(scheme: string): Record<string, string> {
		const prefix = `theme.${scheme}.`;
		return Object.fromEntries(Object.entries(values).filter(([k]) => k.startsWith(prefix)).map(([k, v]) => [k.slice(prefix.length), String(v)]));
	}

	onMount(load);
</script>

<h1>Settings</h1>

{#if data}
	<nav class="jump" aria-label="Setting groups">
		{#each groups as g (g.name)}<a href="#{slug(g.name)}">{g.name}</a>{/each}
		<a href="#config">Config file</a>
	</nav>

	{#each groups as g (g.name)}
		{@const changes = g.settings.filter(dirty).length}
		{@const overridden = g.settings.filter((s) => s.overridden).length}
		<form class="group card" id={slug(g.name)} onsubmit={(e) => saveGroup(e, g.settings)}>
			<header>
				<h2>{g.name}</h2>
				<div class="buttons">
					{#if overridden}<button type="button" class="small" disabled={!!busy} onclick={() => resetGroup(g.name, g.settings)}>Reset all</button>{/if}
					{#if changes}<button type="button" class="small" onclick={() => undoGroup(g.settings)}>Undo</button>{/if}
					<button type="submit" class="primary small" disabled={!changes || !!busy}>{changes > 1 ? `Save ${changes} changes` : 'Save'}</button>
				</div>
			</header>

			{#if g.name === 'Dark colours' || g.name === 'Light colours'}
				<ThemePreview colors={palette(g.name === 'Dark colours' ? 'dark' : 'light')} />
			{:else if g.name === 'Fonts'}
				{@const body = fontStack(String(values['font.body']))}
				{@const headings = values['font.headings'] ? fontStack(String(values['font.headings'])) : body}
				<div class="font-preview" style="font-family: {body}; font-size: {Number(values['font.size'])}px">
					<h3 style="font-family: {headings}">Liberate Ochre</h3>
					<p>The Brood holds Ochre, 63% liberated. Join a mission to push them back before the next turn.</p>
					<p class="sector" style="font-family: {headings}" class:caps={values['font.sector_labels_uppercase'] === true}>Dustway</p>
					<code style="font-family: {fontStack(String(values['font.mono']))}">496cf5e0…4487bf</code>
				</div>
			{/if}

			{#each g.settings as s (s.key)}
				<div class="setting" class:changed={dirty(s)}>
					<div class="info">
						<label for="s-{s.key}"><strong>{s.label}</strong></label>
						{#if s.help}<p class="muted small">{s.help}</p>{/if}
						{#if s.overridden}
							<p class="muted small">
								{#if shown(s)}{s.site ? 'Default' : 'Config'}: <code>{shown(s)}</code> ·{/if}
								changed by {who(s.updated_by)} <span title={when(s.updated_at)}>{ago(s.updated_at)}</span> ·
								<button type="button" class="link" disabled={!!busy} onclick={() => reset(s)}>{s.site ? 'Use the default' : 'Use config'}</button>
							</p>
						{/if}
					</div>
					<div class="control" class:wide={['list', 'links', 'text'].includes(s.kind)}>
						<SettingField setting={s} bind:value={values[s.key]} busy={busy === s.key} onfile={(f) => upload(s, f)} onclear={() => clearImage(s)} />
					</div>
				</div>
			{/each}
		</form>
	{/each}

	<h2 id="config">Config file</h2>
	<div class="table-wrap">
		<table>
			<tbody>
				{#each data.config as c (c.key)}
					<tr><td><code>{c.key}</code></td><td class="mono">{c.value}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
{:else}
	<p class="muted">Loading…</p>
{/if}

<style>
	.jump {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1rem;
		margin-bottom: 1rem;
		font-size: 0.9rem;
	}
	.group {
		margin-bottom: 1.2rem;
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		scroll-margin-top: 1rem;
	}
	.group header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		margin-bottom: 0.6rem;
		position: sticky;
		top: 0;
		z-index: 1;
		background: var(--panel);
		padding: 0.3rem 0;
	}
	.group h2 {
		margin: 0;
	}
	.buttons {
		display: flex;
		gap: 0.4rem;
	}
	.setting {
		display: flex;
		justify-content: space-between;
		gap: 0.6rem 1.5rem;
		align-items: flex-start;
		flex-wrap: wrap;
		padding: 0.7rem 0;
		border-top: 1px solid var(--line);
	}
	.setting.changed .info strong::after {
		content: ' •';
		color: var(--accent);
	}
	.info {
		flex: 1 1 18rem;
	}
	.info p {
		margin: 0.25rem 0 0;
	}
	.small {
		font-size: 0.82rem;
	}
	.control {
		flex: 0 1 26rem;
		display: flex;
		justify-content: flex-end;
	}
	.control.wide {
		flex: 1 1 26rem;
	}
	.control :global(select),
	.control :global(input[type='text']),
	.control :global(input[type='number']),
	.control :global(input:not([type])) {
		width: 14rem;
	}
	.control.wide :global(input:not([type])) {
		width: auto;
	}
	.font-preview {
		border: 1px solid var(--line);
		border-radius: 8px;
		padding: 0.8rem 1rem;
		margin-bottom: 0.4rem;
	}
	.font-preview h3 {
		margin: 0 0 0.4rem;
	}
	.font-preview p {
		margin: 0.3rem 0;
	}
	.font-preview .sector {
		color: var(--muted);
		font-weight: 600;
		letter-spacing: 0.04em;
	}
	.font-preview .sector.caps {
		text-transform: uppercase;
		letter-spacing: 0.14em;
	}
</style>
