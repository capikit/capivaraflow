<script lang="ts">
	import { Plus, Trash2 } from '@lucide/svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ParamSpec } from '#lib/types.js';
	import Self from './ParamField.svelte';

	let {
		spec,
		value,
		onchange,
		readonly = false,
		compact = false
	}: { spec: ParamSpec; value: unknown; onchange: (v: unknown) => void; readonly?: boolean; compact?: boolean } = $props();

	const str = $derived(value === undefined || value === null ? '' : typeof value === 'string' ? value : typeof value === 'object' ? JSON.stringify(value, null, 2) : String(value));
	const isExpr = $derived(typeof value === 'string' && value.includes('{{'));
	const inputCls =
		'w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-sm shadow-xs outline-none transition-colors placeholder:text-muted-foreground/70 focus:border-ring focus:ring-3 focus:ring-ring/30 disabled:opacity-60';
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

<div class="grid gap-1.5">
	{#if !compact}
		<div class="flex items-baseline justify-between gap-2">
			<label class="text-[13px] font-medium" for="p-{spec.name}">
				{spec.label}{#if spec.required}<span class="text-destructive"> *</span>{/if}
			</label>
		</div>
	{/if}

	{#if spec.type === 'boolean'}
		<Switch id="p-{spec.name}" checked={!!value} disabled={readonly} onCheckedChange={(v) => onchange(v)} />
	{:else if spec.type === 'options'}
		<select id="p-{spec.name}" class="{inputCls} pr-8" disabled={readonly} value={str || String(spec.default ?? '')} onchange={(e) => onchange(e.currentTarget.value)}>
			{#each spec.options ?? [] as o}<option value={o.value}>{o.label}</option>{/each}
		</select>
	{:else if spec.type === 'code' || spec.type === 'json' || spec.multiline}
		<textarea
			id="p-{spec.name}"
			class="{inputCls} {spec.type !== 'string' || isExpr ? 'font-mono text-[12.5px]' : ''} {isExpr && spec.type === 'string' ? exprCls : ''} min-h-24 resize-y leading-relaxed"
			rows={spec.type === 'code' ? 12 : 4}
			spellcheck="false"
			placeholder={spec.placeholder}
			disabled={readonly}
			value={str}
			onchange={(e) => (spec.type === 'json' ? parseJSON(e.currentTarget.value) : onchange(e.currentTarget.value))}
		></textarea>
	{:else if spec.type === 'keyvalue' || spec.type === 'collection'}
		<div class="grid gap-2">
			{#each rows() as row, i}
				<div class="group/row flex items-start gap-2 rounded-lg border bg-muted/30 p-2">
					<div class="grid min-w-0 flex-1 gap-2 {spec.type === 'keyvalue' ? 'grid-cols-[minmax(0,2fr)_minmax(0,3fr)]' : ''}">
						{#if spec.type === 'keyvalue'}
							<input class={inputCls} placeholder={t('Name')} disabled={readonly} value={row.name ?? ''} onchange={(e) => setRow(i, 'name', e.currentTarget.value)} />
							<input class="{inputCls} {String(row.value ?? '').includes('{{') ? exprCls : ''}" placeholder="value" disabled={readonly} value={row.value ?? ''} onchange={(e) => setRow(i, 'value', e.currentTarget.value)} />
						{:else}
							{#each spec.fields ?? [] as f}
								<Self spec={f} value={row[f.name]} {readonly} onchange={(v) => setRow(i, f.name, v)} />
							{/each}
						{/if}
					</div>
					{#if !readonly}
						<button class="mt-1 grid size-7 place-items-center rounded-md text-muted-foreground hover:bg-destructive/10 hover:text-destructive" onclick={() => delRow(i)} aria-label={t('Delete')}>
							<Trash2 class="size-3.5" />
						</button>
					{/if}
				</div>
			{/each}
			{#if !readonly}
				<button class="flex h-8 items-center justify-center gap-1.5 rounded-lg border border-dashed text-xs text-muted-foreground hover:border-foreground/30 hover:text-foreground" onclick={addRow}>
					<Plus class="size-3.5" />{spec.type === 'keyvalue' ? t('Add field') : spec.name === 'rules' ? t('Add rule') : t('Add item')}
				</button>
			{/if}
		</div>
	{:else}
		<input
			id="p-{spec.name}"
			class="{inputCls} {isExpr ? exprCls : ''}"
			type={spec.secret ? 'password' : 'text'}
			autocomplete={spec.secret ? 'new-password' : 'off'}
			inputmode={spec.type === 'number' && !isExpr ? 'decimal' : undefined}
			placeholder={spec.placeholder ?? (spec.default !== undefined ? String(spec.default) : '')}
			disabled={readonly}
			value={str}
			onchange={(e) => {
				const v = e.currentTarget.value;
				if (spec.type === 'number' && v.trim() !== '' && !v.includes('{{') && !isNaN(Number(v))) onchange(Number(v));
				else onchange(v === '' ? undefined : v);
			}}
		/>
	{/if}
	{#if spec.description && !compact}
		<p class="text-xs text-muted-foreground">{spec.description}</p>
	{/if}
</div>
