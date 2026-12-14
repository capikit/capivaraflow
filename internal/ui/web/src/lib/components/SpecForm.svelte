<script lang="ts">
	import * as Field from '#lib/components/ui/field/index.js';
	import ParamField from '#lib/editor/ParamField.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ParamSpec } from '#lib/types.js';

	// A form drawn from field specs (the same ones steps use): labels and
	// options are translated, and fields with showIf appear only when the
	// values they depend on match. Empty values are removed.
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
</script>

<Field.FieldGroup class="gap-4">
	{#each specs.filter(visible) as s (s.name)}
		<ParamField
			spec={translated(s)}
			value={values[s.name] ?? s.default}
			{readonly}
			onchange={(v) => set(s.name, v)}
		/>
	{/each}
</Field.FieldGroup>
