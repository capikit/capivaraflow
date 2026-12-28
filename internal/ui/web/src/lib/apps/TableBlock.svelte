<script lang="ts">
	import { Plus, Trash2, Check, X } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import * as Table from '#lib/components/ui/table/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { columnTitle, show, toInput, fromInput } from '#lib/data/format.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { cn } from '#lib/utils.js';
	import type { ColumnType } from '#lib/types.js';
	import { addRow, editRow, deleteRow } from './client.js';

	// The rows of a table block. When the block's author allows it and the
	// person is a member of the workspace (data.can), values are changed in
	// place: click a cell, type, Enter. Otherwise it only shows them.
	type Col = { name: string; type: ColumnType; title?: string };
	let {
		slug,
		block,
		data,
		onchanged
	}: {
		slug: string;
		block: string;
		data: { columns: Col[]; rows: Record<string, any>[]; total?: number; can?: string[] };
		onchanged: () => void;
	} = $props();

	const can = $derived(new Set(data.can ?? []));
	const titleOf = (c: Col) => c.title || columnTitle(c.name);
	// What capivaraflow fills in itself, and JSON, are not typed into a cell.
	const writable = (c: Col) => !['id', 'created_at', 'updated_at'].includes(c.name) && c.type !== 'json';
	// The last switch of a row stays in view at the right while the columns
	// before it are slid: on a phone it is what people came to press.
	const pinned = $derived(can.has('edit') ? data.columns.findLast((c) => c.type === 'boolean' && writable(c))?.name : undefined);
	const pin = 'max-sm:sticky max-sm:right-0 max-sm:z-1 max-sm:bg-card max-sm:shadow-[-8px_0_8px_-8px_rgb(0_0_0/0.25)]';
	const inputType = (c: Col) => (c.type === 'number' ? 'number' : c.type === 'date' ? 'datetime-local' : 'text');

	let editing = $state<{ id: number; col: string; text: string } | null>(null);
	let saving = $state(false);
	let draft = $state<Record<string, any> | null>(null);

	function start(r: Record<string, any>, c: Col) {
		if (!can.has('edit') || !writable(c) || saving) return;
		editing = { id: r.id, col: c.name, text: String(toInput(c.type, r[c.name]) ?? '') };
	}

	async function save(c: Col, r: Record<string, any>, raw: unknown) {
		const before = toInput(c.type, r[c.name]);
		if (String(before ?? '') === String(raw ?? '') && c.type !== 'boolean') {
			editing = null;
			return;
		}
		saving = true;
		try {
			const res = await editRow(slug, block, r.id, { [c.name]: fromInput(c.type, raw) });
			if (!res.shown) toast.info(t('table.saved.hidden'));
			editing = null;
			onchanged();
		} catch (e: any) {
			toast.error(e.message);
		} finally {
			saving = false;
		}
	}

	async function create() {
		if (!draft) return;
		const values: Record<string, unknown> = {};
		try {
			for (const c of data.columns.filter(writable)) {
				const v = fromInput(c.type, draft[c.name]);
				if (v !== null && !(c.type === 'boolean' && v === false)) values[c.name] = v;
			}
		} catch (e: any) {
			toast.error(e.message);
			return;
		}
		if (!Object.keys(values).length) {
			toast.error(t('Fill in at least one value'));
			return;
		}
		saving = true;
		try {
			const res = await addRow(slug, block, values);
			if (!res.shown) toast.info(t('table.saved.hidden'));
			draft = null;
			onchanged();
		} catch (e: any) {
			toast.error(e.message);
		} finally {
			saving = false;
		}
	}

	async function remove(r: Record<string, any>) {
		const ok = await confirmAction({ title: t('Delete this row?'), body: t('It cannot be brought back.'), action: t('Delete'), destructive: true });
		if (!ok) return;
		try {
			await deleteRow(slug, block, r.id);
			onchanged();
		} catch (e: any) {
			toast.error(e.message);
		}
	}

	// Focus the field a click just opened.
	const focus = (el: HTMLInputElement) => {
		el.focus();
		el.select?.();
	};
</script>

<Table.Root>
	<Table.Header>
		<Table.Row>
			{#each data.columns as c (c.name)}
				<Table.Head class={cn(c.type === 'number' && 'text-right', c.name === pinned && pin)}>{titleOf(c)}</Table.Head>
			{/each}
			{#if can.has('remove') || draft}<Table.Head class="w-0"><span class="sr-only">{t('Actions')}</span></Table.Head>{/if}
		</Table.Row>
	</Table.Header>
	<Table.Body>
		{#each data.rows as r (r.id)}
			<Table.Row>
				{#each data.columns as c (c.name)}
					{@const editable = can.has('edit') && writable(c)}
					<Table.Cell class={cn(c.type === 'number' ? 'text-right tabular-nums' : 'max-w-72', editable && 'p-0', c.name === pinned && pin)}>
						{#if editable && c.type === 'boolean'}
							<div class="px-2 py-1.5">
								<Switch class="align-middle" checked={!!r[c.name]} disabled={saving} aria-label={titleOf(c)} onCheckedChange={(v) => save(c, r, v)} />
							</div>
						{:else if editing && editing.id === r.id && editing.col === c.name}
							<Input
								{@attach focus}
								type={inputType(c)}
								step={c.type === 'number' ? 'any' : undefined}
								class={cn('h-8 rounded-none border-0 px-2 shadow-none ring-2 ring-ring ring-inset', c.type === 'number' && 'text-right')}
								aria-label={titleOf(c)}
								disabled={saving}
								bind:value={editing.text}
								onkeydown={(e) => {
									if (e.key === 'Enter') save(c, r, editing?.text);
									else if (e.key === 'Escape') editing = null;
								}}
								onblur={() => editing && save(c, r, editing.text)}
							/>
						{:else if editable}
							<button
								type="button"
								class={cn(
									'block min-h-8 w-full cursor-text truncate px-2 py-1.5 outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
									c.type === 'number' ? 'text-right' : 'text-left'
								)}
								onclick={() => start(r, c)}
							>
								{show(c.type, r[c.name]) || ' '}
							</button>
						{:else}
							<span class="block truncate">{show(c.type, r[c.name])}</span>
						{/if}
					</Table.Cell>
				{/each}
				{#if can.has('remove')}
					<Table.Cell class="w-0 py-0">
						<Tip text={t('Delete this row')}>{#snippet trigger(tip)}
							<Button {...tip} variant="ghost" size="icon-sm" class="text-muted-foreground hover:text-destructive" aria-label={t('Delete this row')} onclick={() => remove(r)}>
								<Trash2 />
							</Button>
						{/snippet}</Tip>
					</Table.Cell>
				{:else if draft}<Table.Cell class="w-0"></Table.Cell>{/if}
			</Table.Row>
		{/each}
		{#if draft}
			<Table.Row class="bg-muted/30 hover:bg-muted/30">
				{#each data.columns as c (c.name)}
					<Table.Cell class="p-1">
						{#if !writable(c)}
							<span class="px-1 text-xs text-muted-foreground">{c.type === 'json' ? '' : t('automatic')}</span>
						{:else if c.type === 'boolean'}
							<Switch class="align-middle" checked={!!draft[c.name]} aria-label={titleOf(c)} onCheckedChange={(v) => draft && (draft[c.name] = v)} />
						{:else}
							<Input
								type={inputType(c)}
								step={c.type === 'number' ? 'any' : undefined}
								class={cn('h-8 min-w-24', c.type === 'number' && 'text-right')}
								placeholder={titleOf(c)}
								aria-label={titleOf(c)}
								bind:value={draft[c.name]}
								onkeydown={(e) => {
									if (e.key === 'Enter') create();
									else if (e.key === 'Escape') draft = null;
								}}
							/>
						{/if}
					</Table.Cell>
				{/each}
				<Table.Cell class="w-0 py-0">
					<div class="flex">
						<Tip text={t('Save')}>{#snippet trigger(tip)}
							<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('Save')} disabled={saving} onclick={create}><Check /></Button>
						{/snippet}</Tip>
						<Tip text={t('Cancel')}>{#snippet trigger(tip)}
							<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('Cancel')} onclick={() => (draft = null)}><X /></Button>
						{/snippet}</Tip>
					</div>
				</Table.Cell>
			</Table.Row>
		{/if}
	</Table.Body>
</Table.Root>
{#if can.has('add') && !draft}
	<Button variant="ghost" size="sm" class="mt-1 text-muted-foreground" onclick={() => (draft = {})}>
		<Plus data-icon="inline-start" />{t('Add row')}
	</Button>
{/if}
