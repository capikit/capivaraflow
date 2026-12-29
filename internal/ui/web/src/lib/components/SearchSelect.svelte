<script lang="ts">
	import { Check, ChevronsUpDown } from '@lucide/svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import type { Option } from './OptionSelect.svelte';
	import { score } from './match.js';

	// A single choice from a long list, found by typing: the shadcn-svelte
	// combobox (a popover with a command list). For short lists use OptionSelect.
	let {
		value = $bindable(''),
		options,
		onValueChange,
		placeholder = '',
		id,
		class: className = '',
		'aria-label': ariaLabel
	}: {
		value?: string;
		options: Option[];
		onValueChange?: (v: string) => void;
		placeholder?: string;
		id?: string;
		class?: string;
		'aria-label'?: string;
	} = $props();

	let open = $state(false);
	const chosen = $derived(options.find((o) => o.value === value));

	function pick(v: string) {
		open = false;
		if (v === value) return;
		value = v;
		onValueChange?.(v);
	}
</script>

<Popover.Root bind:open>
	<Popover.Trigger>
		{#snippet child({ props })}
			<Button {...props} {id} variant="outline" role="combobox" aria-expanded={open} aria-label={ariaLabel} class={cn('w-full min-w-0 justify-between font-normal max-sm:h-10', className)}>
				<span class={cn('truncate', !chosen && 'text-muted-foreground')}>{chosen?.label ?? placeholder}</span>
				<ChevronsUpDown class="opacity-50" />
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content class="w-(--bits-popover-anchor-width) min-w-64 p-0" align="start">
		<Command.Root filter={score}>
			<Command.Input placeholder={t('Search')} />
			<Command.List class="max-h-64">
				<Command.Empty>{t('Nothing found')}</Command.Empty>
				<!-- Only inside a group does the list put the best answers first. -->
				<Command.Group>
					{#each options as o (o.value)}
						<Command.Item value={o.label} keywords={[o.value, ...(o.keywords ?? [])]} onSelect={() => pick(o.value)}>
							<span class="truncate">{o.label}</span>
							<Check class={cn('ml-auto', o.value !== value && 'opacity-0')} />
						</Command.Item>
					{/each}
				</Command.Group>
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
