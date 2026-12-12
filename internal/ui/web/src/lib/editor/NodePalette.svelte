<script lang="ts">
	import * as Command from '#lib/components/ui/command/index.js';
	import { session } from '#lib/session.svelte.js';
	import { categories, iconFor, catColor } from '#lib/node-meta.js';
	import { t } from '#lib/i18n/index.svelte.js';

	let {
		open = $bindable(false),
		onpick,
		triggersOnly = false
	}: { open?: boolean; onpick: (type: string) => void; triggersOnly?: boolean } = $props();

	$effect(() => {
		if (open) setTimeout(() => (document.querySelector('[data-slot=command-input]') as HTMLInputElement | null)?.focus(), 60);
	});

	const groups = $derived(
		categories
			.filter((c) => !triggersOnly || c === 'trigger')
			.map((c) => ({ c, items: session.nodeTypes.filter((n) => n.category === c) }))
			.filter((g) => g.items.length)
	);
</script>

<Command.Dialog bind:open title={t('Add node')} description={t('Search nodes')} class="sm:max-w-lg">
	<Command.Input placeholder={t('Search nodes')} />
	<Command.List class="max-h-[420px]">
		<Command.Empty>—</Command.Empty>
		{#each groups as g}
			<Command.Group heading={t('cat.' + g.c)}>
				{#each g.items as n (n.type)}
					{@const Icon = iconFor(n.icon)}
					<Command.Item
						value={`${n.displayName} ${n.type} ${n.description}`}
						onSelect={() => {
							open = false;
							onpick(n.type);
						}}
						class="gap-3 py-2"
					>
						<span
							class="grid size-8 shrink-0 place-items-center rounded-lg"
							style="background: color-mix(in oklch, {catColor(n.category)} 15%, var(--card)); color: {catColor(n.category)}"
						>
							<Icon class="size-4" />
						</span>
						<span class="min-w-0 flex-1">
							<span class="block text-sm font-medium">{n.displayName}</span>
							<span class="block truncate text-xs text-muted-foreground">{n.description}</span>
						</span>
						{#if n.risk !== 'read'}
							<span class="size-1.5 shrink-0 rounded-full {n.risk === 'destructive' ? 'bg-destructive' : 'bg-warning'}" title={t('risk.' + n.risk)}></span>
						{/if}
					</Command.Item>
				{/each}
			</Command.Group>
		{/each}
	</Command.List>
</Command.Dialog>
