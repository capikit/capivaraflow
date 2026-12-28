<script lang="ts">
	import { Search } from '@lucide/svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { columnTitle } from '#lib/data/format.js';
	import type { AppFilter } from '#lib/types.js';
	import { filterOptions } from './client.js';
	import { PERIODS } from './periods.js';
	import { useSource } from './source.js';

	// The controls at the top of a page: a period, a choice, a search. What a
	// visitor picks narrows every data block whose table has the filter's
	// column; the server decides that, this only collects the values.
	let { slug, filters, values = $bindable({}) }: { slug: string; filters: AppFilter[]; values?: Record<string, string> } = $props();

	// The choices read from a table, kept by where they come from: while the
	// page is edited, a filter gets another table or column.
	const source = useSource();
	let loaded = $state<Record<string, string[]>>({});
	const from = (f: AppFilter) => JSON.stringify([f.id, f.table, f.column]);
	const asked = new Set<string>();
	$effect(() => {
		for (const f of filters) {
			// Whoever only opens the app is not told the table: the server knows it.
			if (f.kind !== 'select' || f.options?.length || (source && !(f.table && f.column))) continue;
			const key = from(f);
			if (asked.has(key)) continue;
			asked.add(key);
			(source ? source.options(f) : filterOptions(slug, f.id))
				.then((o) => (loaded[key] = o))
				.catch(() => asked.delete(key)); // asked again when the filters change
		}
	});
	const ALL = '__all';
	const labelOf = (f: AppFilter) => f.label || (f.kind === 'period' ? t('Period') : columnTitle(f.column ?? '') || t('filter.' + f.kind));
	let timer: ReturnType<typeof setTimeout> | undefined;
	function search(id: string, v: string) {
		clearTimeout(timer);
		timer = setTimeout(() => (values = { ...values, [id]: v }), 350);
	}
</script>

{#if filters.length}
	<div class="flex flex-wrap items-end gap-x-3 gap-y-2">
		{#each filters as f (f.id)}
			<label class="flex min-w-36 flex-col gap-1 text-xs text-muted-foreground">
				<span>{labelOf(f)}</span>
				{#if f.kind === 'period'}
					<OptionSelect
						size="sm"
						class="pointer-coarse:h-10!"
						value={values[f.id] ?? f.default ?? '30d'}
						onValueChange={(v) => (values = { ...values, [f.id]: v })}
						options={PERIODS.map((p) => ({ value: p, label: t('period.' + p) }))}
						aria-label={labelOf(f)}
					/>
				{:else if f.kind === 'select'}
					<OptionSelect
						size="sm"
						class="pointer-coarse:h-10!"
						value={values[f.id] ?? f.default ?? ALL}
						onValueChange={(v) => (values = { ...values, [f.id]: v === ALL ? '' : v })}
						options={[{ value: ALL, label: t('All') }, ...(f.options?.length ? f.options : (loaded[from(f)] ?? [])).map((o) => ({ value: o, label: o }))]}
						aria-label={labelOf(f)}
					/>
				{:else}
					<span class="relative">
						<Search class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
						<Input
							class="h-8 pl-8 text-foreground pointer-coarse:h-10"
							value={values[f.id] ?? f.default ?? ''}
							oninput={(e) => search(f.id, e.currentTarget.value)}
							aria-label={labelOf(f)}
						/>
					</span>
				{/if}
			</label>
		{/each}
	</div>
{/if}
