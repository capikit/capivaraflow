<script lang="ts" module>
	export interface Option {
		value: string;
		label: string;
		group?: string;
		disabled?: boolean;
		/** Other words that find it in a list with a search (SearchSelect). */
		keywords?: string[];
	}
</script>

<script lang="ts">
	import * as Select from '#lib/components/ui/select/index.js';
	import { cn } from '#lib/utils.js';

	// A single choice from a list, built from the shadcn-svelte Select. Options
	// with a `group` are shown under that heading, in the order given.
	let {
		value = $bindable(''),
		options,
		onValueChange,
		placeholder = '',
		disabled = false,
		id,
		size = 'default',
		class: className = '',
		'aria-label': ariaLabel,
		'aria-invalid': ariaInvalid
	}: {
		value?: string;
		options: Option[];
		onValueChange?: (v: string) => void;
		placeholder?: string;
		disabled?: boolean;
		id?: string;
		size?: 'sm' | 'default';
		class?: string;
		'aria-label'?: string;
		'aria-invalid'?: boolean;
	} = $props();

	const chosen = $derived(options.find((o) => o.value === value));
	const groups = $derived.by(() => {
		const out: { name: string; items: Option[] }[] = [];
		for (const o of options) {
			const name = o.group ?? '';
			let g = out.find((x) => x.name === name);
			if (!g) out.push((g = { name, items: [] }));
			g.items.push(o);
		}
		return out;
	});
</script>

<Select.Root type="single" bind:value {disabled} onValueChange={(v) => onValueChange?.(v)}>
	<Select.Trigger {id} {size} aria-label={ariaLabel} aria-invalid={ariaInvalid} class={cn('w-full min-w-0', className)}>
		<span data-slot="select-value" class={cn('truncate', !chosen && 'text-muted-foreground')}>
			{chosen?.label ?? placeholder}
		</span>
	</Select.Trigger>
	<Select.Content>
		{#each groups as g (g.name)}
			<Select.Group>
				{#if g.name}<Select.GroupHeading>{g.name}</Select.GroupHeading>{/if}
				{#each g.items as o (o.value)}
					<Select.Item value={o.value} label={o.label} disabled={o.disabled}>{o.label}</Select.Item>
				{/each}
			</Select.Group>
		{/each}
	</Select.Content>
</Select.Root>
