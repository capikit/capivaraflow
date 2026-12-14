<script lang="ts">
	import { ChevronDown } from '@lucide/svelte';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import ParamField from '#lib/editor/ParamField.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ParamSpec } from '#lib/types.js';

	// A form drawn from field specs (the same ones steps use): labels and
	// options are translated, and fields with showIf appear only when the
	// values they depend on match. Empty values are removed. Fields with a
	// group are drawn together in a section that opens on demand (open from
	// the start when one of them has a value).
	let {
		specs,
		values,
		onchange,
		readonly = false
	}: {
		specs: ParamSpec[];
		values: Record<string, any>;
		onchange: (values: Record<string, any>) => void;
		readonly?: boolean;
	} = $props();

	const visible = (s: ParamSpec) =>
		!s.showIf ||
		Object.entries(s.showIf).every(([k, vals]) =>
			vals.includes(String(values[k] ?? specs.find((x) => x.name === k)?.default ?? ''))
		);
	const translated = (s: ParamSpec): ParamSpec => ({
		...s,
		label: t(s.label),
		description: s.description ? t(s.description) : undefined,
		placeholder: s.placeholder,
		options: s.options?.map((o) => ({ ...o, label: t(o.label) })),
		fields: s.fields?.map(translated)
	});
	function set(name: string, v: unknown) {
		const next = { ...values };
		if (v === undefined || v === '') delete next[name];
		else next[name] = v;
		onchange(next);
	}

	// Ungrouped fields keep their place; a group sits where its first field is.
	const sections = $derived.by(() => {
		const out: { group?: string; specs: ParamSpec[] }[] = [];
		for (const s of specs) {
			const last = out[out.length - 1];
			const same = s.group
				? out.find((x) => x.group === s.group)
				: last && !last.group
					? last
					: undefined;
			if (same) same.specs.push(s);
			else out.push({ group: s.group, specs: [s] });
		}
		return out;
	});
	// Once the user opens or closes a section, it stays that way.
	let opened = $state<Record<string, boolean>>({});
	const filled = (list: ParamSpec[]) =>
		list.some(
			(s) => values[s.name] !== undefined && values[s.name] !== '' && values[s.name] !== s.default
		);
</script>

{#snippet fields(list: ParamSpec[])}
	{#each list.filter(visible) as s (s.name)}
		<ParamField
			spec={translated(s)}
			value={values[s.name] ?? s.default}
			{readonly}
			onchange={(v) => set(s.name, v)}
		/>
	{/each}
{/snippet}

<Field.FieldGroup class="gap-4">
	{#each sections as sec, i (sec.group ?? i)}
		{#if sec.group}
			<Collapsible.Root
				open={opened[sec.group] ?? filled(sec.specs)}
				onOpenChange={(o) => (opened[sec.group!] = o)}
				class="rounded-lg border"
			>
				<Collapsible.Trigger
					class="group flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2 text-left text-sm font-medium outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
				>
					{t(sec.group)}
					<ChevronDown
						class="size-4 text-muted-foreground transition-transform group-data-[state=open]:rotate-180"
					/>
				</Collapsible.Trigger>
				<Collapsible.Content class="border-t p-3">
					<Field.FieldGroup class="gap-4">
						{@render fields(sec.specs)}
					</Field.FieldGroup>
				</Collapsible.Content>
			</Collapsible.Root>
		{:else}
			{@render fields(sec.specs)}
		{/if}
	{/each}
</Field.FieldGroup>
