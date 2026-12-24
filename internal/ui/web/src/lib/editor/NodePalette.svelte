<script lang="ts">
	import { untrack } from 'svelte';
	import { ArrowLeft } from '@lucide/svelte';
	import Tip from '#lib/components/Tip.svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import { brandFor } from '#lib/brands.js';
	import { iconFor, stepColor } from '#lib/node-meta.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { NodeType } from '#lib/types.js';
	import { titleIn, toolsOf, type Tool } from './tools.js';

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
	// One step to pick: a step type, or the Code step with a language chosen.
	type Entry = { key: string; n: NodeType; title: string; description: string; preset?: Preset };
	type Group = { heading: string; tools?: Tool[]; entries?: Entry[] };

	const ownIcons: Record<string, string> = {
		trigger: 'play',
		logic: 'git-branch',
		data: 'pen-line',
		code: 'code',
		ai: 'sparkles',
		tables: 'table',
		http: 'globe',
		email: 'mail',
		infra: 'layers',
		ssh: 'server'
	};

	const ownColours: Record<string, string> = {
		infra: 'var(--layer-infra)',
		ssh: 'var(--layer-infra)',
		tables: 'var(--layer-data)'
	};

	const mobile = new IsMobile();
	let query = $state('');
	let toolId = $state('');
	let selected = $state('');

	const lists = $derived(toolsOf(session.nodeTypes, triggersOnly));
	const all = $derived([...lists.own, ...lists.outside]);
	const tool = $derived(all.find((x) => x.id === toolId));
	const typing = $derived(!!query.trim());

	const nameOf = (x: Tool) => (x.outside ? x.name : t(x.name));

	// The Code step appears once per language, so "add Go" is one pick.
	function entriesOf(types: NodeType[], inside?: Tool): Entry[] {
		return types.flatMap((n): Entry[] => {
			if (n.type !== 'core.code')
				return [
					{
						key: n.type,
						n,
						title: inside ? titleIn(inside, n.displayName) : n.displayName,
						description: n.description
					}
				];
			const langs = n.params.find((p) => p.name === 'language')?.options ?? [];
			return langs.map((o) => ({
				key: 'core.code:' + o.value,
				n,
				title: o.label,
				description:
					o.value === 'javascript'
						? t('code.js.description')
						: t('code.lang.description', { lang: o.label }),
				preset: { params: { language: o.value }, name: t('code.lang.name', { lang: o.label }) }
			}));
		});
	}

	// Three views: every tool, one tool's steps, and what a search finds.
	const groups = $derived.by((): Group[] => {
		const list: Group[] = tool
			? [
					{ heading: t('steps.starts'), entries: entriesOf(tool.starts, tool) },
					{ heading: t('steps.does'), entries: entriesOf(tool.steps, tool) }
				]
			: typing
				? [
						{ heading: t('steps.tools'), tools: lists.outside },
						{
							heading: t('steps.own'),
							entries: entriesOf(
								session.nodeTypes.filter((n) => !triggersOnly || n.kind === 'trigger')
							)
						}
					]
				: [
						{ heading: t('steps.own'), tools: lists.own },
						{ heading: t('steps.tools'), tools: lists.outside }
					];
		return list.filter((g) => (g.tools ?? g.entries ?? []).length);
	});
	const grid = $derived(!tool && !typing);

	// Each view opens with its first entry chosen, so Enter always works.
	function first(gs: Group[]) {
		const g = gs[0];
		return g?.tools?.[0]?.id ?? g?.entries?.[0]?.key ?? '';
	}
	function focusSearch() {
		setTimeout(
			() =>
				(document.querySelector('[data-slot=command-input]') as HTMLInputElement | null)?.focus(),
			60
		);
	}
	function enter(x: Tool) {
		toolId = x.id;
		query = '';
		selected = first(groups);
		focusSearch();
	}
	function back() {
		const from = toolId;
		toolId = '';
		query = '';
		selected = from;
		focusSearch();
	}
	$effect(() => {
		if (open) {
			selected = untrack(() => first(groups));
			focusSearch();
		} else {
			query = '';
			toolId = '';
			selected = '';
		}
	});

	// Word-prefix search, best match first: the name, then the type and the
	// tool, then the description. ("go" finds Go, not every word holding g, o.)
	function filter(_: string, search: string, keywords?: string[]): number {
		const q = search.trim().toLowerCase();
		if (!q) return 1;
		const [title = '', key = '', product = '', description = ''] = (keywords ?? []).map((k) =>
			k.toLowerCase()
		);
		const words = (x: string) => x.split(/[^\p{L}\p{N}]+/u);
		if (title.startsWith(q)) return 1;
		if (words(title).some((w) => w.startsWith(q))) return 0.8;
		if (words(key + ' ' + product).some((w) => w.startsWith(q))) return 0.6;
		if (q.length >= 3 && description.includes(q)) return 0.3;
		return 0;
	}

	const markOf = (x: Tool) =>
		[...x.steps, ...x.starts].find((n) => brandFor(n)) ?? x.steps[0] ?? x.starts[0];
</script>

{#snippet mark(n: NodeType | undefined, preset?: Preset, own = '')}
	{@const hex = own ? undefined : n?.product ? brandFor(n, preset)?.hex : undefined}
	{@const Icon = iconFor(ownIcons[own])}
	<span
		class="grid size-8 shrink-0 place-items-center rounded-[var(--radius)] border bg-card {hex
			? 'logo-colour'
			: ''}"
		style:--logo={hex ? '#' + hex : undefined}
		style:color={hex ? undefined : own ? (ownColours[own] ?? 'var(--layer-flow)') : stepColor(n)}
	>
		{#if own}
			<Icon class="size-4" style="color: inherit" />
		{:else}
			<StepIcon type={n} node={preset} class="size-[18px]" style="color: inherit" />
		{/if}
	</span>
{/snippet}

<Command.Dialog
	bind:open
	bind:value={selected}
	title={t('Add node')}
	description={t('steps.search')}
	class="sm:max-w-2xl"
	columns={grid ? (mobile.current ? 2 : 3) : undefined}
	{filter}
>
	{#if tool}
		<div class="flex items-center gap-2 px-2 pt-2 pb-1">
			<Button variant="ghost" size="icon-sm" aria-label={t('steps.back')} onclick={back}>
				<ArrowLeft />
			</Button>
			{@render mark(markOf(tool), undefined, tool.outside ? '' : tool.id)}
			<h3 class="truncate font-medium">{nameOf(tool)}</h3>
		</div>
	{/if}
	<Command.Input
		placeholder={tool ? t('steps.searchIn', { name: nameOf(tool) }) : t('steps.search')}
		bind:value={query}
		onkeydown={(e) => {
			if (e.key === 'Backspace' && !query && tool) {
				e.preventDefault();
				back();
			}
		}}
	/>
	<Command.List class="h-[min(480px,62dvh)] max-h-none">
		<Command.Empty>{t('steps.none')}</Command.Empty>
		{#each groups as g (g.heading)}
			<Command.Group
				heading={g.heading}
				class={grid
					? '[&_[data-command-group-items]]:grid [&_[data-command-group-items]]:grid-cols-2 [&_[data-command-group-items]]:gap-1 sm:[&_[data-command-group-items]]:grid-cols-3'
					: ''}
			>
				{#each g.tools ?? [] as x (x.id)}
					<Command.Item
						value={x.id}
						keywords={[nameOf(x)]}
						onSelect={() => enter(x)}
						class="gap-2.5 py-2 [&>svg:last-child]:hidden"
					>
						{@render mark(markOf(x), undefined, x.outside ? '' : x.id)}
						<span class="min-w-0 flex-1 text-sm leading-tight font-medium">{nameOf(x)}</span>
					</Command.Item>
				{/each}
				{#each g.entries ?? [] as e (e.key)}
					{@const n = e.n}
					<Command.Item
						value={e.key}
						keywords={[e.title, e.key, n.product ?? '', e.description]}
						onSelect={() => {
							open = false;
							onpick(n.type, e.preset);
						}}
						class="gap-3 py-2"
					>
						{@render mark(n, e.preset)}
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

<style>
	/* A product's own colour, with its lightness kept where it reads on the
	   theme's background: some logos are black, others almost white. */
	.logo-colour {
		color: var(--foreground);
		color: oklch(from var(--logo) clamp(0.35, l, 0.6) c h);
	}
	:global(.dark) .logo-colour {
		color: oklch(from var(--logo) clamp(0.68, l, 0.88) c h);
	}
</style>
