<script lang="ts">
	import * as Command from '#lib/components/ui/command/index.js';
	import { session } from '#lib/session.svelte.js';
	import { categories, iconFor, catColor } from '#lib/node-meta.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { NodeType } from '#lib/types.js';

	let {
		open = $bindable(false),
		onpick,
		triggersOnly = false
	}: { open?: boolean; onpick: (type: string) => void; triggersOnly?: boolean } = $props();

	$effect(() => {
		if (open) setTimeout(() => (document.querySelector('[data-slot=command-input]') as HTMLInputElement | null)?.focus(), 60);
	});

	// Steps are grouped by layer, each in its wire colour: the process steps,
	// the infrastructure steps, and integrations with outside products (named
	// after the product, so searching "Docker" finds them). Typing searches all.
	const sections = [
		{ id: 'flow', label: 'layer.flow', color: 'var(--layer-flow)' },
		{ id: 'infra', label: 'layer.infra', color: 'var(--layer-infra)' },
		{ id: 'integrations', label: 'Integrations', color: 'var(--muted-foreground)' }
	];
	let section = $state('flow');
	let query = $state('');
	const sectionOf = (n: NodeType) => (n.product ? 'integrations' : n.layer === 'infra' ? 'infra' : 'flow');
	const groups = $derived.by(() => {
		const pool = session.nodeTypes.filter((n) => (!triggersOnly || n.category === 'trigger') && (query.trim() || triggersOnly || sectionOf(n) === section));
		if (!query.trim() && section === 'integrations' && !triggersOnly) {
			const products = [...new Set(pool.map((n) => n.product!))].sort();
			return products.map((p) => ({ heading: p, items: pool.filter((n) => n.product === p) }));
		}
		return categories
			.map((c) => ({ heading: t('cat.' + c), items: pool.filter((n) => n.category === c) }))
			.filter((g) => g.items.length);
	});
	$effect(() => {
		if (!open) query = '';
	});
</script>

<Command.Dialog bind:open title={t('Add node')} description={t('Search nodes')} class="sm:max-w-lg">
	<Command.Input placeholder={t('Search nodes')} bind:value={query} />
	{#if !triggersOnly && !query.trim()}
		<div class="flex gap-1 border-b px-2 py-1.5" role="tablist" aria-label={t('Layers')}>
			{#each sections as sct}
				<button
					role="tab"
					aria-selected={section === sct.id}
					class="relative flex-1 rounded-[var(--radius)] px-2 py-1.5 text-[13.5px] text-muted-foreground hover:bg-accent aria-selected:bg-accent aria-selected:font-medium aria-selected:text-foreground"
					onclick={() => (section = sct.id)}
				>
					<span class="absolute inset-x-3 bottom-0 h-[2px] rounded-t-sm" style:background={section === sct.id ? sct.color : 'transparent'}></span>
					{t(sct.label)}
				</button>
			{/each}
		</div>
	{/if}
	<Command.List class="max-h-[min(420px,60dvh)]">
		<Command.Empty>—</Command.Empty>
		{#each groups as g}
			<Command.Group heading={g.heading}>
				{#each g.items as n (n.type)}
					{@const Icon = iconFor(n.icon)}
					<Command.Item
						value={`${n.displayName} ${n.type} ${n.product ?? ''} ${n.description}`}
						onSelect={() => {
							open = false;
							onpick(n.type);
						}}
						class="gap-3 py-2"
					>
						<span
							class="grid size-8 shrink-0 place-items-center rounded-[var(--radius)]"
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
