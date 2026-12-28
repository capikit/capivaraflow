<script lang="ts">
	import { parse, stringify } from 'yaml';
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import CodeField from '#lib/editor/CodeField.svelte';
	import { mapRows, rowsToMap, type KindField } from './kinds.js';

	// One field of a resource, edited by its type: text, number, a switch, a
	// choice, a list, pairs of key and value, or YAML for anything nested.
	// undefined is "not set" (the server's default).
	let {
		field,
		value,
		id,
		placeholder = '',
		onchange
	}: { field: KindField; value: unknown; id: string; /** What an empty text or number stands for. */ placeholder?: string; onchange: (v: unknown) => void } = $props();

	const long = new Set(['dockerfile', 'recipe', 'content', 'body']);

	// Lists and pairs keep their own rows while typing, so an empty row stays.
	let rows = $state<string[]>([]);
	let pairs = $state<{ key: string; value: string }[]>([]);
	let objText = $state('');
	let objError = $state(false);
	let seen: unknown = Symbol();

	$effect(() => {
		if (value === seen) return;
		seen = value;
		// One port is written with no list (port: 8080).
		if (field.type === 'strings') rows = value === undefined || value === null ? [] : (Array.isArray(value) ? value : [value]).map(rowText);
		if (field.type === 'map') pairs = mapRows(value);
		if (field.type === 'object') objText = value === undefined ? '' : stringify(value, { lineWidth: 0 });
	});

	function emit(v: unknown) {
		seen = v;
		onchange(v);
	}

	// An item with more than a text ({volume, path, readOnly}) is one line of
	// YAML in its row.
	const rowText = (v: unknown) => (v !== null && typeof v === 'object' ? stringify(v, { lineWidth: 0, collectionStyle: 'flow' }).trim() : String(v));
	function rowValue(r: string): unknown {
		if (/^\d+$/.test(r) && (field.name === 'ports' || field.name === 'port')) return Number(r);
		if (/^\{.*\}$/.test(r)) {
			try {
				return parse(r);
			} catch {
				/* kept as text */
			}
		}
		return r;
	}

	function setRows(next: string[]) {
		rows = next;
		const clean = next.map((r) => r.trim()).filter(Boolean);
		emit(clean.length ? clean.map(rowValue) : undefined);
	}

	function setPairs(next: { key: string; value: string }[]) {
		pairs = next;
		emit(rowsToMap(next));
	}

	function setObject(text: string) {
		objText = text;
		if (!text.trim()) {
			objError = false;
			emit(undefined);
			return;
		}
		try {
			const v = parse(text);
			objError = false;
			emit(v ?? undefined);
		} catch {
			objError = true;
		}
	}
</script>

{#if field.type === 'bool'}
	<!-- A switch left alone shows what the server does, and putting it back there leaves the field out. -->
	<Switch {id} checked={(value ?? field.default) === true} onCheckedChange={(v) => emit(v === (field.default === true) ? undefined : v)} />
{:else if field.enum?.length}
	<OptionSelect
		{id}
		value={value === undefined ? '' : String(value)}
		options={[{ value: '', label: t('infra.default') }, ...field.enum.map((v) => ({ value: v, label: v }))]}
		onValueChange={(v) => emit(v || undefined)}
	/>
{:else if field.type === 'int' || field.type === 'number'}
	<Input
		{id}
		type="number"
		step={field.type === 'int' ? 1 : 'any'}
		class="max-w-48"
		{placeholder}
		value={value === undefined || value === null ? '' : String(value)}
		oninput={(e) => {
			const s = (e.currentTarget as HTMLInputElement).value;
			emit(s === '' ? undefined : Number(s));
		}}
	/>
{:else if field.type === 'strings'}
	<div class="flex flex-col gap-2">
		{#each rows as row, i (i)}
			<div class="flex items-center gap-2">
				<Input
					id={i === 0 ? id : undefined}
					class="font-mono text-xs"
					value={row}
					aria-label={`${tn(field.label ?? field.name)} ${i + 1}`}
					oninput={(e) => setRows(rows.map((r, j) => (j === i ? (e.currentTarget as HTMLInputElement).value : r)))}
				/>
				<Button variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => setRows(rows.filter((_, j) => j !== i))}>
					<X />
				</Button>
			</div>
		{/each}
		<Button variant="outline" size="sm" class="self-start" onclick={() => (rows = [...rows, ''])}>
			<Plus />{t('Add')}
		</Button>
	</div>
{:else if field.type === 'map'}
	<div class="flex flex-col gap-2">
		{#each pairs as p, i (i)}
			<div class="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] items-center gap-2">
				<Input
					id={i === 0 ? id : undefined}
					class="font-mono text-xs"
					placeholder={t('Key')}
					aria-label={`${tn(field.label ?? field.name)}: ${t('Key')} ${i + 1}`}
					value={p.key}
					oninput={(e) => setPairs(pairs.map((q, j) => (j === i ? { ...q, key: (e.currentTarget as HTMLInputElement).value } : q)))}
				/>
				<Input
					class="font-mono text-xs"
					placeholder={field.writeOnly ? t('infra.writeOnly.value') : t('Value')}
					aria-label={`${tn(field.label ?? field.name)}: ${t('Value')} ${i + 1}`}
					type={field.writeOnly ? 'password' : 'text'}
					autocomplete="off"
					value={p.value}
					oninput={(e) => setPairs(pairs.map((q, j) => (j === i ? { ...q, value: (e.currentTarget as HTMLInputElement).value } : q)))}
				/>
				<Button variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => setPairs(pairs.filter((_, j) => j !== i))}>
					<X />
				</Button>
			</div>
		{/each}
		<Button variant="outline" size="sm" class="self-start" onclick={() => (pairs = [...pairs, { key: '', value: '' }])}>
			<Plus />{t('Add')}
		</Button>
	</div>
{:else if field.type === 'object'}
	<CodeField class="min-h-28" value={objText} language="yaml" title={field.name} onchange={setObject} />
	{#if objError}<p class="text-xs text-destructive">{t('infra.yaml.invalid')}</p>{/if}
{:else if long.has(field.name)}
	<Textarea {id} class="min-h-32 font-mono text-xs" value={value === undefined ? '' : String(value)} oninput={(e) => emit((e.currentTarget as HTMLTextAreaElement).value || undefined)} />
{:else}
	<Input {id} {placeholder} value={value === undefined ? '' : String(value)} oninput={(e) => emit((e.currentTarget as HTMLInputElement).value || undefined)} />
{/if}
