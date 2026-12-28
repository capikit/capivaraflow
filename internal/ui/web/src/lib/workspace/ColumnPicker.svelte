<script lang="ts">
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { useColumns } from '#lib/data/columns.js';
	import { cn } from '#lib/utils.js';

	// Names a column: picked from those of the table (what draws the field
	// says which, see provideColumns) or typed, since a column may come later.
	let {
		id,
		value,
		readonly = false,
		placeholder = '',
		class: cls = '',
		'aria-label': ariaLabel,
		onchange
	}: {
		id?: string;
		value: string;
		readonly?: boolean;
		placeholder?: string;
		class?: string;
		'aria-label'?: string;
		onchange: (v: string) => void;
	} = $props();

	const columns = useColumns();
	const uid = $props.id();
	const unknown = $derived(!!value && columns().length > 0 && !columns().some((c) => c.name === value));
</script>

<Input
	{id}
	class={cn('font-mono', cls)}
	list="{uid}-columns"
	disabled={readonly}
	{value}
	{placeholder}
	autocomplete="off"
	autocapitalize="none"
	spellcheck="false"
	aria-label={ariaLabel}
	onchange={(e) => onchange(e.currentTarget.value.trim())}
/>
<datalist id="{uid}-columns">
	{#each columns() as c (c.name)}<option value={c.name}>{t('coltype.' + c.type)}</option>{/each}
</datalist>
{#if unknown}<p class="text-xs text-pretty text-muted-foreground">{t('column.unknown')}</p>{/if}
