<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Item } from '#lib/types.js';

	let { items, draggable = false, empty }: { items: Item[]; draggable?: boolean; empty: string } = $props();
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
	<p class="px-4 py-8 text-center text-sm text-balance text-muted-foreground">{empty}</p>
{:else}
	<div class="flex items-center justify-between gap-2 px-3 pb-2">
		<span class="text-xs text-muted-foreground tabular-nums">{items.length} {items.length === 1 ? t('item') : t('items')}</span>
		<div class="flex rounded-md border p-0.5 text-xs">
			{#each ['table', 'json'] as v}
				<button class="rounded px-2 py-0.5 {view === v ? 'bg-accent font-medium' : 'text-muted-foreground'}" onclick={() => (view = v as any)}>{v === 'table' ? t('Table') : 'JSON'}</button>
			{/each}
		</div>
	</div>
	{#if view === 'json' || !cols.length}
		<pre class="mx-3 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-[11.5px] leading-relaxed">{JSON.stringify(items.slice(0, 100), null, 2)}</pre>
	{:else}
		<div class="mx-3 overflow-auto rounded-lg border">
			<table class="w-full text-left text-xs">
				<thead class="sticky top-0 bg-muted">
					<tr>
						{#each cols as c}
							<th
								class="border-b px-2.5 py-1.5 font-medium whitespace-nowrap {draggable ? 'cursor-grab hover:text-agent-foreground' : ''}"
								draggable={draggable}
								ondragstart={(e) => drag(e, c)}
								title={draggable ? `{{ $json.${c} }}` : undefined}
							>{c}</th>
						{/each}
					</tr>
				</thead>
				<tbody>
					{#each items.slice(0, 100) as it}
						<tr class="border-b last:border-0 hover:bg-accent/30">
							{#each cols as c}<td class="max-w-56 truncate px-2.5 py-1.5 font-mono text-[11px]" title={cell(it?.[c])}>{cell(it?.[c])}</td>{/each}
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
{/if}
