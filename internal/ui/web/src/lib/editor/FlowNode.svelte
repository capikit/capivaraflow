<script lang="ts">
	import { Handle, Position } from '@xyflow/svelte';
	import { Check, X, Pin, Plus, Play, Ban, Loader, Zap } from '@lucide/svelte';
	import { iconFor, catColor, outputsOf, portLabel, subtitle } from '#lib/node-meta.js';
	import { nodeType } from '#lib/session.svelte.js';
	import { cn } from '#lib/utils.js';
	import { editorUI } from './context';
	import { LAYOUT } from './editor.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { GraphNode, ExecStatus } from '#lib/types.js';

	let { id, data, selected }: { id: string; data: { node: GraphNode }; selected?: boolean } = $props();
	const ui = editorUI();
	const ed = ui.ed;

	const n = $derived(data.node);
	const nt = $derived(nodeType(n.type));
	const Icon = $derived(iconFor(nt?.icon));
	const color = $derived(catColor(nt?.category));
	const outs = $derived(outputsOf(nt, n));
	const isTrigger = $derived(nt?.kind === 'trigger');
	const hasInput = $derived((nt?.inputs?.length ?? 1) > 0 && !isTrigger);
	const inputs = $derived(nt?.inputs?.length ? nt.inputs : ['main']);

	const live = $derived(ed.live[id]);
	const run = $derived(ed.runs[id]);
	const status = $derived<ExecStatus | undefined>(live?.status ?? (ed.running ? undefined : run?.status));
	const items = $derived(
		live?.items ?? (run?.output ? Object.values(run.output).reduce((a, l) => a + (l?.length ?? 0), 0) : undefined)
	);
	const touched = $derived(!!ed.touched[id]);
	const connected = $derived(new Set(ed.graph.edges.filter((e) => e.source === id).map((e) => e.sourcePort || 'main')));
	const pct = (i: number, total: number) => ((i + 1) / (total + 1)) * 100;
</script>

<!-- Steps read left to right: inputs enter at the left edge, outputs leave at
     the right edge. The category shows as a thin bar on the left edge. -->
<div class="group/node relative w-[260px]">
	{#if isTrigger}
		<div class="absolute -top-7 left-0 flex items-center gap-1">
			<span class="flex h-6 items-center gap-1 rounded-full px-2 text-[11px] font-medium" style:background="color-mix(in oklch, {color} 14%, var(--card))" style:color={color}>
				<Zap class="size-3" />{t('Starts the flow')}
			</span>
			<button
				class="nodrag grid size-6 place-items-center rounded-full bg-card text-muted-foreground opacity-0 ring-1 ring-border transition-opacity group-hover/node:opacity-100 hover:text-foreground focus-visible:opacity-100"
				title={t('Execute from here')}
				aria-label={t('Execute from here')}
				onclick={(e) => { e.stopPropagation(); ed.run(id); }}
			>
				<Play class="size-3" />
			</button>
		</div>
	{/if}

	<div
		class={cn(
			'relative flex min-h-[68px] items-center gap-3 overflow-hidden rounded-[calc(var(--radius)+2px)] border bg-card py-3 pr-3 pl-4 transition-[border-color,box-shadow]',
			selected ? 'border-primary ring-4 ring-primary/12' : 'border-border hover:border-foreground/20',
			status === 'error' && 'border-destructive',
			status === 'running' && 'border-agent',
			n.disabled && 'opacity-55',
			touched && 'agent-touch'
		)}
		style:box-shadow={selected ? undefined : 'var(--node-shadow)'}
		style:min-height="{Math.max(68, Math.max(outs.length, inputs.length) * 30 + 8)}px"
		ondblclick={() => (ed.openNode = id)}
		role="button"
		tabindex="-1"
	>
		<span class="absolute inset-y-0 left-0 w-[3px]" style:background={color}></span>
		<span class="grid size-9 shrink-0 place-items-center rounded-lg" style:background="color-mix(in oklch, {color} 13%, var(--card))" style:color={color}>
			<Icon class="size-[18px]" strokeWidth={1.9} />
		</span>
		<span class="min-w-0 flex-1">
			<span class={cn('block truncate text-[13.5px] leading-snug font-medium', n.disabled && 'line-through')}>{n.name}</span>
			<span class="mt-0.5 block truncate text-[11.5px] text-muted-foreground">{subtitle(nt, n)}</span>
		</span>
		<span class="flex shrink-0 flex-col items-end gap-1">
			{#if status === 'running'}
				<Loader class="size-4 animate-spin text-agent" />
			{:else if status === 'success'}
				<span class="flex items-center gap-0.5 text-[11px] font-medium text-success tabular-nums" title={t('Items')}>
					<Check class="size-3.5" strokeWidth={2.5} />{items ?? ''}
				</span>
			{:else if status === 'error'}
				<span class="grid size-5 place-items-center rounded-full bg-destructive/12 text-destructive"><X class="size-3.5" strokeWidth={2.5} /></span>
			{/if}
			{#if n.pinnedData?.length}<Pin class="size-3.5 text-agent" aria-label={t('Pinned')} />{/if}
			{#if n.disabled}<Ban class="size-3.5 text-muted-foreground" aria-label={t('Disabled')} />{/if}
		</span>
	</div>

	{#if hasInput}
		{#each inputs as port, i}
			<Handle type="target" position={Position.Left} id={port} style="top:{pct(i, inputs.length)}%" class="flow-handle" />
			{#if inputs.length > 1}
				<span class="pointer-events-none absolute right-[calc(100%+9px)] -translate-y-full text-[10px] text-muted-foreground" style="top:{pct(i, inputs.length)}%">{port.replace('input', '')}</span>
			{/if}
		{/each}
	{/if}

	{#each outs as port, i}
		{@const top = pct(i, outs.length)}
		{@const label = portLabel(nt, n, port)}
		<Handle type="source" position={Position.Right} id={port} style="top:{top}%" class="flow-handle" />
		{#if label || !connected.has(port)}
			<!-- Beside the output: its name (sitting on the line) and, while free, a "+" to add the next step. -->
			<div class="absolute left-[calc(100%+8px)] flex -translate-y-1/2 items-center gap-1.5" style="top:{top}%">
				{#if label}
					<span
						class={cn(
							'pointer-events-none max-w-24 truncate rounded-full bg-card px-1.5 text-[10.5px] font-medium ring-1 ring-border',
							port === 'true' ? 'text-success' : port === 'false' ? 'text-destructive' : 'text-muted-foreground'
						)}>{label}</span
					>
				{/if}
				{#if !connected.has(port)}
					<button
						class={cn(
							'nodrag grid size-6 place-items-center rounded-full bg-card text-muted-foreground opacity-0 ring-1 ring-border transition-opacity group-hover/node:opacity-100 hover:text-agent hover:ring-agent focus-visible:opacity-100',
							selected && 'opacity-100'
						)}
						title={t('Add node')}
						aria-label={t('Add node')}
						onclick={(e) => {
							e.stopPropagation();
							ui.openPalette({ connectFrom: { source: id, port }, position: { x: n.position.x + LAYOUT.column, y: n.position.y + (i - (outs.length - 1) / 2) * LAYOUT.row } });
						}}
					>
						<Plus class="size-3.5" />
					</button>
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
