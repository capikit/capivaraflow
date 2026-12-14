<script lang="ts">
	import { Copy, Trash2 } from '@lucide/svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ParamField from '#lib/editor/ParamField.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppBlock, ParamSpec } from '#lib/types.js';
	import { blockKind } from './blocks.js';

	// The settings of the selected block, drawn with the step parameter fields.
	let { block, onchange, onduplicate, onremove }: { block: AppBlock; onchange: (props: Record<string, any>) => void; onduplicate: () => void; onremove: () => void } = $props();

	const kind = $derived(blockKind(block.type));
	const visible = (s: ParamSpec) =>
		!s.showIf || Object.entries(s.showIf).every(([k, vals]) => vals.includes(String(block.props[k] ?? '')));
	const translated = (s: ParamSpec): ParamSpec => ({
		...s,
		label: t(s.label),
		description: s.description ? t(s.description) : undefined,
		options: s.options?.map((o) => ({ ...o, label: t(o.label) })),
		fields: s.fields?.map(translated)
	});
	function set(name: string, v: unknown) {
		const props = { ...block.props };
		if (v === undefined || v === '') delete props[name];
		else props[name] = v;
		onchange(props);
	}
</script>

{#if kind}
	{@const Icon = kind.icon}
	<div class="flex flex-col gap-5">
		<div class="flex items-center gap-2.5">
			<span class="grid size-8 place-items-center rounded-md bg-layer-apps/12 text-layer-apps"><Icon class="size-4" /></span>
			<div class="min-w-0">
				<h2 class="font-medium">{t(kind.label)}</h2>
				<p class="text-xs text-pretty text-muted-foreground">{t(kind.description)}</p>
			</div>
		</div>
		<Field.FieldGroup class="gap-4">
			{#each kind.settings.filter(visible) as s (s.name)}
				<ParamField spec={translated(s)} value={block.props[s.name]} onchange={(v) => set(s.name, v)} />
			{/each}
			{#if !kind.settings.length}<Field.FieldDescription>{t('block.noSettings')}</Field.FieldDescription>{/if}
		</Field.FieldGroup>
		<div class="flex gap-2">
			<Button variant="outline" size="sm" onclick={onduplicate}><Copy data-icon="inline-start" />{t('Duplicate')}</Button>
			<Button variant="ghost" size="sm" class="text-destructive" onclick={onremove}><Trash2 data-icon="inline-start" />{t('Delete')}</Button>
		</div>
	</div>
{/if}
