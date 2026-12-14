<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { DataRow, DataTable } from '#lib/types.js';
	import { toInput, fromInput } from './format.js';

	// Adds a row (row null) or edits one, with a field per column.
	let {
		open = $bindable(false),
		table,
		row = null,
		onsave
	}: { open?: boolean; table: DataTable; row?: DataRow | null; onsave: (values: Record<string, unknown>) => Promise<void> } = $props();

	let values = $state<Record<string, unknown>>({});
	let error = $state('');
	let saving = $state(false);
	$effect(() => {
		if (open) {
			const v: Record<string, unknown> = {};
			for (const c of table.columns) v[c.name] = toInput(c.type, row?.[c.name]);
			values = v;
			error = '';
		}
	});

	const inputCls =
		'w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-sm shadow-xs outline-none focus:border-ring focus:ring-3 focus:ring-ring/30';

	async function submit(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			const out: Record<string, unknown> = {};
			for (const c of table.columns) {
				const v = fromInput(c.type, values[c.name]);
				if (row || v !== null) out[c.name] = v;
			}
			await onsave(out);
			open = false;
		} catch (err: any) {
			error = err?.message ?? String(err);
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
		<Dialog.Header>
			<Dialog.Title>{row ? t('Row {id}', { id: row.id }) : t('New row')}</Dialog.Title>
			<Dialog.Description class="font-mono text-xs">{table.name}</Dialog.Description>
		</Dialog.Header>
		<form class="grid gap-4" onsubmit={submit}>
			{#if !table.columns.length}
				<p class="text-sm text-muted-foreground">{t('data.noColumns')}</p>
			{/if}
			{#each table.columns as c (c.name)}
				<label class="grid gap-1.5">
					<span class="flex items-baseline justify-between gap-2 text-sm font-medium">
						<span class="truncate font-mono text-[13px]">{c.name}</span>
						<span class="text-xs font-normal text-muted-foreground">{t('coltype.' + c.type)}</span>
					</span>
					{#if c.type === 'boolean'}
						<Switch checked={!!values[c.name]} onCheckedChange={(v) => (values[c.name] = v)} />
					{:else if c.type === 'json'}
						<textarea class="{inputCls} min-h-24 font-mono text-[12.5px]" bind:value={values[c.name] as string}></textarea>
					{:else if c.type === 'number'}
						<input class={inputCls} type="number" step="any" bind:value={values[c.name]} />
					{:else if c.type === 'date'}
						<input class={inputCls} type="datetime-local" bind:value={values[c.name]} />
					{:else}
						<input class={inputCls} bind:value={values[c.name]} />
					{/if}
				</label>
			{/each}
			{#if error}<p class="text-sm text-destructive">{error}</p>{/if}
			<Dialog.Footer>
				<Button variant="outline" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button type="submit" disabled={saving}>{row ? t('Save') : t('Add row')}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
