<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import { session } from '#lib/session.svelte.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import { categories, stepColor } from '#lib/node-meta.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { NodeType } from '#lib/types.js';

	let {
		open = $bindable(false),
		onpick,
		triggersOnly = false
	}: {
		open?: boolean;
		onpick: (type: string, preset?: Preset) => void;
		triggersOnly?: boolean;
	} = $props();

	type Preset = { params?: Record<string, unknown>; name?: string };
	// One palette entry: a step type, or the Code step with a language picked.
	type Entry = { key: string; n: NodeType; title: string; description: string; preset?: Preset };

	$effect(() => {
		if (open)
			setTimeout(
				() =>
					(document.querySelector('[data-slot=command-input]') as HTMLInputElement | null)?.focus(),
				60
			);
	});

	// Steps are grouped by layer, each in its wire colour: the process steps,
	// the infrastructure steps, and integrations with outside products (named
	// after the product, so searching "Docker" finds them). Typing searches all.
	const sections = [
		{ id: 'flow', label: 'layer.flow', color: 'var(--layer-flow)' },
		{ id: 'data', label: 'layer.data', color: 'var(--layer-data)' },
		{ id: 'infra', label: 'Infra', color: 'var(--layer-infra)' },
		{ id: 'integrations', label: 'Integrations', color: 'var(--muted-foreground)' }
	];
	let section = $state('flow');
	let query = $state('');
	const sectionOf = (n: NodeType) =>
		n.product ? 'integrations' : n.layer === 'infra' || n.layer === 'data' ? n.layer : 'flow';
	const groups = $derived.by(() => {
		const pool = session.nodeTypes.filter(
			(n) =>
				(!triggersOnly || n.category === 'trigger') &&
				(query.trim() || triggersOnly || sectionOf(n) === section)
		);
		const entry = (n: NodeType): Entry => ({
			key: n.type,
			n,
			title: n.displayName,
			description: n.description
		});
		if (!query.trim() && section === 'integrations' && !triggersOnly) {
			const products = [...new Set(pool.map((n) => n.product!))].sort();
			return products.map((p) => ({
				heading: p,
				items: pool.filter((n) => n.product === p).map(entry)
			}));
		}
		// The Code step appears once per language, so "add Go" is one pick.
		const code = pool.find((n) => n.type === 'core.code');
		const langs = code?.params.find((p) => p.name === 'language')?.options ?? [];
		const codeGroup = code
			? [
					{
						heading: t('Code'),
						items: langs.map((o) => ({
							key: 'core.code:' + o.value,
							n: code,
							title: o.label,
							description:
								o.value === 'javascript'
									? t('code.js.description')
									: t('code.lang.description', { lang: o.label }),
							preset: {
								params: { language: o.value },
								name: t('code.lang.name', { lang: o.label })
							}
						}))
					}
				]
			: [];
		return [
			...categories
				.map((c) => ({
					heading: t('cat.' + c),
					items: pool.filter((n) => n.category === c && n.type !== 'core.code').map(entry)
				}))
				.filter((g) => g.items.length),
			...codeGroup
		];
	});
	$effect(() => {
		if (!open) query = '';
	});

	// Word-prefix search, best match first: the step's name, then its type and
	// product, then its description. ("go" finds Go, not every word holding g, o.)
	function filter(value: string, search: string, keywords?: string[]): number {
		const q = search.trim().toLowerCase();
		if (!q) return 1;
		const title = value.toLowerCase();
		const words = (x: string) => x.split(/[^\p{L}\p{N}]+/u);
		if (title.startsWith(q)) return 1;
		if (words(title).some((w) => w.startsWith(q))) return 0.8;
		const [key = '', product = '', description = ''] = (keywords ?? []).map((k) => k.toLowerCase());
		if (words(key + ' ' + product).some((w) => w.startsWith(q))) return 0.6;
		if (q.length >= 3 && description.includes(q)) return 0.3;
		return 0;
	}
</script>

<Command.Dialog
	bind:open
	title={t('Add node')}
	description={t('Search nodes')}
	class="sm:max-w-lg"
	{filter}
>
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
					<span
						class="absolute inset-x-3 bottom-0 h-[2px] rounded-t-sm"
						style:background={section === sct.id ? sct.color : 'transparent'}
					></span>
					{t(sct.label)}
				</button>
			{/each}
		</div>
	{/if}
	<Command.List class="max-h-[min(420px,60dvh)]">
		<Command.Empty>—</Command.Empty>
		{#each groups as g}
			<Command.Group heading={g.heading}>
				{#each g.items as e (e.key)}
					{@const n = e.n}
					<Command.Item
						value={e.title}
						keywords={[e.key, n.product ?? '', e.description]}
						onSelect={() => {
							open = false;
							onpick(n.type, e.preset);
						}}
						class="gap-3 py-2"
					>
						<span
							class="grid size-8 shrink-0 place-items-center rounded-[var(--radius)]"
							style="background: color-mix(in oklch, {stepColor(
								n
							)} 15%, var(--card)); color: {stepColor(n)}"
						>
							<StepIcon type={n} node={e.preset} class="size-4" />
						</span>
						<span class="min-w-0 flex-1">
							<span class="block text-sm font-medium">{e.title}</span>
							<span class="block truncate text-xs text-muted-foreground">{e.description}</span>
						</span>
						{#if n.risk !== 'read'}
							<Tip text={t('risk.' + n.risk)}>
								{#snippet trigger(tip)}<span
										class="size-1.5 shrink-0 rounded-full {n.risk === 'destructive'
											? 'bg-destructive'
											: 'bg-warning'}"
										{...tip}
									></span>{/snippet}
							</Tip>
						{/if}
					</Command.Item>
				{/each}
			</Command.Group>
		{/each}
	</Command.List>
</Command.Dialog>
