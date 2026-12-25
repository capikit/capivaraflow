<script lang="ts">
	import { Plus, Zap, CornerDownRight, Hourglass, Loader } from '@lucide/svelte';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import { stepColor, outputsOf, portLabel, summary } from '#lib/node-meta.js';
	import { nodeType } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { editorUI } from './context';
	import type { GraphNode } from '#lib/types.js';

	// The workflow as a list of steps in the order they run: how phones show a
	// workflow (a canvas shrunk to a phone's width is unreadable). Each step
	// says what it does and where its data goes next; tapping opens it.
	let { editable = false }: { editable?: boolean } = $props();
	const ui = editorUI();
	const ed = ui.ed;

	// Running order: steps without inputs first, then each step after all the
	// steps that feed it; ties follow the canvas, left to right, top to bottom.
	const ordered = $derived.by(() => {
		const nodes = ed.graph.nodes;
		const indeg = new Map(nodes.map((n) => [n.id, 0]));
		for (const e of ed.graph.edges) indeg.set(e.target, (indeg.get(e.target) ?? 0) + 1);
		const pos = (n: GraphNode) => n.position.x * 10000 + n.position.y;
		const ready = nodes.filter((n) => !indeg.get(n.id)).sort((a, b) => pos(a) - pos(b));
		const byId = new Map(nodes.map((n) => [n.id, n]));
		const out: GraphNode[] = [];
		while (ready.length) {
			const n = ready.shift()!;
			out.push(n);
			const next = ed.graph.edges.filter((e) => e.source === n.id).map((e) => e.target);
			for (const id of next) {
				indeg.set(id, (indeg.get(id) ?? 1) - 1);
				if (indeg.get(id) === 0 && byId.has(id)) {
					ready.push(byId.get(id)!);
					ready.sort((a, b) => pos(a) - pos(b));
				}
			}
		}
		for (const n of nodes) if (!out.includes(n)) out.push(n);
		return out;
	});
	const nameOf = (id: string) => ed.graph.nodes.find((n) => n.id === id)?.name ?? id;
</script>

<div class="h-full overflow-y-auto bg-canvas px-3 pt-3 pb-24">
	<ol class="mx-auto grid max-w-xl grid-cols-[minmax(0,1fr)] gap-2">
		{#each ordered as n, i (n.id)}
			{@const nt = nodeType(n.type)}
			{@const color = stepColor(nt)}
			{@const run = ed.statusOf(n.id)}
			{@const outs = outputsOf(nt, n)}
			<li class="min-w-0">
				{#if nt?.kind === 'trigger'}
					<div class="mb-1 flex items-center gap-1 text-[12px] font-medium" style:color={color}><Zap class="size-3" />{t('Starts the flow')}</div>
				{/if}
				<button
					class={cn(
						'relative w-full overflow-hidden rounded-[var(--radius)] border bg-card text-left shadow-[var(--node-shadow)] active:bg-accent',
						run === 'error' && 'border-destructive',
						run === 'waiting' && 'border-warning',
						n.disabled && 'opacity-55'
					)}
					onclick={() => (ed.openNode = n.id)}
				>
					<span class="absolute inset-x-0 top-0 h-[3px]" style:background={color}></span>
					<span class="flex items-center gap-2 px-3 pt-3">
						<span class="w-5 text-[12px] text-muted-foreground tabular-nums">{i + 1}</span>
						<StepIcon type={nt} node={n} class="size-4 shrink-0" style="color: {color}" />
						<span class="min-w-0 flex-1 truncate text-[12.5px] font-medium text-muted-foreground">{nt?.displayName ?? n.type}</span>
						{#if run === 'success'}<span class="size-2.5 rounded-full bg-success"></span>{:else if run === 'error'}<span class="size-2.5 rounded-full bg-destructive"></span>{:else if run === 'running'}<Loader class="size-3.5 animate-spin text-agent" aria-label={t('status.running')} />{/if}
					</span>
					<span class="block px-3 pt-1 pl-10 text-[16px] leading-snug font-semibold">{n.name}</span>
					<span class="block px-3 pt-0.5 pb-3 pl-10">
						{#each summary(nt, n, t).filter(Boolean) as line}
							<span class="block truncate text-[13.5px] text-muted-foreground">{line}</span>
						{/each}
					</span>
					{#if run === 'waiting'}
						<span class="flex items-center gap-1.5 border-t bg-warning/10 px-3 py-2 pl-10 text-[13px]">
							<Hourglass class="size-3.5 shrink-0 text-warning" />
							<span>{t('status.waiting')}</span>
							<span class="ml-auto font-medium">{t('Answer')}</span>
						</span>
					{/if}
					{#each outs as port}
						{@const targets = ed.graph.edges.filter((e) => e.source === n.id && (e.sourcePort || 'main') === port)}
						{@const label = portLabel(nt, n, port)}
						{#if targets.length && (label || targets.some((e) => ordered.indexOf(ed.graph.nodes.find((x) => x.id === e.target)!) !== i + 1))}
							<span class="flex items-center gap-1.5 border-t px-3 py-1.5 pl-10 text-[13px] text-muted-foreground">
								<CornerDownRight class="size-3.5 shrink-0" />
								{#if label}<span class="font-medium text-foreground">{label}</span>→{/if}
								<span class="truncate">{targets.map((e) => nameOf(e.target)).join(', ')}</span>
							</span>
						{/if}
					{/each}
				</button>
			</li>
		{/each}
	</ol>
	{#if editable}
		<div class="mx-auto mt-3 max-w-xl">
			<button
				class="flex w-full items-center justify-center gap-2 rounded-[var(--radius)] border border-dashed py-3 text-[14px] text-muted-foreground active:bg-accent"
				onclick={() => {
					const last = ordered.at(-1);
					const lastOut = last ? outputsOf(nodeType(last.type), last)[0] : undefined;
					ui.openPalette(last && lastOut ? { connectFrom: { source: last.id, port: lastOut }, position: { x: last.position.x + 380, y: last.position.y } } : {});
				}}
			>
				<Plus class="size-4" />{t('Add step')}
			</button>
		</div>
	{/if}
</div>
