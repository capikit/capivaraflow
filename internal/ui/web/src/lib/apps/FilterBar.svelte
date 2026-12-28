<script lang="ts">
	import { Search } from '@lucide/svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppFilter } from '#lib/types.js';
	import { filterOptions } from './client.js';
	import { useSource } from './source.js';

	// The controls at the top of a page: a period, a choice, a search. What a
	// visitor picks narrows every data block whose table has the filter's
	// column; the server decides that, this only collects the values.
	let { slug, filters, values = $bindable({}) }: { slug: string; filters: AppFilter[]; values?: Record<string, string> } = $props();

	export const PERIODS = ['today', '7d', '30d', '90d', 'year', 'all'];
	// The choices read from a table, kept by where they come from: while the
	// page is edited, a filter gets another table or column.
	const source = useSource();
	let loaded = $state<Record<string, string[]>>({});
	const from = (f: AppFilter) => JSON.stringify([f.id, f.table, f.column]);
	const asked = new Set<string>();
	$effect(() => {
		for (const f of filters) {
			if (f.kind !== 'select' || f.options?.length || !f.table || !f.column) continue;
			const key = from(f);
			if (asked.has(key)) continue;
			asked.add(key);
			(source ? source.options(f) : filterOptions(slug, f.id))
				.then((o) => (loaded[key] = o))
				.catch(() => asked.delete(key)); // asked again when the filters change
		}
	});
	const ALL = '__all';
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
				<span>{f.label || (f.kind === 'period' ? t('Period') : f.column)}</span>
				{#if f.kind === 'period'}
					<OptionSelect
						size="sm"
						value={values[f.id] ?? f.default ?? '30d'}
						onValueChange={(v) => (values = { ...values, [f.id]: v })}
						options={PERIODS.map((p) => ({ value: p, label: t('period.' + p) }))}
						aria-label={f.label || t('Period')}
					/>
				{:else if f.kind === 'select'}
					<OptionSelect
						size="sm"
						value={values[f.id] ?? f.default ?? ALL}
						onValueChange={(v) => (values = { ...values, [f.id]: v === ALL ? '' : v })}
						options={[{ value: ALL, label: t('All') }, ...(f.options?.length ? f.options : (loaded[from(f)] ?? [])).map((o) => ({ value: o, label: o }))]}
						aria-label={f.label || f.column}
					/>
				{:else}
					<span class="relative">
						<Search class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
						<Input
							class="h-8 pl-8 text-foreground"
							value={values[f.id] ?? f.default ?? ''}
							oninput={(e) => search(f.id, e.currentTarget.value)}
							aria-label={f.label || f.column}
						/>
					</span>
				{/if}
			</label>
		{/each}
	</div>
{/if}
