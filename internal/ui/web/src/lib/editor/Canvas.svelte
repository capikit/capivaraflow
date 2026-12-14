<script lang="ts">
	import {
		SvelteFlow, Background, BackgroundVariant, Controls, MiniMap, useSvelteFlow,
		type Node, type Edge, type Connection
	} from '@xyflow/svelte';
	import { untrack } from 'svelte';
	import FlowNode from './FlowNode.svelte';
	import NoteNode from './NoteNode.svelte';
	import { editorUI } from './context';
	import { nodeType } from '#lib/session.svelte.js';
	import { catColor } from '#lib/node-meta.js';
	import { can } from '#lib/session.svelte.js';

	const ui = editorUI();
	const ed = ui.ed;
	const flow = useSvelteFlow();
	const nodeTypes = { llm: FlowNode, note: NoteNode };
	const isNote = (id: string) => id.startsWith('note:');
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
		// Notes come first and sit below everything, so steps and lines stay on top.
		const notes: Node[] = (ed.graph.notes ?? []).map((n) => ({
			id: 'note:' + n.id, type: 'note', position: { ...n.position }, width: n.width, height: n.height,
			zIndex: -1, data: { note: n }, selected: sel.has('note:' + n.id), class: 'note-node'
		}));
		nodes = [...notes, ...ed.graph.nodes.map((n) => ({
			id: n.id, type: 'llm', position: { ...n.position }, data: { node: n }, selected: sel.has(n.id)
		}))];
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
		const c = ed.graph.nodes.length + (ed.graph.notes?.length ?? 0);
		if (lastCount === 0 && c > 0 && initialized) setTimeout(() => flow.fitView({ padding: '64px', maxZoom: 1.1, duration: 300 }), 200);
		lastCount = c;
	});

	function onconnect(c: Connection) {
		ed.connect(c.source, c.sourceHandle ?? 'main', c.target, c.targetHandle ?? 'main');
	}

	function ondelete({ nodes: ns, edges: es }: { nodes: Node[]; edges: Edge[] }) {
		const noteIds = ns.filter((n) => isNote(n.id)).map((n) => n.id.slice(5));
		if (noteIds.length) ed.removeNotes(noteIds);
		const ids = ns.filter((n) => !isNote(n.id)).map((n) => n.id);
		if (ids.length) ed.removeNodes(ids);
		const loose = es.filter((e) => !ids.includes(e.source) && !ids.includes(e.target));
		ed.disconnect(loose.map((e) => ({ source: e.source, sourcePort: e.sourceHandle ?? 'main', target: e.target, targetPort: e.targetHandle ?? 'main' })));
	}

	// Dragging a note carries the steps lying wholly on it (hold Alt to move the
	// note alone), so a note works as a frame for a part of the workflow.
	let carried: { id: string; x: number; y: number }[] = [];
	let dragFrom: { x: number; y: number } | null = null;

	function onnodedragstart({ targetNode, nodes: dragged, event }: { targetNode: Node | null; nodes: Node[]; event: MouseEvent | TouchEvent }) {
		carried = [];
		dragFrom = null;
		if (!targetNode || !isNote(targetNode.id) || ('altKey' in event && event.altKey)) return;
		const note = ed.note(targetNode.id.slice(5));
		if (!note) return;
		const moving = new Set(dragged.map((n) => n.id));
		dragFrom = { ...targetNode.position };
		for (const n of nodes) {
			if (isNote(n.id) || moving.has(n.id)) continue;
			const w = n.measured?.width ?? 280, h = n.measured?.height ?? 104;
			const p = n.position;
			if (p.x >= note.position.x && p.y >= note.position.y && p.x + w <= note.position.x + note.width && p.y + h <= note.position.y + note.height) {
				carried.push({ id: n.id, x: p.x, y: p.y });
			}
		}
	}

	function onnodedrag({ targetNode }: { targetNode: Node | null }) {
		if (!carried.length || !dragFrom || !targetNode) return;
		const dx = targetNode.position.x - dragFrom.x, dy = targetNode.position.y - dragFrom.y;
		const at = new Map(carried.map((c) => [c.id, { x: c.x + dx, y: c.y + dy }]));
		nodes = nodes.map((n) => (at.has(n.id) ? { ...n, position: at.get(n.id)! } : n));
	}

	function onnodedragstop({ nodes: moved }: { nodes: Node[] }) {
		for (const n of moved) ed.move(n.id, n.position);
		if (carried.length) {
			const ids = new Set(carried.map((c) => c.id));
			for (const n of nodes) if (ids.has(n.id)) ed.move(n.id, n.position);
		}
		carried = [];
		dragFrom = null;
	}

	function onselectionchange({ nodes: sel }: { nodes: Node[] }) {
		const steps = sel.filter((n) => !isNote(n.id));
		ed.selected = steps.length === 1 && sel.length === 1 ? steps[0].id : null;
	}

	function onnodeclick({ node }: { node: Node }) {
		if (isNote(node.id)) return;
		ed.openNode = node.id;
	}

	/** Adds a note framing the selected steps, or one in the middle of the view. */
	export function addNote() {
		const around = nodes.filter((n) => n.selected && !isNote(n.id)).map((n) => n.id);
		if (around.length) return ed.addNote({ around });
		const el = document.querySelector('.svelte-flow')?.getBoundingClientRect();
		const c = el ? flow.screenToFlowPosition({ x: el.left + el.width / 2, y: el.top + el.height / 2 }) : { x: 0, y: 0 };
		return ed.addNote({ position: { x: Math.round(c.x - 160), y: Math.round(c.y - 80) } });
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
		flow.fitView({ padding: '64px', maxZoom: 1.1, duration: 250 });
	}
</script>

<SvelteFlow
	bind:nodes
	bind:edges
	{nodeTypes}
	fitView
	fitViewOptions={{ padding: '64px', maxZoom: 1 }}
	oninit={() => setTimeout(() => flow.fitView({ padding: '64px', maxZoom: 1 }), 120)}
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
	{onnodedragstart}
	{onnodedrag}
	{onnodedragstop}
	elevateNodesOnSelect={false}
	{onselectionchange}
	{onpanecontextmenu}
	{onnodeclick}
	{onpaneclick}
>
	<Background variant={BackgroundVariant.Lines} gap={28} lineWidth={1} patternColor="var(--canvas-line)" />
	<Controls position="bottom-right" orientation="horizontal" showLock={false} />
	{#if ed.graph.nodes.length > 6}
		<MiniMap position="top-right" pannable zoomable nodeColor={(n) => (n.type === 'note' ? 'color-mix(in oklch, var(--muted-foreground) 25%, transparent)' : catColor(nodeType((n.data as any).node.type)?.category))} nodeBorderRadius={6} />
	{/if}
</SvelteFlow>
