<script lang="ts">
	import { AlignLeft, AlignCenter, AlignRight, AlignVerticalJustifyStart, AlignVerticalJustifyCenter, AlignVerticalJustifyEnd, Smartphone, Tablet, Monitor, ClipboardCopy, ClipboardPaste } from '@lucide/svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Slider } from '#lib/components/ui/slider/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppDevice, AppStyle } from '#lib/types.js';
	import ColorField from './ColorField.svelte';
	import { clip } from './clipboard.svelte.js';

	// How one section or one block looks, on top of the app's theme. Every
	// control has an "as the theme" state: nothing is written until chosen.
	let { style, kind, onchange }: { style: AppStyle; kind: 'block' | 'section'; onchange: (s: AppStyle) => void } = $props();

	function set<K extends keyof AppStyle>(k: K, v: AppStyle[K] | undefined) {
		const next: AppStyle = { ...style, [k]: v };
		if (v === undefined || v === '' || v === null || (Array.isArray(v) && !v.length)) delete next[k];
		onchange(next);
	}
	const px = (v: string, max: number) => (v.trim() === '' || isNaN(+v) ? undefined : Math.min(max, Math.max(0, Math.round(+v))));
</script>

{#snippet choice(key: 'shadow' | 'size' | 'frame' | 'width' | 'weight', options: [string, string][])}
	<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={style[key] ?? ''} onValueChange={(v) => set(key, (v ?? '') as any)}>
		{#each options as [value, label] (value)}
			<ToggleGroup.Item {value} class="min-w-0 flex-1 px-1.5 text-xs">{t(label)}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
{/snippet}

<Field.FieldGroup class="gap-4">
	<Field.Field>
		<Field.FieldLabel for="st-bg">{t('Background')}</Field.FieldLabel>
		<ColorField id="st-bg" value={style.background} onchange={(v) => set('background', v)} />
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="st-color">{t('Text colour')}</Field.FieldLabel>
		<ColorField id="st-color" value={style.color} fallback="#111111" onchange={(v) => set('color', v)} />
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="st-image">{t('Background picture')}</Field.FieldLabel>
		<Input id="st-image" class="h-8 text-xs" placeholder="https://…" value={style.image ?? ''} onchange={(e) => set('image', e.currentTarget.value.trim())} />
		{#if style.image}
			<div class="flex items-center gap-2 text-xs text-muted-foreground">
				<label for="st-overlay" class="shrink-0">{t('Darken')}</label>
				<Slider
					id="st-overlay"
					type="single"
					min={0}
					max={90}
					step={5}
					class="min-w-0 flex-1"
					value={style.overlay ?? 0}
					onValueCommit={(v: number) => set('overlay', v || undefined)}
				/>
				<span class="w-8 text-right tabular-nums">{style.overlay ?? 0}%</span>
			</div>
		{/if}
	</Field.Field>
	<div class="grid grid-cols-2 gap-3">
		<Field.Field>
			<Field.FieldLabel for="st-pad">{kind === 'section' ? t('Space above and below') : t('Inner space')}</Field.FieldLabel>
			<Input id="st-pad" type="number" min="0" max="160" class="h-8" placeholder="px" value={style.padding ?? ''} onchange={(e) => set('padding', px(e.currentTarget.value, 160))} />
		</Field.Field>
		<Field.Field>
			<Field.FieldLabel for="st-radius">{t('Rounded corners')}</Field.FieldLabel>
			<Input id="st-radius" type="number" min="0" max="48" class="h-8" placeholder="px" value={style.radius ?? ''} onchange={(e) => set('radius', px(e.currentTarget.value, 48))} />
		</Field.Field>
	</div>
	<Field.Field>
		<Field.FieldLabel for="st-border">{t('Border')}</Field.FieldLabel>
		<ColorField id="st-border" value={style.border} fallback="#cccccc" onchange={(v) => set('border', v)} />
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel>{t('Shadow')}</Field.FieldLabel>
		{@render choice('shadow', [['', 'None'], ['sm', 'Soft'], ['md', 'Medium'], ['lg', 'Strong']])}
	</Field.Field>
	<div class="grid grid-cols-2 gap-3">
		<Field.Field>
			<Field.FieldLabel>{t('Horizontal')}</Field.FieldLabel>
			<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={style.align ?? ''} onValueChange={(v) => set('align', (v ?? '') as AppStyle['align'])}>
				<ToggleGroup.Item value="left" class="flex-1" aria-label={t('Left')}><AlignLeft /></ToggleGroup.Item>
				<ToggleGroup.Item value="center" class="flex-1" aria-label={t('Centre')}><AlignCenter /></ToggleGroup.Item>
				<ToggleGroup.Item value="right" class="flex-1" aria-label={t('Right')}><AlignRight /></ToggleGroup.Item>
			</ToggleGroup.Root>
		</Field.Field>
		<Field.Field>
			<Field.FieldLabel>{t('Vertical')}</Field.FieldLabel>
			<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={style.valign ?? ''} onValueChange={(v) => set('valign', (v ?? '') as AppStyle['valign'])}>
				<ToggleGroup.Item value="top" class="flex-1" aria-label={t('Top')}><AlignVerticalJustifyStart /></ToggleGroup.Item>
				<ToggleGroup.Item value="middle" class="flex-1" aria-label={t('Middle')}><AlignVerticalJustifyCenter /></ToggleGroup.Item>
				<ToggleGroup.Item value="bottom" class="flex-1" aria-label={t('Bottom')}><AlignVerticalJustifyEnd /></ToggleGroup.Item>
			</ToggleGroup.Root>
		</Field.Field>
	</div>
	{#if kind === 'section'}
		<Field.Field>
			<Field.FieldLabel for="st-minh">{t('Minimum height')}</Field.FieldLabel>
			<Input id="st-minh" type="number" min="0" max="1200" step="20" class="h-8" placeholder="px" value={style.minHeight ?? ''} onchange={(e) => set('minHeight', px(e.currentTarget.value, 1200) || undefined)} />
			<Field.FieldDescription>{t('style.minHeight.help')}</Field.FieldDescription>
		</Field.Field>
	{/if}
	{#if kind === 'block'}
		<Field.Field>
			<Field.FieldLabel>{t('Text size')}</Field.FieldLabel>
			{@render choice('size', [['sm', 'Small'], ['', 'Normal'], ['lg', 'Large'], ['xl', 'Huge']])}
		</Field.Field>
		<Field.Field>
			<Field.FieldLabel>{t('Text weight')}</Field.FieldLabel>
			{@render choice('weight', [['', 'Usual'], ['normal', 'Regular'], ['medium', 'Medium'], ['bold', 'Bold']])}
		</Field.Field>
		<Field.Field>
			<Field.FieldLabel>{t('Frame')}</Field.FieldLabel>
			{@render choice('frame', [['', 'Usual'], ['card', 'Card'], ['plain', 'No frame']])}
			<Field.FieldDescription>{t('style.frame.help')}</Field.FieldDescription>
		</Field.Field>
	{:else}
		<Field.Field>
			<Field.FieldLabel>{t('Content width')}</Field.FieldLabel>
			{@render choice('width', [['narrow', 'Narrow'], ['', 'Page'], ['wide', 'Wide'], ['full', 'Full']])}
		</Field.Field>
	{/if}
	<Field.Field>
		<Field.FieldLabel>{t('Hide on')}</Field.FieldLabel>
		<ToggleGroup.Root type="multiple" variant="outline" size="sm" class="w-full" value={style.hide ?? []} onValueChange={(v) => set('hide', v as AppDevice[])}>
			<ToggleGroup.Item value="phone" class="flex-1 gap-1.5 text-xs"><Smartphone />{t('Phone')}</ToggleGroup.Item>
			<ToggleGroup.Item value="tablet" class="flex-1 gap-1.5 text-xs"><Tablet />{t('Tablet')}</ToggleGroup.Item>
			<ToggleGroup.Item value="desktop" class="flex-1 gap-1.5 text-xs"><Monitor />{t('Computer')}</ToggleGroup.Item>
		</ToggleGroup.Root>
	</Field.Field>
	<div class="flex flex-wrap gap-2 border-t pt-3">
		<Button variant="outline" size="sm" onclick={() => (clip.style = $state.snapshot(style))}>
			<ClipboardCopy data-icon="inline-start" />{t('Copy style')}
		</Button>
		<Button variant="outline" size="sm" disabled={!clip.style} onclick={() => clip.style && onchange({ ...clip.style })}>
			<ClipboardPaste data-icon="inline-start" />{t('Paste style')}
		</Button>
		{#if Object.keys(style).length}
			<Button variant="ghost" size="sm" onclick={() => onchange({})}>{t('Clear style')}</Button>
		{/if}
	</div>
</Field.FieldGroup>
