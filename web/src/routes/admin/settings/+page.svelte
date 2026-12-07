<script lang="ts">
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.ts';
	import { act, ago, when } from '#lib/admin/format.ts';
	import { refreshOverview } from '#lib/admin/state.svelte.ts';
	import type { AdminSetting, AdminSettings, SettingValue } from '#lib/types.ts';

	let data = $state<AdminSettings | null>(null);
	let values = $state<Record<string, SettingValue>>({});
	let names = $state<Record<string, string>>({});

	async function load() {
		const out = await act(() => get<AdminSettings>('/api/v1/admin/settings'));
		if (!out.ok) return;
		data = out.value;
		values = Object.fromEntries(out.value.settings.map((s) => [s.key, s.value]));
		const ps = await act(() => get<{ players: { id: string; name: string }[] }>('/api/v1/admin/players'));
		if (ps.ok) names = Object.fromEntries(ps.value.players.map((p) => [p.id, p.name]));
	}

	function dirty(s: AdminSetting) {
		return String(values[s.key]) !== String(s.value);
	}

	function parse(s: AdminSetting): SettingValue {
		const v = values[s.key];
		if (s.kind === 'boolean') return v === true;
		return s.kind === 'integer' || s.kind === 'number' ? Number(v) : String(v);
	}

	function replace(updated: AdminSetting) {
		if (!data) return;
		const i = data.settings.findIndex((x) => x.key === updated.key);
		if (i >= 0) data.settings[i] = updated;
		values[updated.key] = updated.value;
		act(refreshOverview);
	}

	async function save(e: SubmitEvent, s: AdminSetting) {
		e.preventDefault();
		const out = await act(() => api<AdminSetting>('PUT', `/api/v1/admin/settings/${s.key}`, { value: parse(s) }), `${s.label} saved`);
		if (out.ok) replace(out.value);
	}

	async function reset(s: AdminSetting) {
		const out = await act(() => api<AdminSetting>('DELETE', `/api/v1/admin/settings/${s.key}`), `${s.label} back to the config value`);
		if (out.ok) replace(out.value);
	}

	const REGISTRATION: Record<string, string> = {
		open: 'Open',
		invite: 'Invite code',
		approval: 'GM approval',
		oidc: 'Sign-in provider only'
	};
	function optionLabel(s: AdminSetting, o: string) {
		return s.key === 'galaxy.registration' ? (REGISTRATION[o] ?? o) : o;
	}

	function who(by: string | undefined) {
		if (!by) return '';
		if (by === 'console') return 'the server console';
		return names[by] || by.slice(0, 8);
	}

	onMount(load);
</script>

<h1>Settings</h1>

{#if data}
	<div class="settings">
		{#each data.settings as s (s.key)}
			<form class="card setting" onsubmit={(e) => save(e, s)}>
				<div class="info">
					<label for="s-{s.key}" title={s.help}><strong>{s.label}</strong></label>
					{#if s.overridden}
						<p class="muted small">
							Config: <code>{s.config_value}</code> · changed by {who(s.updated_by)}
							<span title={when(s.updated_at)}>{ago(s.updated_at)}</span>
						</p>
					{/if}
				</div>
				<div class="control">
					{#if s.kind === 'enum'}
						<select id="s-{s.key}" bind:value={values[s.key]}>
							{#each s.options ?? [] as o}<option value={o}>{optionLabel(s, o)}</option>{/each}
						</select>
					{:else if s.kind === 'integer' || s.kind === 'number'}
						<input id="s-{s.key}" type="number" min={s.min} max={s.max} step={s.kind === 'integer' ? 1 : 'any'} required bind:value={values[s.key]} />
					{:else if s.kind === 'boolean'}
						<label class="switch">
							<input id="s-{s.key}" type="checkbox" checked={values[s.key] === true} onchange={(e) => (values[s.key] = e.currentTarget.checked)} />
							{values[s.key] === true ? 'On' : 'Off'}
						</label>
					{:else}
						<input id="s-{s.key}" type="text" minlength={s.min} maxlength={s.max} required bind:value={values[s.key]} />
					{/if}
					<button type="submit" class="primary" disabled={!dirty(s)}>Save</button>
					{#if s.overridden}
						<button type="button" onclick={() => reset(s)}>Use config</button>
					{/if}
				</div>
			</form>
		{/each}
	</div>

	<h2>Config file</h2>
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
	.settings {
		display: flex;
		flex-direction: column;
		gap: 0.8rem;
	}
	.setting {
		display: flex;
		justify-content: space-between;
		gap: 1.5rem;
		align-items: center;
		flex-wrap: wrap;
	}
	.info {
		flex: 1 1 20rem;
	}
	.info p {
		margin: 0.3rem 0 0;
	}
	.small {
		font-size: 0.82rem;
	}
	.control {
		display: flex;
		gap: 0.5rem;
		align-items: center;
	}
	.control input,
	.control select {
		width: 12rem;
	}
	.control .switch {
		width: 12rem;
		display: flex;
		gap: 0.5rem;
		align-items: center;
	}
	.control .switch input {
		width: auto;
	}
</style>
