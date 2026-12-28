<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { Handle, Position } from '@xyflow/svelte';
	import { Check, X, Pin, Plus, Play, Ban, Loader, Zap, Hourglass, TriangleAlert } from '@lucide/svelte';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import { stepColor, outputsOf, portLabel, summary } from '#lib/node-meta.js';
	import { nodeType } from '#lib/session.svelte.js';
	import { cn } from '#lib/utils.js';
	import { editorUI } from './context';
	import { LAYOUT } from './editor.svelte.js';
	import { nobodyAsked } from './order';
	import { t } from '#lib/i18n/index.svelte.js';
	import { dict } from '#lib/i18n/dict.js';
	import type { GraphNode, ExecStatus } from '#lib/types.js';

	let { id, data, selected }: { id: string; data: { node: GraphNode }; selected?: boolean } =
		$props();
	const ui = editorUI();
	const ed = ui.ed;

	const n = $derived(data.node);
	const nt = $derived(nodeType(n.type));
	const color = $derived(stepColor(nt));
	const outs = $derived(outputsOf(nt, n));
	const isTrigger = $derived(nt?.kind === 'trigger');
	const hasInput = $derived((nt?.inputs?.length ?? 1) > 0 && !isTrigger);
	const inputs = $derived(nt?.inputs?.length ? nt.inputs : ['main']);

	const live = $derived(ed.live[id]);
	const run = $derived(ed.runs[id]);
	const status = $derived<ExecStatus | undefined>(ed.statusOf(id));
	const items = $derived(
		live?.items ??
			(run?.output
				? Object.values(run.output).reduce((a, l) => a + (l?.length ?? 0), 0)
				: undefined)
	);
	const touched = $derived(!!ed.touched[id]);
	const connected = $derived(
		new Set(ed.graph.edges.filter((e) => e.source === id).map((e) => e.sourcePort || 'main'))
	);
	const lines = $derived(summary(nt, n, t));
	const unasked = $derived(!n.disabled && nobodyAsked(ed.graph, n));
	const pct = (i: number, total: number) => ((i + 1) / (total + 1)) * 100;
	// Port names with a translation (port.onlyA…) read as words on the canvas.
	const portText = (p: string) => (dict['port.' + p] ? t('port.' + p) : p);
</script>

<!-- Steps read left to right: inputs enter at the left edge, outputs leave at
     the right edge. A step is a module on the rail: its type on a small plate
     in the layer's wire colour, its name, and what it does in plain words. -->
<div class="group/node relative w-[280px]">
	{#if isTrigger}
		<div class="absolute -top-8 left-0 flex items-center gap-1">
			<span
				class="flex h-6 items-center gap-1 rounded-[4px] px-2 text-[12px] font-medium"
				style:background="color-mix(in oklch, {color} 16%, var(--card))"
				style:color
			>
				<Zap class="size-3" />{t('Starts the flow')}
			</span>
			<Tip text={t('Execute from here')}>
				{#snippet trigger(tip)}<button
						class="nodrag grid size-6 place-items-center rounded-[4px] bg-card text-muted-foreground opacity-0 ring-1 ring-border transition-opacity group-hover/node:opacity-100 hover:text-foreground focus-visible:opacity-100"
						{...tip}
						aria-label={t('Execute from here')}
						onclick={(e) => {
							e.stopPropagation();
							ui.test({ from: id });
						}}
					>
						<Play class="size-3" />
					</button>{/snippet}
			</Tip>
		</div>
	{/if}

	<div
		class={cn(
			'relative overflow-hidden rounded-[var(--radius)] border bg-card transition-[border-color,box-shadow]',
			selected
				? 'border-foreground/70 ring-4 ring-foreground/8'
				: 'border-border hover:border-foreground/30',
			status === 'error' && 'border-destructive',
			status === 'running' && 'border-agent',
			status === 'waiting' && 'border-warning',
			n.disabled && 'opacity-55',
			touched && 'agent-touch'
		)}
		style:box-shadow={selected ? undefined : 'var(--node-shadow)'}
		style:min-height="{Math.max(96, Math.max(outs.length, inputs.length) * 30 + 8)}px"
		ondblclick={() => (ed.openNode = id)}
		role="button"
		tabindex="-1"
	>
		<!-- the wire: the layer's colour along the top edge -->
		<span class="absolute inset-x-0 top-0 h-[3px]" style:background={color}></span>
		<div class="flex items-center gap-2 px-3 pt-2.5">
			<StepIcon type={nt} node={n} class="size-[15px] shrink-0" style="color: {color}" strokeWidth={2.1} />
			<span class="min-w-0 flex-1 truncate text-[12px] font-medium text-muted-foreground">
				{nt?.displayName ?? n.type}
			</span>
			{#if n.pinnedData?.length}<Pin class="size-3.5 text-agent" aria-label={t('Pinned')} />{/if}
			{#if n.disabled}<Ban class="size-3.5 text-muted-foreground" aria-label={t('Disabled')} />{/if}
			<!-- the indicator lamp: last run of this step -->
			{#if status === 'running'}
				<Loader class="size-3.5 animate-spin text-agent" aria-label={t('status.running')} />
			{:else if status === 'success'}
				<Tip text={t('status.success')}>
					{#snippet trigger(tip)}<span
							class="size-2.5 rounded-full bg-success shadow-[0_0_0_3px_color-mix(in_oklch,var(--success)_22%,transparent)]"
							{...tip}
						></span>{/snippet}
				</Tip>
			{:else if status === 'error'}
				<Tip text={t('status.error')}>
					{#snippet trigger(tip)}<span
							class="size-2.5 rounded-full bg-destructive shadow-[0_0_0_3px_color-mix(in_oklch,var(--destructive)_22%,transparent)]"
							{...tip}
						></span>{/snippet}
				</Tip>
			{:else if status === 'waiting'}
				<Tip text={t('status.waiting')}>
					{#snippet trigger(tip)}<span
							class="size-2.5 rounded-full bg-warning shadow-[0_0_0_3px_color-mix(in_oklch,var(--warning)_22%,transparent)]"
							{...tip}
						></span>{/snippet}
				</Tip>
			{:else}
				<span class="size-2.5 rounded-full border border-muted-foreground/40"></span>
			{/if}
		</div>
		<div
			class={cn('px-3 pt-1 text-[15px] leading-snug font-semibold', n.disabled && 'line-through')}
		>
			<span class="line-clamp-2">{n.name}</span>
		</div>
		<div class="px-3 pt-1 pb-2.5">
			{#each lines.filter(Boolean) as line}
				<span class="block truncate text-[12.5px] leading-[1.45] text-muted-foreground">
					{line}
				</span>
			{/each}
			{#if unasked}
				<span class="flex items-center gap-1.5 text-[12.5px] leading-[1.45]">
					<TriangleAlert class="size-3.5 shrink-0 text-warning" />{t('wait.unasked')}
				</span>
			{/if}
		</div>
		{#if status === 'success' || status === 'error' || status === 'waiting'}
			<div
				class="flex items-center gap-2 border-t bg-background/50 px-3 py-1.5 text-[12px] text-muted-foreground tabular-nums"
			>
				{#if status === 'success'}
					<Check class="size-3.5 text-success" strokeWidth={2.5} />{t(items === 1 ? 'summary.item' : 'summary.items', {
						n: items ?? 0
					})}
				{:else if status === 'waiting'}
					<Hourglass class="size-3.5 text-warning" strokeWidth={2.5} />
					<span>{t('status.waiting')}</span>
					<button
						class="nodrag -my-1 ml-auto rounded px-1.5 py-1 font-medium text-foreground underline-offset-2 hover:underline"
						onclick={(e) => {
							e.stopPropagation();
							ed.openNode = id;
						}}>{t('Answer')}</button
					>
				{:else}
					<X class="size-3.5 text-destructive" strokeWidth={2.5} />{t('status.error')}
				{/if}
			</div>
		{/if}
	</div>

	{#if hasInput}
		{#each inputs as port, i}
			<Handle
				type="target"
				position={Position.Left}
				id={port}
				style="top:{pct(i, inputs.length)}%"
				class="flow-handle"
			/>
			{#if inputs.length > 1}
				<span
					class="pointer-events-none absolute right-[calc(100%+9px)] -translate-y-full text-[10px] text-muted-foreground"
					style="top:{pct(i, inputs.length)}%"
				>
					{portText(port.replace('input', ''))}
				</span>
			{/if}
		{/each}
	{/if}

	{#each outs as port, i}
		{@const top = pct(i, outs.length)}
		{@const label = portLabel(nt, n, port)}
		<Handle
			type="source"
			position={Position.Right}
			id={port}
			style="top:{top}%"
			class="flow-handle"
		/>
		{#if label || !connected.has(port)}
			<!-- Beside the output: its name (sitting on the line) and, while free, a "+" to add the next step. -->
			<div
				class="absolute left-[calc(100%+8px)] flex -translate-y-1/2 items-center gap-1.5"
				style="top:{top}%"
			>
				{#if label}
					<span
						class={cn(
							'pointer-events-none max-w-24 truncate rounded-[4px] bg-card px-1.5 text-[11.5px] font-medium ring-1 ring-border',
							port === 'true'
								? 'text-success'
								: port === 'false'
									? 'text-destructive'
									: 'text-muted-foreground'
						)}
					>
						{label}
					</span>
				{/if}
				{#if !connected.has(port)}
					<Tip text={t('Add node')}>
						{#snippet trigger(tip)}<button
								class={cn(
									'nodrag grid size-6 place-items-center rounded-[4px] bg-card text-muted-foreground opacity-0 ring-1 ring-border transition-opacity group-hover/node:opacity-100 hover:text-foreground hover:ring-foreground/40 focus-visible:opacity-100',
									selected && 'opacity-100'
								)}
								{...tip}
								aria-label={t('Add node')}
								onclick={(e) => {
									e.stopPropagation();
									ui.openPalette({
										connectFrom: { source: id, port },
										position: {
											x: n.position.x + LAYOUT.column,
											y: n.position.y + (i - (outs.length - 1) / 2) * LAYOUT.row
										}
									});
								}}
							>
								<Plus class="size-3.5" />
							</button>{/snippet}
					</Tip>
				{/if}
			</div>
		{/if}
	{/each}
</div>

<style>
	:global(.flow-handle) {
		width: 10px !important;
		height: 10px !important;
		border-radius: 999px !important;
		border: 2px solid color-mix(in oklch, var(--muted-foreground) 55%, transparent) !important;
		background: var(--card) !important;
	}
	:global(.flow-handle:hover),
	:global(.flow-handle.connectingfrom) {
		border-color: var(--agent) !important;
	}
</style>
