<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { Plus, Trash2 } from '@lucide/svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { SECRET_MARK, type ParamSpec } from '#lib/types.js';
	import Self from './ParamField.svelte';
	import CodeField from './CodeField.svelte';
	import type { StudioContext } from './CodeStudio.svelte';
	import WorkflowPicker from '#lib/workspace/WorkflowPicker.svelte';
	import TablePicker from '#lib/workspace/TablePicker.svelte';
	import ColumnPicker from '#lib/workspace/ColumnPicker.svelte';
	import MediaPicker from '#lib/media/MediaPicker.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { cn } from '#lib/utils.js';
	import { Maximize2, KeyRound, X } from '@lucide/svelte';
	import * as InputGroup from '#lib/components/ui/input-group/index.js';

	let {
		spec,
		value,
		onchange,
		readonly = false,
		compact = false,
		language,
		languageLabel,
		filename,
		studio,
		id: given
	}: {
		spec: ParamSpec;
		value: unknown;
		onchange: (v: unknown) => void;
		readonly?: boolean;
		compact?: boolean;
		language?: string;
		languageLabel?: string;
		/** The file a code field holds, when it holds one. */
		filename?: string;
		/** Lets the code window run the step and show its data. */
		studio?: StudioContext;
		/** Tells the field from others of the same name (each item of a list has its own). */
		id?: string;
	} = $props();
	const id = $derived(given ?? `p-${spec.name}`);

	const lang = $derived(
		language || spec.language || (spec.type === 'json' ? 'json' : 'javascript')
	);
	function codeChange(v: string) {
		if (spec.type === 'json') parseJSON(v);
		else onchange(v);
	}

	// A list in a text field (the assistant and the files write one) shows as
	// people type it: one per line, or apart by commas.
	const listed = $derived(
		spec.type === 'string' && Array.isArray(value) && value.every((v) => typeof v !== 'object')
	);
	const str = $derived(
		value === undefined || value === null
			? ''
			: listed
				? (value as unknown[]).join(spec.multiline ? '\n' : ', ')
				: typeof value === 'string'
					? value
					: typeof value === 'object'
						? JSON.stringify(value, null, 2)
						: String(value)
	);
	// A secret that is saved comes as the mark: it shows as set, and only a
	// new value (or clearing it) is sent back; the mark itself keeps it.
	let changing = $state(false);
	const secretSet = $derived(spec.secret && value === SECRET_MARK);
	const isExpr = $derived(typeof value === 'string' && value.includes('{{'));
	const exprCls = 'font-mono text-[12.5px] border-agent/50! bg-agent-soft!';

	function rows(): any[] {
		return Array.isArray(value) ? (value as any[]) : [];
	}
	function setRow(i: number, key: string, v: unknown) {
		const list = rows().map((r) => ({ ...r }));
		list[i] = { ...list[i], [key]: v };
		onchange(list);
	}
	function addRow() {
		const blank: Record<string, unknown> = {};
		if (spec.type === 'keyvalue') Object.assign(blank, { name: '', value: '' });
		for (const f of spec.fields ?? []) if (f.default !== undefined) blank[f.name] = f.default;
		onchange([...rows(), blank]);
	}
	// A field of a collection row with showIf appears only when the row's
	// values it depends on match (like SpecForm does for whole fields).
	function rowShows(row: Record<string, unknown>, f: ParamSpec): boolean {
		return (
			!f.showIf ||
			Object.entries(f.showIf).every(([k, vals]) =>
				vals.includes(String(row[k] ?? spec.fields?.find((x) => x.name === k)?.default ?? ''))
			)
		);
	}
	function delRow(i: number) {
		onchange(rows().filter((_, j) => j !== i));
	}
	function parseJSON(s: string) {
		try {
			onchange(s.trim() ? JSON.parse(s) : undefined);
		} catch {
			onchange(s); // keep text (may be an expression); validated on run
		}
	}
</script>

<div class="grid grid-cols-[minmax(0,1fr)] gap-1.5">
	{#if !compact}
		<div class="flex items-baseline justify-between gap-2">
			<label class="text-[13px] font-medium" for={id}>
				{spec.label}{#if spec.required}<span class="text-destructive"> *</span>{/if}
			</label>
		</div>
	{/if}

	{#if spec.type === 'boolean'}
		<Switch
			{id}
			checked={!!value}
			disabled={readonly}
			onCheckedChange={(v) => onchange(v)}
		/>
	{:else if spec.type === 'options'}
		<OptionSelect
			{id}
			disabled={readonly}
			value={str || String(spec.default ?? '')}
			options={(spec.options ?? []).map((o) => ({ value: String(o.value), label: o.label }))}
			onValueChange={(v) => onchange(v)}
		/>
	{:else if spec.type === 'workflow'}
		<WorkflowPicker {id} value={str} {readonly} onchange={(v) => onchange(v)} />
	{:else if spec.type === 'table'}
		<TablePicker {id} value={str} {readonly} onchange={(v) => onchange(v)} />
	{:else if spec.type === 'column'}
		<ColumnPicker {id} value={str} placeholder={spec.placeholder} {readonly} onchange={(v) => onchange(v === '' ? undefined : v)} />
	{:else if spec.type === 'image'}
		<MediaPicker {id} value={str} placeholder={spec.placeholder} onchange={(v) => onchange(v === '' ? undefined : v)} />
	{:else if spec.type === 'code' || (spec.type === 'json' && !isExpr)}
		<CodeField
			value={str}
			language={lang}
			{languageLabel}
			{filename}
			title={spec.label}
			{readonly}
			placeholder={spec.placeholder}
			{studio}
			onchange={codeChange}
		/>
	{:else if spec.type === 'json' || spec.multiline}
		<Textarea
			{id}
			class={cn(
				'min-h-24 resize-y leading-relaxed',
				(spec.type !== 'string' || isExpr) && 'font-mono text-[12.5px]',
				isExpr && spec.type === 'string' && exprCls
			)}
			rows={4}
			spellcheck="false"
			placeholder={spec.placeholder}
			disabled={readonly}
			value={str}
			onchange={(e) =>
				spec.type === 'json' ? parseJSON(e.currentTarget.value) : onchange(e.currentTarget.value)}
		/>
	{:else if spec.type === 'keyvalue' || spec.type === 'collection'}
		<div class="grid gap-2">
			{#each rows() as row, i}
				<div class="group/row flex items-start gap-2 rounded-lg border bg-muted/30 p-2">
					<div
						class="grid min-w-0 flex-1 gap-2 {spec.type === 'keyvalue'
							? 'grid-cols-[minmax(0,2fr)_minmax(0,3fr)]'
							: ''}"
					>
						{#if spec.type === 'keyvalue'}
							<Input
								placeholder={t('Name')}
								disabled={readonly}
								value={row.name ?? ''}
								onchange={(e) => setRow(i, 'name', e.currentTarget.value)}
							/>
							<Input
								class={cn(String(row.value ?? '').includes('{{') && exprCls)}
								placeholder={t('value')}
								disabled={readonly}
								value={row.value ?? ''}
								onchange={(e) => setRow(i, 'value', e.currentTarget.value)}
							/>
						{:else}
							{#each (spec.fields ?? []).filter((f) => rowShows(row, f)) as f}
								<Self
									spec={f}
									id="{id}-{i}-{f.name}"
									value={row[f.name]}
									filename={f.filenameFrom ? String(row[f.filenameFrom] ?? '') : undefined}
									{readonly}
									onchange={(v) => setRow(i, f.name, v)}
								/>
							{/each}
						{/if}
					</div>
					{#if !readonly}
						<Button
							variant="ghost"
							size="icon-sm"
							class="mt-0.5 text-muted-foreground"
							onclick={() => delRow(i)}
							aria-label={t('Delete')}
						>
							<Trash2 />
						</Button>
					{/if}
				</div>
			{/each}
			{#if !readonly}
				<Button
					variant="outline"
					size="sm"
					class="border-dashed text-muted-foreground"
					onclick={addRow}
				>
					<Plus data-icon="inline-start" />{spec.type === 'keyvalue'
						? t('Add field')
						: spec.name === 'rules'
							? t('Add rule')
							: t('Add item')}
				</Button>
			{/if}
		</div>
	{:else if secretSet && !changing}
		<InputGroup.Root>
			<InputGroup.Addon><KeyRound /></InputGroup.Addon>
			<InputGroup.Input {id} type="password" value={SECRET_MARK} readonly disabled aria-label={t('secret.set')} />
			<InputGroup.Addon align="inline-end">
				<InputGroup.Text class="text-xs">{t('secret.set')}</InputGroup.Text>
				{#if !readonly}
					<InputGroup.Button onclick={() => (changing = true)}>{t('Change')}</InputGroup.Button>
					<InputGroup.Button size="icon-xs" aria-label={t('secret.clear')} onclick={() => onchange('')}><X /></InputGroup.Button>
				{/if}
			</InputGroup.Addon>
		</InputGroup.Root>
	{:else if secretSet}
		<InputGroup.Root>
			<!-- svelte-ignore a11y_autofocus -->
			<InputGroup.Input
				{id}
				type="password"
				autocomplete="new-password"
				autofocus
				placeholder={t('secret.new')}
				onchange={(e) => {
					const v = e.currentTarget.value;
					if (v !== '') {
						changing = false;
						onchange(v);
					}
				}}
			/>
			<InputGroup.Addon align="inline-end">
				<InputGroup.Button onclick={() => (changing = false)}>{t('Cancel')}</InputGroup.Button>
			</InputGroup.Addon>
		</InputGroup.Root>
	{:else}
		<Input
			{id}
			class={cn(isExpr && exprCls)}
			type={spec.secret ? 'password' : 'text'}
			autocomplete={spec.secret ? 'new-password' : 'off'}
			inputmode={spec.type === 'number' && !isExpr ? 'decimal' : undefined}
			placeholder={spec.placeholder ?? (spec.default !== undefined ? String(spec.default) : '')}
			disabled={readonly}
			value={str}
			onchange={(e) => {
				const v = e.currentTarget.value;
				if (spec.type === 'number' && v.trim() !== '' && !v.includes('{{') && !isNaN(Number(v)))
					onchange(Number(v));
				else onchange(v === '' ? undefined : v);
			}}
		/>
	{/if}
	{#if spec.description && !compact}
		<p class="text-xs text-muted-foreground">{spec.description}</p>
	{/if}
</div>
