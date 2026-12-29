<script lang="ts">
	import { ArrowUpDown, ListFilter, Search, X } from '@lucide/svelte';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { DataColumn } from '#lib/types.js';
	import { allColumns, conditionsOf, takesValue, type RowFilter } from './conditions.js';
	import { show } from './format.js';

	// What finds a row above a table: words, filters, and on a phone, where no
	// column has a head to tap, the order.
	let {
		columns,
		search = $bindable(''),
		filters = $bindable([]),
		sort = $bindable(null)
	}: { columns: DataColumn[]; search?: string; filters?: RowFilter[]; sort?: { column: string; desc: boolean } | null } = $props();

	const all = $derived(allColumns(columns));
	const typeOf = (name: string) => all.find((c) => c.name === name)?.type ?? 'text';

	let open = $state(false);
	let draft = $state<RowFilter>({ column: '', op: '', value: '' });
	const type = $derived(typeOf(draft.column));
	function choose(column: string) {
		draft = { column, op: conditionsOf(typeOf(column))[0], value: '' };
	}
	function add(e: SubmitEvent) {
		e.preventDefault();
		if (takesValue(draft.op) && !draft.value.trim()) return;
		filters = [...filters, { ...draft }];
		open = false;
	}
	const said = (f: RowFilter) =>
		[f.column, t('rowop.' + f.op), takesValue(f.op) ? (typeOf(f.column) === 'date' ? show('date', f.value) : f.value) : ''].filter(Boolean).join(' ');
</script>

<div class="flex flex-col gap-2 border-b px-4 py-2 sm:px-6">
	<div class="flex items-center gap-2">
		<InputGroup.Root class="min-w-0 flex-1 max-sm:h-10 sm:max-w-80">
			<InputGroup.Input type="search" placeholder={t('data.search')} aria-label={t('data.search')} bind:value={search} autocomplete="off" />
			<InputGroup.Addon><Search /></InputGroup.Addon>
		</InputGroup.Root>
		<Popover.Root bind:open onOpenChange={(o) => o && choose(columns[0]?.name ?? 'id')}>
			<Popover.Trigger>
				{#snippet child({ props })}
					<Button {...props} variant="outline" class="max-sm:size-10 max-sm:has-data-[icon=inline-start]:px-0" aria-label={t('Filter')}>
						<ListFilter data-icon="inline-start" /><span class="max-sm:hidden">{t('Filter')}</span>
					</Button>
				{/snippet}
			</Popover.Trigger>
			<Popover.Content align="end" class="w-80 max-w-[calc(100vw-2rem)]">
				<form onsubmit={add} aria-label={t('Only rows where')}>
					<Field.Group class="gap-3">
						<Field.Field>
							<Field.Label for="filter-column">{t('Column')}</Field.Label>
							<OptionSelect id="filter-column" value={draft.column} options={all.map((c) => ({ value: c.name, label: c.name }))} onValueChange={choose} />
						</Field.Field>
						<Field.Field>
							<Field.Label for="filter-op">{t('Condition')}</Field.Label>
							<OptionSelect id="filter-op" bind:value={draft.op} options={conditionsOf(type).map((op) => ({ value: op, label: t('rowop.' + op) }))} />
						</Field.Field>
						{#if takesValue(draft.op)}
							<Field.Field>
								<Field.Label for="filter-value">{t('Value')}</Field.Label>
								<Input
									id="filter-value"
									bind:value={draft.value}
									type={type === 'date' ? 'date' : 'text'}
									inputmode={type === 'number' ? 'decimal' : undefined}
									pattern={type === 'number' ? '\\s*-?[0-9]*[.,]?[0-9]+\\s*' : undefined}
									required
									autocomplete="off"
								/>
							</Field.Field>
						{/if}
						<Button type="submit" class="max-sm:h-10">{t('Add filter')}</Button>
					</Field.Group>
				</form>
			</Popover.Content>
		</Popover.Root>
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button {...props} variant="outline" size="icon" class="size-10 md:hidden" aria-label={t('Sort')}><ArrowUpDown /></Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content align="end" class="w-56">
				<DropdownMenu.Group>
					<DropdownMenu.Label>{t('Sort by column')}</DropdownMenu.Label>
					<DropdownMenu.RadioGroup value={sort?.column ?? ''} onValueChange={(v) => (sort = v ? { column: v, desc: sort?.desc ?? false } : null)}>
						<DropdownMenu.RadioItem value="" closeOnSelect>{t('data.sort.none')}</DropdownMenu.RadioItem>
						{#each all as c (c.name)}
							<DropdownMenu.RadioItem value={c.name} class="font-mono" closeOnSelect>{c.name}</DropdownMenu.RadioItem>
						{/each}
					</DropdownMenu.RadioGroup>
				</DropdownMenu.Group>
				{#if sort}
					<DropdownMenu.Separator />
					<DropdownMenu.CheckboxItem closeOnSelect checked={sort.desc} onCheckedChange={(v) => sort && (sort = { column: sort.column, desc: v })}>
						{t('data.sort.desc')}
					</DropdownMenu.CheckboxItem>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
	{#if filters.length}
		<ul class="flex flex-wrap gap-2" aria-label={t('Only rows where')}>
			{#each filters as f, i (i)}
				<li class="min-w-0">
					<Button
						variant="secondary"
						size="sm"
						class="max-w-full max-sm:h-10"
						aria-label={t('data.filter.remove', { filter: said(f) })}
						onclick={() => (filters = filters.filter((_, k) => k !== i))}
					>
						<span class="truncate">{said(f)}</span><X data-icon="inline-end" />
					</Button>
				</li>
			{/each}
		</ul>
	{/if}
</div>
