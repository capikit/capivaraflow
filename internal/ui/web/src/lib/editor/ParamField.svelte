<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { Plus, Trash2 } from '@lucide/svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ParamSpec } from '#lib/types.js';
	import Self from './ParamField.svelte';
	import CodeEditor from './CodeEditor.svelte';
	import WorkflowPicker from '#lib/workspace/WorkflowPicker.svelte';
	import TablePicker from '#lib/workspace/TablePicker.svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { cn } from '#lib/utils.js';
	import { Maximize2 } from '@lucide/svelte';

	let {
		spec,
		value,
		onchange,
		readonly = false,
		compact = false,
		language,
		languageLabel
	}: {
		spec: ParamSpec;
		value: unknown;
		onchange: (v: unknown) => void;
		readonly?: boolean;
		compact?: boolean;
		language?: string;
		languageLabel?: string;
	} = $props();

	const lang = $derived(
		language || spec.language || (spec.type === 'json' ? 'json' : 'javascript')
	);
	const langLabel: Record<string, string> = {
		javascript: 'JavaScript',
		python: 'Python',
		json: 'JSON',
		shell: 'Shell',
		sql: 'SQL'
	};
	let expanded = $state(false);
	let cursor = $state({ line: 1, col: 1 });
	function codeChange(v: string) {
		if (spec.type === 'json') parseJSON(v);
		else onchange(v);
	}

	const str = $derived(
		value === undefined || value === null
			? ''
			: typeof value === 'string'
				? value
				: typeof value === 'object'
					? JSON.stringify(value, null, 2)
					: String(value)
	);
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
			<label class="text-[13px] font-medium" for="p-{spec.name}">
				{spec.label}{#if spec.required}<span class="text-destructive"> *</span>{/if}
			</label>
		</div>
	{/if}

	{#if spec.type === 'boolean'}
		<Switch
			id="p-{spec.name}"
			checked={!!value}
			disabled={readonly}
			onCheckedChange={(v) => onchange(v)}
		/>
	{:else if spec.type === 'options'}
		<OptionSelect
			id="p-{spec.name}"
			disabled={readonly}
			value={str || String(spec.default ?? '')}
			options={(spec.options ?? []).map((o) => ({ value: String(o.value), label: o.label }))}
			onValueChange={(v) => onchange(v)}
		/>
	{:else if spec.type === 'workflow'}
		<WorkflowPicker id="p-{spec.name}" value={str} {readonly} onchange={(v) => onchange(v)} />
	{:else if spec.type === 'table'}
		<TablePicker id="p-{spec.name}" value={str} {readonly} onchange={(v) => onchange(v)} />
	{:else if spec.type === 'code' || (spec.type === 'json' && !isExpr)}
		<div class="group/code relative">
			<CodeEditor
				value={str}
				language={lang}
				{readonly}
				placeholder={spec.placeholder}
				class="max-h-80 [&_.cm-editor]:max-h-80 [&_.cm-scroller]:min-h-32"
				onchange={codeChange}
			/>
			<Tip text={t('Open in full editor')}>
				{#snippet trigger(tip)}<Button
						{...tip}
						variant="secondary"
						size="icon-xs"
						class="absolute top-1.5 right-1.5 opacity-0 transition-opacity group-focus-within/code:opacity-100 group-hover/code:opacity-100"
						onclick={() => (expanded = true)}
						aria-label={t('Open in full editor')}
					>
						<Maximize2 />
					</Button>{/snippet}
			</Tip>
		</div>
		<Dialog.Root bind:open={expanded}>
			<Dialog.Content
				class="flex h-[86vh] max-w-[min(1100px,94vw)] flex-col gap-3 sm:max-w-[min(1100px,94vw)]"
			>
				<Dialog.Header>
					<Dialog.Title class="flex items-center gap-2">
						{spec.label}<Badge variant="secondary">
							{languageLabel ?? langLabel[lang] ?? lang}
						</Badge>
					</Dialog.Title>
					<Dialog.Description>{t('code.editor.help')}</Dialog.Description>
				</Dialog.Header>
				{#if expanded}
					<CodeEditor
						value={str}
						language={lang}
						{readonly}
						class="min-h-0 flex-1 text-[13.5px] [&_.cm-editor]:h-full"
						onchange={codeChange}
						oncursor={(c) => (cursor = c)}
					/>
				{/if}
				<div class="flex items-center justify-between text-xs text-muted-foreground">
					<span class="tabular-nums">
						{t('Line {line}, column {col}', { line: cursor.line, col: cursor.col })}
					</span>
					<span>Ctrl+F · Ctrl+Space · Ctrl+Z</span>
				</div>
			</Dialog.Content>
		</Dialog.Root>
	{:else if spec.type === 'json' || spec.multiline}
		<Textarea
			id="p-{spec.name}"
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
									value={row[f.name]}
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
	{:else}
		<Input
			id="p-{spec.name}"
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
