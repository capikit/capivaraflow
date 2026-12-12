<script lang="ts">
	import { Handle, Position } from '@xyflow/svelte';
	import { Check, X, Pin, Plus, Play, Ban, Loader } from '@lucide/svelte';
	import { iconFor, catColor, outputsOf, portLabel, subtitle } from '#lib/node-meta.js';
	import { nodeType } from '#lib/session.svelte.js';
	import { editorUI } from './context';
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
	const height = $derived(Math.max(64, outs.length * 26 + 14));
</script>

<div
	class="group/node relative flex w-[230px] items-center gap-3 border bg-card pr-3 pl-2.5 shadow-[0_1px_2px_oklch(0_0_0/6%)] transition-[border-color,box-shadow]
		{isTrigger ? 'rounded-l-[32px] rounded-r-xl pl-3' : 'rounded-xl'}
		{selected ? 'border-foreground/60 ring-2 ring-foreground/10' : 'border-border hover:border-foreground/25'}
		{status === 'error' ? 'border-destructive!' : ''}
		{status === 'running' ? 'border-agent!' : ''}
		{n.disabled ? 'opacity-50' : ''}
		{touched ? 'agent-touch' : ''}"
	style="height:{height}px"
	ondblclick={() => (ed.openNode = id)}
	role="button"
	tabindex="-1"
>
	<div
		class="grid size-10 shrink-0 place-items-center rounded-[10px]"
		style="background: color-mix(in oklch, {color} 15%, var(--card)); color: {color}"
	>
		<Icon class="size-5" strokeWidth={1.9} />
	</div>
	<div class="min-w-0 flex-1">
		<div class="truncate text-[13px] leading-tight font-medium {n.disabled ? 'line-through' : ''}">{n.name}</div>
		<div class="mt-0.5 truncate text-[11px] text-muted-foreground">{subtitle(nt, n)}</div>
	</div>

	<!-- status corner -->
	<div class="pointer-events-none absolute -top-2 -right-2 flex items-center gap-1">
		{#if n.pinnedData?.length}
			<span class="grid size-5 place-items-center rounded-full border bg-card text-agent" title={t('Pinned')}><Pin class="size-3" /></span>
		{/if}
		{#if n.disabled}
			<span class="grid size-5 place-items-center rounded-full border bg-card text-muted-foreground"><Ban class="size-3" /></span>
		{/if}
		{#if status === 'running'}
			<span class="grid size-5 place-items-center rounded-full bg-agent text-white"><Loader class="size-3 animate-spin" /></span>
		{:else if status === 'success'}
			<span class="flex h-5 items-center gap-0.5 rounded-full bg-success px-1.5 text-[10px] font-semibold text-white tabular-nums">
				<Check class="size-3" strokeWidth={3} />{items ?? ''}
			</span>
		{:else if status === 'error'}
			<span class="grid size-5 place-items-center rounded-full bg-destructive text-white"><X class="size-3" strokeWidth={3} /></span>
		{/if}
	</div>

	{#if isTrigger}
		<button
			class="nodrag absolute top-1/2 -left-9 grid size-7 -translate-y-1/2 place-items-center rounded-full border bg-card text-muted-foreground opacity-0 shadow-sm transition-opacity group-hover/node:opacity-100 hover:text-foreground focus-visible:opacity-100"
			title={t('Execute from here')}
			onclick={(e) => { e.stopPropagation(); ed.run(id); }}
		>
			<Play class="size-3.5" />
		</button>
	{/if}

	{#if hasInput}
		{#each inputs as port, i}
			<Handle
				type="target"
				position={Position.Left}
				id={port}
				style="top:{((i + 1) / (inputs.length + 1)) * 100}%"
				class="size-3! rounded-full! border-2! border-muted-foreground/60! bg-card!"
			/>
			{#if inputs.length > 1}
				<span class="pointer-events-none absolute -left-1 -translate-x-full text-[10px] text-muted-foreground" style="top:calc({((i + 1) / (inputs.length + 1)) * 100}% - 7px)">{port.replace('input', '')}</span>
			{/if}
		{/each}
	{/if}

	{#each outs as port, i}
		{@const top = ((i + 1) / (outs.length + 1)) * 100}
		<Handle
			type="source"
			position={Position.Right}
			id={port}
			style="top:{top}%"
			class="size-3! rounded-full! border-2! border-muted-foreground/60! bg-card! hover:border-agent!"
		/>
		{@const label = portLabel(nt, n, port)}
		{#if label}
			<span
				class="pointer-events-none absolute left-full ml-2 max-w-24 truncate text-[10px] font-medium {port === 'true' ? 'text-success' : port === 'false' ? 'text-destructive' : 'text-muted-foreground'}"
				style="top:calc({top}% - 7px)">{label}</span
			>
		{/if}
		{#if !connected.has(port) && !label}
			<button
				class="nodrag absolute left-full ml-5 grid size-6 -translate-y-1/2 place-items-center rounded-md border border-dashed border-muted-foreground/50 bg-card text-muted-foreground opacity-0 transition-opacity group-hover/node:opacity-100 hover:border-agent hover:text-agent focus-visible:opacity-100 {selected ? 'opacity-100' : ''}"
				style="top:{top}%"
				title={t('Add node')}
				onclick={(e) => {
					e.stopPropagation();
					ui.openPalette({ connectFrom: { source: id, port }, position: { x: n.position.x + 300, y: n.position.y } });
				}}
			>
				<Plus class="size-3.5" />
			</button>
		{/if}
	{/each}
</div>
