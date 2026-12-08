<script lang="ts">
	import { FONTS } from '../fonts.ts';
	import { fontStack } from '../site.svelte.ts';
	import type { AdminSetting, SettingValue, SiteTerm } from '../types.ts';

	let {
		setting,
		value = $bindable(),
		busy = false,
		onfile,
		onclear
	}: {
		setting: AdminSetting;
		value: SettingValue;
		busy?: boolean;
		/** Uploads a file for an image or font setting. */
		onfile: (file: File) => void;
		/** Removes an image at once. */
		onclear: () => void;
	} = $props();

	const id = $derived(`s-${setting.key}`);

	const LABELS: Record<string, Record<string, string>> = {
		'galaxy.registration': { open: 'Open', invite: 'Invite code', approval: 'GM approval', oidc: 'Sign-in provider only' },
		'theme.scheme': { dark: 'Dark', light: 'Light', auto: "Follow each visitor's device" },
		'format.clock': { browser: "Each visitor's browser", '24h': '24-hour', '12h': '12-hour' },
		'home.sections': { control: 'Planets held bar', fronts: 'Fronts', news: 'News', join: 'Join box', sectors: 'Sectors list', factions: 'Factions' }
	};
	const label = (o: string) => LABELS[setting.key]?.[o] ?? o;

	const fontGroups = ['System', 'Sans', 'Display', 'Serif', 'Monospace'] as const;
	const HEX = /^#[0-9a-f]{6}$/i;

	// Lists: the chosen entries in order, then the rest.
	let listOrder = $derived.by(() => {
		if (setting.kind !== 'list') return [];
		const chosen = value as string[];
		return [...chosen, ...(setting.options ?? []).filter((o) => !chosen.includes(o))];
	});

	function toggleListItem(o: string) {
		const chosen = [...(value as string[])];
		const i = chosen.indexOf(o);
		if (i >= 0) chosen.splice(i, 1);
		else chosen.push(o);
		value = chosen;
	}

	function moveListItem(o: string, by: number) {
		const chosen = [...(value as string[])];
		const i = chosen.indexOf(o);
		const j = i + by;
		if (i < 0 || j < 0 || j >= chosen.length) return;
		[chosen[i], chosen[j]] = [chosen[j], chosen[i]];
		value = chosen;
	}

	let links = $derived(setting.kind === 'links' ? (value as { label: string; url: string }[]) : []);

	function pick(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (file) onfile(file);
	}
</script>

{#if setting.kind === 'enum'}
	<select {id} bind:value>
		{#each setting.options ?? [] as o}<option value={o}>{label(o)}</option>{/each}
	</select>
{:else if setting.kind === 'integer' || setting.kind === 'number'}
	<input {id} type="number" min={setting.min} max={setting.max} step={setting.kind === 'integer' ? 1 : 'any'} required bind:value />
{:else if setting.kind === 'boolean'}
	<label class="switch">
		<input {id} type="checkbox" checked={value === true} onchange={(e) => (value = e.currentTarget.checked)} />
		{value === true ? 'On' : 'Off'}
	</label>
{:else if setting.kind === 'color'}
	<div class="line">
		{#if setting.optional}
			<label class="check"><input type="checkbox" checked={value !== ''} onchange={(e) => (value = e.currentTarget.checked ? '#888888' : '')} /> Own color</label>
		{/if}
		<input type="color" aria-label={setting.label} value={value || '#888888'} oninput={(e) => (value = e.currentTarget.value)} disabled={setting.optional && value === ''} />
		<input
			{id}
			class="mono hex"
			value={value as string}
			placeholder={setting.optional ? 'automatic' : ''}
			maxlength="7"
			onchange={(e) => {
				const v = e.currentTarget.value.trim();
				if (HEX.test(v) || (setting.optional && v === '')) value = v.toLowerCase();
				else e.currentTarget.value = value as string;
			}}
		/>
	</div>
{:else if setting.kind === 'font'}
	<div class="stack">
		<div class="line">
			<select {id} bind:value>
				{#if setting.optional}<option value="">Same as the text font</option>{/if}
				{#each fontGroups as g}
					<optgroup label={g}>
						{#each FONTS.filter((f) => f.group === g) as f (f.id)}<option value={f.id}>{f.label}</option>{/each}
					</optgroup>
				{/each}
				{#if String(value).startsWith('file:')}<option value={value}>Uploaded font</option>{/if}
			</select>
			<label class="button small upload" class:disabled={busy}>
				Upload WOFF2
				<input type="file" accept=".woff2,font/woff2" onchange={pick} disabled={busy} />
			</label>
		</div>
		<span class="sample" style="font-family: {value ? fontStack(String(value)) : 'var(--font-body)'}">The quick brown fox jumps over the lazy dog. 0123456789</span>
	</div>
{:else if setting.kind === 'image'}
	<div class="line">
		{#if value}
			<img class="thumb" src="/site/assets/{value}" alt="" />
			<button type="button" class="small danger" disabled={busy} onclick={onclear}>Remove</button>
		{/if}
		<label class="button small upload" class:disabled={busy}>
			{value ? 'Replace' : 'Upload'}
			<input {id} type="file" accept="image/png,image/jpeg,image/webp" onchange={pick} disabled={busy} />
		</label>
	</div>
{:else if setting.kind === 'term'}
	{@const t = value as SiteTerm}
	<div class="line">
		<input {id} required maxlength={setting.max} bind:value={t.one} aria-label="{setting.label}, singular" placeholder="singular" />
		<input required maxlength={setting.max} bind:value={t.other} aria-label="{setting.label}, plural" placeholder="plural" />
	</div>
{:else if setting.kind === 'list'}
	<ol class="list" {id}>
		{#each listOrder as o, i (o)}
			{@const on = (value as string[]).includes(o)}
			<li class:off={!on}>
				<label class="check"><input type="checkbox" checked={on} onchange={() => toggleListItem(o)} /> {label(o)}</label>
				{#if on}
					<span class="moves">
						<button type="button" class="small" disabled={i === 0} onclick={() => moveListItem(o, -1)} aria-label="Move {label(o)} up">↑</button>
						<button type="button" class="small" disabled={i === (value as string[]).length - 1} onclick={() => moveListItem(o, 1)} aria-label="Move {label(o)} down">↓</button>
					</span>
				{/if}
			</li>
		{/each}
	</ol>
{:else if setting.kind === 'links'}
	<div class="stack" {id}>
		{#each links as l, i (i)}
			<div class="line">
				<input required maxlength="40" bind:value={l.label} placeholder="Label" aria-label="Link {i + 1} label" />
				<input required maxlength="500" bind:value={l.url} placeholder="https://…" aria-label="Link {i + 1} address" class="url" />
				<button type="button" class="small" onclick={() => (value = links.filter((_, j) => j !== i))} aria-label="Remove link {i + 1}">Remove</button>
			</div>
		{/each}
		{#if links.length < (setting.max ?? 8)}
			<button type="button" class="small add" onclick={() => (value = [...links, { label: '', url: '' }])}>Add a link</button>
		{/if}
	</div>
{:else if setting.kind === 'text'}
	<textarea
		{id}
		class:mono={setting.key === 'theme.custom_css'}
		rows={setting.key === 'theme.custom_css' ? 10 : 2}
		maxlength={setting.max}
		bind:value
		spellcheck={setting.key !== 'theme.custom_css'}
	></textarea>
{:else}
	<input {id} type="text" minlength={setting.min} maxlength={setting.max} required={(setting.min ?? 0) > 0} bind:value />
{/if}

<style>
	.line {
		display: flex;
		gap: 0.5rem;
		align-items: center;
		flex-wrap: wrap;
	}
	.stack {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		align-items: stretch;
	}
	.stack .add {
		align-self: flex-start;
	}
	.check {
		display: inline-flex;
		gap: 0.35rem;
		align-items: center;
	}
	input[type='color'] {
		width: 2.4rem;
		height: 1.9rem;
		padding: 0.1rem;
	}
	.hex {
		width: 6.5rem;
	}
	.url {
		flex: 1;
		min-width: 12rem;
	}
	.sample {
		font-size: 1.05em;
	}
	.thumb {
		max-height: 3rem;
		max-width: 10rem;
		border-radius: 4px;
		background: repeating-conic-gradient(#8883 0 25%, transparent 0 50%) 50% / 12px 12px;
	}
	.upload {
		position: relative;
		overflow: hidden;
	}
	.upload input {
		position: absolute;
		inset: 0;
		opacity: 0;
		cursor: pointer;
	}
	.upload.disabled {
		opacity: 0.5;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
		min-width: 16rem;
	}
	.list li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		padding: 0.2rem 0;
	}
	.list li.off {
		color: var(--muted);
	}
	.moves button {
		padding: 0 0.45rem;
	}
	textarea {
		width: 100%;
		resize: vertical;
	}
	.switch {
		display: flex;
		gap: 0.5rem;
		align-items: center;
	}
</style>
