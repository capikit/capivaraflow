<script lang="ts">
	import { Plus, Trash2 } from '@lucide/svelte';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import ColumnPicker from '#lib/workspace/ColumnPicker.svelte';
	import TablePicker from '#lib/workspace/TablePicker.svelte';
	import { useColumns } from '#lib/data/columns.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { AppFilter, AppPage } from '#lib/types.js';
	import { PERIODS } from './periods.js';

	// What belongs to the whole page: its title, how often its data is read
	// again, and the filters visitors get at the top.
	let { page, onchange }: { page: AppPage; onchange: (patch: Partial<AppPage>) => void } = $props();

	const REFRESH = [0, 10, 30, 60, 300, 900, -1];
	const filters = $derived(page.filters ?? []);
	const columns = useColumns();
	/** The table the page is about: that of its first block with one. */
	const table = $derived(page.sections.flatMap((s) => s.blocks).find((b) => typeof b.props.table === 'string' && b.props.table)?.props.table as string | undefined);

	function setFilter(i: number, patch: Partial<AppFilter>) {
		onchange({ filters: filters.map((f, j) => (j === i ? { ...f, ...patch } : f)) });
	}
	function addFilter(kind: AppFilter['kind']) {
		const f: AppFilter = { id: 'f' + Math.random().toString(36).slice(2, 8), label: '', kind, column: '' };
		if (kind === 'period') {
			f.column = 'created_at';
			f.default = '30d';
		} else if (kind === 'search') f.column = columns().find((c) => c.type === 'text')?.name ?? '';
		else f.table = table;
		onchange({ filters: [...filters, f] });
	}
</script>

<Field.FieldGroup class="gap-4">
	<Field.Field>
		<Field.FieldLabel for="pg-title">{t('Page title')}</Field.FieldLabel>
		<Input id="pg-title" class="h-8 pointer-coarse:h-10" value={page.title} onchange={(e) => e.currentTarget.value.trim() && onchange({ title: e.currentTarget.value.trim() })} />
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="pg-group">{t('Group in the menu')}</Field.FieldLabel>
		<Input id="pg-group" class="h-8 pointer-coarse:h-10" maxlength={60} value={page.group ?? ''} onchange={(e) => onchange({ group: e.currentTarget.value.trim() })} />
		<Field.FieldDescription>{t('page.group.help')}</Field.FieldDescription>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="pg-summary">{t('What the page is about')}</Field.FieldLabel>
		<Textarea id="pg-summary" rows={2} maxlength={300} value={page.summary ?? ''} onchange={(e) => onchange({ summary: e.currentTarget.value.trim() })} />
		<Field.FieldDescription>{t('page.summary.help')}</Field.FieldDescription>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel for="pg-refresh">{t('Read the data again')}</Field.FieldLabel>
		<OptionSelect
			id="pg-refresh"
			size="sm"
			class="pointer-coarse:h-10!"
			value={String(page.refresh ?? 0)}
			onValueChange={(v) => onchange({ refresh: +v })}
			options={REFRESH.map((r) => ({ value: String(r), label: t('refresh.' + r) }))}
		/>
	</Field.Field>
	<Field.Field>
		<Field.FieldLabel>{t('Filters of the page')}</Field.FieldLabel>
		<Field.FieldDescription>{t('apps.filters.help')}</Field.FieldDescription>
		{#each filters as f, i (f.id)}
			<div class="flex flex-col gap-2 rounded-md border p-2.5">
				<div class="flex items-center gap-2">
					<span class="text-xs font-medium">{t('filter.' + f.kind)}</span>
					<Button variant="ghost" size="icon-sm" class="ml-auto size-6 pointer-coarse:size-10" onclick={() => onchange({ filters: filters.filter((_, j) => j !== i) })} aria-label={t('Delete')}>
						<Trash2 />
					</Button>
				</div>
				<Input class="h-8 pointer-coarse:h-10" placeholder={t('Label')} value={f.label} onchange={(e) => setFilter(i, { label: e.currentTarget.value })} aria-label={t('Label')} />
				<ColumnPicker
					class="h-8 text-xs pointer-coarse:h-10"
					placeholder={f.kind === 'period' ? 'created_at' : t('Column')}
					value={f.column ?? ''}
					onchange={(column) => setFilter(i, { column: column || (f.kind === 'period' ? 'created_at' : '') })}
					aria-label={t('Column')}
				/>
				{#if !f.column}<p class="text-xs text-pretty text-muted-foreground">{t('filter.needsColumn')}</p>{/if}
				{#if f.kind === 'period'}
					<OptionSelect
						size="sm"
						class="pointer-coarse:h-10!"
						value={f.default || '30d'}
						onValueChange={(v) => setFilter(i, { default: v })}
						options={PERIODS.map((p) => ({ value: p, label: t('period.' + p) }))}
						aria-label={t('Starts at')}
					/>
				{:else if f.kind === 'select'}
					<Input
						class="h-8 text-xs pointer-coarse:h-10"
						placeholder={t('Choices, separated by commas')}
						value={(f.options ?? []).join(', ')}
						onchange={(e) => setFilter(i, { options: e.currentTarget.value.split(',').map((s) => s.trim()).filter(Boolean) })}
						aria-label={t('Choices, separated by commas')}
					/>
					<label class="text-xs text-muted-foreground" for="table-{f.id}">{t('or the table to take them from')}</label>
					<TablePicker id="table-{f.id}" value={f.table ?? ''} onchange={(name) => setFilter(i, { table: name })} />
				{/if}
			</div>
		{/each}
		<div class="flex flex-wrap gap-1.5">
			{#each ['period', 'select', 'search'] as const as kind (kind)}
				<Button variant="outline" size="sm" class="pointer-coarse:h-10" onclick={() => addFilter(kind)}><Plus data-icon="inline-start" />{t('filter.' + kind)}</Button>
			{/each}
		</div>
	</Field.Field>
</Field.FieldGroup>
