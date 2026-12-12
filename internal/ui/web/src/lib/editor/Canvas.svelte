<script lang="ts">
	import {
		SvelteFlow, Background, BackgroundVariant, Controls, MiniMap, useSvelteFlow,
		type Node, type Edge, type Connection
	} from '@xyflow/svelte';
	import { untrack } from 'svelte';
	import FlowNode from './FlowNode.svelte';
	import { editorUI } from './context';
	import { nodeType } from '#lib/session.svelte.js';
	import { catColor } from '#lib/node-meta.js';
	import { can } from '#lib/session.svelte.js';

	const ui = editorUI();
	const ed = ui.ed;
	const flow = useSvelteFlow();
	const nodeTypes = { llm: FlowNode };
	const editable = can('edit');

	let nodes = $state.raw<Node[]>([]);
	let edges = $state.raw<Edge[]>([]);

	// Rebuild flow elements when the graph changes from outside the canvas
	// (server responses, the assistant, other users). Selection is kept.
	$effect(() => {
		ed.graphVersion;
		const sel = untrack(() => {
			const s = new Set(nodes.filter((n) => n.selected).map((n) => n.id));
			if (ed.selected) s.add(ed.selected);
			return s;
		});
		nodes = ed.graph.nodes.map((n) => ({
			id: n.id, type: 'llm', position: { ...n.position }, data: { node: n }, selected: sel.has(n.id)
		}));
	});

	$effect(() => {
		ed.graphVersion;
		const running = ed.running;
		const live = ed.live;
		const agentEdges = ed.agentEdges;
		const runs = ed.runs;
		edges = ed.graph.edges.map((e) => {
			const active = running && live[e.source]?.status === 'success' && live[e.target]?.status === 'running';
			const ok = !running && runs[e.source]?.status === 'success' && runs[e.target];
			return {
				id: e.id, source: e.source, target: e.target,
				sourceHandle: e.sourcePort || 'main', targetHandle: e.targetPort || 'main',
				type: 'smoothstep',
				pathOptions: { borderRadius: 14, offset: 18 },
				class: [active ? 'running' : '', agentEdges[e.id] ? 'agent-new' : ''].join(' '),
				style: ok ? 'stroke: color-mix(in oklch, var(--success) 70%, transparent)' : undefined,
				data: { e }
			};
		});
	});

	// Fit the view the first time the assistant creates nodes on an empty canvas.
	let lastCount = 0;
	let initialized = false;
	setTimeout(() => (initialized = true), 500);
	$effect(() => {
		const c = ed.graph.nodes.length;
		if (lastCount === 0 && c > 0 && initialized) setTimeout(() => flow.fitView({ padding: 0.3, maxZoom: 1.1, duration: 300 }), 200);
		lastCount = c;
	});

	function onconnect(c: Connection) {
		ed.connect(c.source, c.sourceHandle ?? 'main', c.target, c.targetHandle ?? 'main');
	}

	function ondelete({ nodes: ns, edges: es }: { nodes: Node[]; edges: Edge[] }) {
		const ids = ns.map((n) => n.id);
		if (ids.length) ed.removeNodes(ids);
		const loose = es.filter((e) => !ids.includes(e.source) && !ids.includes(e.target));
		ed.disconnect(loose.map((e) => ({ source: e.source, sourcePort: e.sourceHandle ?? 'main', target: e.target, targetPort: e.targetHandle ?? 'main' })));
	}

	function onnodedragstop({ nodes: moved }: { nodes: Node[] }) {
		for (const n of moved) ed.move(n.id, n.position);
	}

	function onselectionchange({ nodes: sel }: { nodes: Node[] }) {
		ed.selected = sel.length === 1 ? sel[0].id : null;
	}

	function onnodeclick({ node }: { node: Node }) {
		ed.openNode = node.id;
	}

	function onpaneclick() {
		ed.openNode = null;
	}

	function onpanecontextmenu({ event }: { event: MouseEvent }) {
		if (!editable) return;
		event.preventDefault();
		ui.openPalette({ position: flow.screenToFlowPosition({ x: event.clientX, y: event.clientY }) });
	}

	export function center() {
		flow.fitView({ padding: 0.3, maxZoom: 1.1, duration: 250 });
	}
</script>

<SvelteFlow
	bind:nodes
	bind:edges
	{nodeTypes}
	fitView
	fitViewOptions={{ padding: 0.35, maxZoom: 1 }}
	minZoom={0.2}
	maxZoom={2}
	snapGrid={[20, 20]}
	nodesDraggable={editable}
	nodesConnectable={editable}
	elementsSelectable
	deleteKey={editable ? ['Delete', 'Backspace'] : null}
	defaultEdgeOptions={{ interactionWidth: 18 }}
	proOptions={{ hideAttribution: true }}
	{onconnect}
	{ondelete}
	{onnodedragstop}
	{onselectionchange}
	{onpanecontextmenu}
	{onnodeclick}
	{onpaneclick}
>
	<Background variant={BackgroundVariant.Lines} gap={28} lineWidth={1} patternColor="var(--canvas-line)" />
	<Controls position="bottom-right" orientation="horizontal" showLock={false} />
	{#if nodes.length > 6}
		<MiniMap position="top-right" pannable zoomable nodeColor={(n) => catColor(nodeType((n.data as any).node.type)?.category)} nodeBorderRadius={6} />
	{/if}
</SvelteFlow>
