<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Item } from '#lib/types.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { cn } from '#lib/utils.js';

	let {
		items,
		draggable = false,
		empty
	}: { items: Item[]; draggable?: boolean; empty: string } = $props();
	let view = $state<'table' | 'json'>('table');

	const cols = $derived.by(() => {
		const set = new Set<string>();
		for (const it of items.slice(0, 50)) for (const k of Object.keys(it ?? {})) set.add(k);
		return [...set].slice(0, 30);
	});

	function cell(v: unknown): string {
		if (v === null || v === undefined) return '';
		if (typeof v === 'object') return JSON.stringify(v);
		return String(v);
	}
	// Dragging a column header into a parameter inserts an expression for it.
	function drag(e: DragEvent, key: string) {
		const path = /^[A-Za-z_$][\w$]*$/.test(key) ? `$json.${key}` : `$json[${JSON.stringify(key)}]`;
		e.dataTransfer?.setData('text/plain', `{{ ${path} }}`);
	}
</script>

{#if !items.length}
	<Empty.Root class="py-6">
		<Empty.Description>{empty}</Empty.Description>
	</Empty.Root>
{:else}
	<div class="flex items-center justify-between gap-2 px-3 pb-2">
		<span class="text-xs text-muted-foreground tabular-nums">
			{items.length}
			{items.length === 1 ? t('item') : t('items')}
		</span>
		<ToggleGroup.Root
			type="single"
			size="sm"
			variant="outline"
			value={view}
			onValueChange={(v) => v && (view = v as 'table' | 'json')}
			aria-label={t('View')}
		>
			<ToggleGroup.Item value="table" class="h-6 px-2 text-xs">{t('Table')}</ToggleGroup.Item>
			<ToggleGroup.Item value="json" class="h-6 px-2 text-xs">JSON</ToggleGroup.Item>
		</ToggleGroup.Root>
	</div>
	{#if view === 'json' || !cols.length}
		<pre
			class="mx-3 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-[11.5px] leading-relaxed">{JSON.stringify(
				items.slice(0, 100),
				null,
				2
			)}</pre>
	{:else}
		<div class="mx-3 overflow-auto rounded-lg border">
			<table class="w-full text-left text-xs">
				<thead class="sticky top-0 bg-muted">
					<tr>
						{#each cols as c}
							<Tip text={draggable ? `{{ $json.${c} }}` : undefined}>
								{#snippet trigger(tip)}<th
										class={cn(
											'border-b px-2.5 py-1.5 font-medium whitespace-nowrap',
											draggable && 'cursor-grab hover:text-agent-foreground'
										)}
										{draggable}
										ondragstart={(e) => drag(e, c)}
										{...tip}
									>
										{c}
									</th>{/snippet}
							</Tip>
						{/each}
					</tr>
				</thead>
				<tbody>
					{#each items.slice(0, 100) as it}
						<tr class="border-b last:border-0 hover:bg-accent/30">
							{#each cols as c}<Tip text={cell(it?.[c])}>
									{#snippet trigger(tip)}<td
											class="max-w-56 truncate px-2.5 py-1.5 font-mono text-[11px]"
											{...tip}
										>
											{cell(it?.[c])}
										</td>{/snippet}
								</Tip>{/each}
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
{/if}
