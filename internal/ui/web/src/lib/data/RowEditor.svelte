<script lang="ts">
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import CodeField from '#lib/editor/CodeField.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { DataRow, DataTable } from '#lib/types.js';
	import { toInput, fromInput } from './format.js';

	// Adds a row (row null) or edits one, with a field per column.
	let {
		open = $bindable(false),
		table,
		row = null,
		readonly = false,
		onsave
	}: { open?: boolean; table: DataTable; row?: DataRow | null; readonly?: boolean; onsave: (values: Record<string, unknown>) => Promise<void> } = $props();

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
			<Dialog.Description class="font-mono">{table.name}</Dialog.Description>
		</Dialog.Header>
		<form onsubmit={submit}>
			<Field.FieldGroup>
				{#if !table.columns.length}
					<Field.FieldDescription>{t('data.noColumns')}</Field.FieldDescription>
				{/if}
				{#each table.columns as c (c.name)}
					{@const id = `row-${c.name}`}
					<Field.Field orientation={c.type === 'boolean' ? 'horizontal' : 'vertical'}>
						<Field.FieldLabel for={id} class="font-mono">{c.name} <Badge variant="secondary">{t('coltype.' + c.type)}</Badge></Field.FieldLabel>
						{#if c.type === 'boolean'}
							<Switch {id} disabled={readonly} checked={!!values[c.name]} onCheckedChange={(v) => (values[c.name] = v)} />
						{:else if c.type === 'json'}
							<CodeField value={String(values[c.name] ?? '')} language="json" title={c.name} {readonly} onchange={(v) => (values[c.name] = v)} />
						{:else if c.type === 'number'}
							<Input {id} disabled={readonly} type="number" step="any" bind:value={values[c.name]} />
						{:else if c.type === 'date'}
							<Input {id} disabled={readonly} type="datetime-local" bind:value={values[c.name]} />
						{:else}
							<Input {id} disabled={readonly} bind:value={values[c.name]} />
						{/if}
					</Field.Field>
				{/each}
				{#if error}<Field.FieldError>{error}</Field.FieldError>{/if}
				<Dialog.Footer>
					<Button variant="outline" type="button" onclick={() => (open = false)}>{readonly ? t('Close') : t('Cancel')}</Button>
					{#if !readonly}
						<Button type="submit" disabled={saving}>
							{#if saving}<Spinner data-icon="inline-start" />{/if}
							{row ? t('Save') : t('Add row')}
						</Button>
					{/if}
				</Dialog.Footer>
			</Field.FieldGroup>
		</form>
	</Dialog.Content>
</Dialog.Root>
