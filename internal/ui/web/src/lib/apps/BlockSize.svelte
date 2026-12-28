<script lang="ts">
	import { AlignHorizontalJustifyEnd, AlignHorizontalJustifyStart, Minus, Plus } from '@lucide/svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock } from '#lib/types.js';

	// How much of a wide screen a block takes, and at which side: what the
	// mouse does with its corner, for a finger or a keyboard.
	let {
		block,
		onresize,
		onside
	}: {
		block: AppBlock;
		onresize: (size: { w?: number; h?: number }) => void;
		onside: (side: 'left' | 'right') => void;
	} = $props();

	const WIDTHS: [number, string][] = [[3, '¼'], [4, '⅓'], [6, '½'], [8, '⅔'], [12, 'block.width.all']];
	const side = $derived(block.x === 0 ? 'left' : block.x + block.w === 12 ? 'right' : '');
</script>

<Field.FieldGroup class="mb-4 gap-4 border-b pb-4">
	<Field.Field>
		<Field.FieldLabel>{t('block.width')}</Field.FieldLabel>
		<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={String(block.w)} onValueChange={(v) => v && onresize({ w: +v })}>
			{#each WIDTHS as [w, sign] (w)}
				<ToggleGroup.Item value={String(w)} class="flex-1 pointer-coarse:h-10" aria-label={t('block.width.' + w)}>{t(sign)}</ToggleGroup.Item>
			{/each}
		</ToggleGroup.Root>
		<Field.FieldDescription>{t('block.size.help')}</Field.FieldDescription>
	</Field.Field>
	<div class="grid grid-cols-2 gap-3">
		<Field.Field>
			<Field.FieldLabel>{t('block.height')}</Field.FieldLabel>
			<div class="flex items-center gap-1">
				<Button variant="outline" size="icon-sm" class="pointer-coarse:size-10" disabled={block.h <= 1} onclick={() => onresize({ h: block.h - 1 })} aria-label={t('block.shorter')}><Minus /></Button>
				<span class="min-w-7 flex-1 text-center tabular-nums" aria-live="polite">{block.h}</span>
				<Button variant="outline" size="icon-sm" class="pointer-coarse:size-10" onclick={() => onresize({ h: block.h + 1 })} aria-label={t('block.taller')}><Plus /></Button>
			</div>
		</Field.Field>
		{#if block.w < 12}
			<Field.Field>
				<Field.FieldLabel>{t('block.side')}</Field.FieldLabel>
				<ToggleGroup.Root type="single" variant="outline" size="sm" class="w-full" value={side} onValueChange={(v) => v && onside(v as 'left' | 'right')}>
					<ToggleGroup.Item value="left" class="flex-1 pointer-coarse:h-10" aria-label={t('Left')}><AlignHorizontalJustifyStart /></ToggleGroup.Item>
					<ToggleGroup.Item value="right" class="flex-1 pointer-coarse:h-10" aria-label={t('Right')}><AlignHorizontalJustifyEnd /></ToggleGroup.Item>
				</ToggleGroup.Root>
			</Field.Field>
		{/if}
	</div>
</Field.FieldGroup>
