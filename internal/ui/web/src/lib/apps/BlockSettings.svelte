<script lang="ts">
	import { ChevronDown, ChevronUp, Copy, Trash2 } from '@lucide/svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import SpecForm from '#lib/components/SpecForm.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock } from '#lib/types.js';
	import { blockKind, columnList } from './blocks.js';

	// The settings of the selected block, drawn with the step parameter fields.
	let {
		block,
		first,
		last,
		onchange,
		onmove,
		onduplicate,
		onremove
	}: {
		block: AppBlock;
		/** Nothing of its section comes before it, or after it. */
		first: boolean;
		last: boolean;
		onchange: (props: Record<string, any>) => void;
		onmove: (by: -1 | 1) => void;
		onduplicate: () => void;
		onremove: () => void;
	} = $props();

	const kind = $derived(blockKind(block.type));
	// The columns of a table written as text ("item, amount") are a list here.
	const values = $derived(
		block.type === 'table' && block.props.columns
			? { ...block.props, columns: columnList(block.props.columns) }
			: block.props
	);
</script>

{#if kind}
	{@const Icon = kind.icon}
	<div class="flex flex-col gap-5">
		<div class="flex items-center gap-2.5">
			<span class="grid size-8 place-items-center rounded-md bg-layer-apps/12 text-layer-apps">
				<Icon class="size-4" />
			</span>
			<div class="min-w-0">
				<h2 class="font-medium">{t(kind.label)}</h2>
				<p class="text-xs text-pretty text-muted-foreground">{t(kind.description)}</p>
			</div>
		</div>
		{#if kind.settings.length}
			<SpecForm specs={kind.settings} {values} {onchange} />
		{:else}
			<Field.FieldDescription>{t('block.noSettings')}</Field.FieldDescription>
		{/if}
		<div class="flex flex-wrap gap-1.5 [&>button]:pointer-coarse:h-10">
			<Button variant="outline" size="sm" disabled={first} onclick={() => onmove(-1)}><ChevronUp data-icon="inline-start" />{t('Move up')}</Button>
			<Button variant="outline" size="sm" disabled={last} onclick={() => onmove(1)}><ChevronDown data-icon="inline-start" />{t('Move down')}</Button>
			<Button variant="outline" size="sm" onclick={onduplicate}>
				<Copy data-icon="inline-start" />{t('Duplicate')}
			</Button>
			<Button variant="ghost" size="sm" class="text-destructive" onclick={onremove}>
				<Trash2 data-icon="inline-start" />{t('Delete')}
			</Button>
		</div>
	</div>
{/if}
