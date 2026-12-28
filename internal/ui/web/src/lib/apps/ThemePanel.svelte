<script lang="ts">
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppTheme } from '#lib/types.js';
	import ColorField from './ColorField.svelte';

	// The look every page of the app shares: colours, type and corners. A
	// preset fills the fields; each can then be changed on its own.
	let { theme, onchange }: { theme: AppTheme; onchange: (th: AppTheme) => void } = $props();

	const PRESETS: { name: string; theme: AppTheme }[] = [
		{ name: 'capivaraflow', theme: {} },
		{ name: 'Night', theme: { mode: 'dark', accent: '#38bdf8', background: '#0b1020', surface: '#141b30', text: '#e6ebf5' } },
		{ name: 'Paper', theme: { mode: 'light', accent: '#1f3a8a', background: '#ffffff', surface: '#f5f6f8', text: '#14181f', headingFont: 'serif', radius: 4 } },
		{ name: 'Sand', theme: { mode: 'light', accent: '#b4532a', background: '#f6f1e9', surface: '#fffaf2', text: '#2b2118', font: 'serif', headingFont: 'serif', radius: 2 } },
		{ name: 'Plum', theme: { mode: 'dark', accent: '#e07fb0', background: '#1a1024', surface: '#261833', text: '#f1e8f5', radius: 14 } },
		{ name: 'Slate', theme: { mode: 'light', accent: '#334155', background: '#eef1f5', surface: '#ffffff', text: '#0f172a', font: 'rounded', headingFont: 'rounded', radius: 12 } }
	];

	function set<K extends keyof AppTheme>(k: K, v: AppTheme[K] | undefined) {
		const next: AppTheme = { ...theme, [k]: v };
		if (v === undefined || v === '' || v === null) delete next[k];
		onchange(next);
	}
	const fonts = [
		{ value: 'default', label: 'font.default' },
		{ value: 'sans', label: 'font.sans' },
		{ value: 'serif', label: 'font.serif' },
		{ value: 'rounded', label: 'font.rounded' },
		{ value: 'mono', label: 'font.mono' }
	];
</script>

<Field.FieldGroup class="gap-4">
	<Field.Field>
		<Field.FieldLabel>{t('Start from')}</Field.FieldLabel>
		<div class="grid grid-cols-3 gap-2">
			{#each PRESETS as p (p.name)}
				<button
					class="flex flex-col gap-1.5 rounded-md border p-2 text-left text-xs hover:border-ring"
					onclick={() => onchange({ ...p.theme, ...(theme.layout ? { layout: theme.layout } : {}) })}
				>
					<span class="flex h-6 overflow-hidden rounded-sm border" style="background: {p.theme.background ?? 'var(--background)'}">
						<span class="m-1 flex-1 rounded-[2px]" style="background: {p.theme.surface ?? 'var(--card)'}"></span>
						<span class="w-3" style="background: {p.theme.accent ?? 'var(--ring)'}"></span>
					</span>
					{t(p.name)}
				</button>
			{/each}
		</div>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel>{t('Light or dark')}</Field.FieldLabel>
		<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={theme.mode ?? ''} onValueChange={(v) => set('mode', (v ?? '') as AppTheme['mode'])}>
			<ToggleGroup.Item value="" class="flex-1 text-xs">{t('As the visitor')}</ToggleGroup.Item>
			<ToggleGroup.Item value="light" class="flex-1 text-xs">{t('Light')}</ToggleGroup.Item>
			<ToggleGroup.Item value="dark" class="flex-1 text-xs">{t('Dark')}</ToggleGroup.Item>
		</ToggleGroup.Root>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel>{t('Menu of the pages')}</Field.FieldLabel>
		<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={theme.layout ?? ''} onValueChange={(v) => set('layout', v ?? '')}>
			<ToggleGroup.Item value="" class="flex-1 text-xs">{t('layout.usual')}</ToggleGroup.Item>
			<ToggleGroup.Item value="docs" class="flex-1 text-xs">{t('layout.docs')}</ToggleGroup.Item>
		</ToggleGroup.Root>
		<Field.FieldDescription>{t('layout.help')}</Field.FieldDescription>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="th-accent">{t('Accent colour')}</Field.FieldLabel>
		<ColorField id="th-accent" value={theme.accent} fallback="#0a84c6" onchange={(v) => set('accent', v)} />
		<Field.FieldDescription>{t('theme.accent.help')}</Field.FieldDescription>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="th-bg">{t('Page background')}</Field.FieldLabel>
		<ColorField id="th-bg" value={theme.background} onchange={(v) => set('background', v)} />
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="th-surface">{t('Cards')}</Field.FieldLabel>
		<ColorField id="th-surface" value={theme.surface} onchange={(v) => set('surface', v)} />
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="th-text">{t('Text colour')}</Field.FieldLabel>
		<ColorField id="th-text" value={theme.text} fallback="#111111" onchange={(v) => set('text', v)} />
	</Field.Field>
	<div class="grid grid-cols-2 gap-3">
		<Field.Field>
			<Field.FieldLabel for="th-font">{t('Text font')}</Field.FieldLabel>
			<OptionSelect id="th-font" size="sm" value={theme.font || 'default'} onValueChange={(v) => set('font', v === 'default' ? '' : v)} options={fonts.map((f) => ({ value: f.value, label: t(f.label) }))} />
		</Field.Field>
		<Field.Field>
			<Field.FieldLabel for="th-head">{t('Heading font')}</Field.FieldLabel>
			<OptionSelect id="th-head" size="sm" value={theme.headingFont || 'default'} onValueChange={(v) => set('headingFont', v === 'default' ? '' : v)} options={fonts.map((f) => ({ value: f.value, label: t(f.label) }))} />
		</Field.Field>
	</div>
	<Field.Field>
		<Field.FieldLabel for="th-radius">{t('Rounded corners')}</Field.FieldLabel>
		<Input
			id="th-radius"
			type="number"
			min="0"
			max="24"
			class="h-8"
			placeholder="px"
			value={theme.radius ?? ''}
			onchange={(e) => set('radius', e.currentTarget.value.trim() === '' ? undefined : Math.min(24, Math.max(0, Math.round(+e.currentTarget.value || 0))))}
		/>
	</Field.Field>
</Field.FieldGroup>
