<script lang="ts">
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import {
		SvelteFlow, Background, BackgroundVariant, Controls, MiniMap, useSvelteFlow, useViewport,
		type Node, type Edge, type Connection
	} from '@xyflow/svelte';
	import { tick, untrack } from 'svelte';
	import { Pencil, Play, Copy, Power, StickyNote, Trash2, Plus, Unlink, LayoutGrid, Maximize, SquareDashedMousePointer } from '@lucide/svelte';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import FlowNode from './FlowNode.svelte';
	import NoteNode from './NoteNode.svelte';
	import { editorUI } from './context';
	import { nodeType } from '#lib/session.svelte.js';
	import { catColor } from '#lib/node-meta.js';
	import { can } from '#lib/session.svelte.js';
	import { dock } from '#lib/assistant/dock.svelte.js';
	import { IsMobile } from '#lib/hooks/is-mobile.svelte.js';

	const ui = editorUI();
	const ed = ui.ed;
	const flow = useSvelteFlow();
	const nodeTypes = { llm: FlowNode, note: NoteNode };
	// The small map is of use when there are steps out of sight; over a flow
	// that fits it would only cover some of them.
	const view = useViewport();
	let size = $state({ width: 0, height: 0 });
	$effect(() => {
		const el = document.querySelector('.svelte-flow');
		if (!el) return;
		const seen = new ResizeObserver(() => (size = { width: el.clientWidth, height: el.clientHeight }));
		seen.observe(el);
		return () => seen.disconnect();
	});
	const beyond = $derived.by(() => {
		if (!size.width) return false;
		const { x, y, zoom } = view.current;
		return ed.graph.nodes.some((n) => {
			const left = n.position.x * zoom + x;
			const top = n.position.y * zoom + y;
			return left < 0 || top < 0 || left + 280 * zoom > size.width || top + 96 * zoom > size.height;
		});
	});
	const isNote = (id: string) => id.startsWith('note:');
	// While the assistant works the flow is shown, not edited: two hands on
	// the same steps would overwrite each other.
	const editable = $derived(can('edit') && !ed.chat.busy);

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
		const agentEdges = ed.agentEdges;
		edges = ed.graph.edges.map((e) => {
			// The way the run took: drawn as it goes, and kept when it ends.
			const from = ed.statusOf(e.source);
			const to = ed.statusOf(e.target);
			const active = from === 'success' && to === 'running';
			const ok = from === 'success' && !active && !!to && to !== 'skipped';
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
		if (lastCount === 0 && c > 0 && initialized) setTimeout(() => openView(300), 200);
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

	// Dragging a note carries the steps it frames and those lying wholly on it (hold Alt to move the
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
		const framed = new Set(note.around ?? []);
		dragFrom = { ...targetNode.position };
		for (const n of nodes) {
			if (isNote(n.id) || moving.has(n.id)) continue;
			const w = n.measured?.width ?? 280, h = n.measured?.height ?? 104;
			const p = n.position;
			if (framed.has(n.id) || p.x >= note.position.x && p.y >= note.position.y && p.x + w <= note.position.x + note.width && p.y + h <= note.position.y + note.height) {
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
		// A step opens in a window: with a mouse that takes a double click (or
		// Enter), so a single click only selects; a touch opens it at once.
		if (matchMedia('(pointer: coarse)').matches) ed.openNode = node.id;
	}

	/** Adds a note framing the selected steps, or one in the middle of the view. */
	export function addNote() {
		const around = nodes.filter((n) => n.selected && !isNote(n.id)).map((n) => n.id);
		if (around.length) return ed.addNote({ around });
		const el = document.querySelector('.svelte-flow')?.getBoundingClientRect();
		const c = el ? flow.screenToFlowPosition({ x: el.left + el.width / 2, y: el.top + el.height / 2 }) : { x: 0, y: 0 };
		// Notes lie below the steps: in the middle of the view, or under the steps that are there.
		const at = { x: Math.round(c.x - 160), y: Math.round(c.y - 80) };
		for (const n of [...nodes].sort((a, b) => a.position.y - b.position.y)) {
			const w = n.measured?.width ?? 280, h = n.measured?.height ?? 104;
			if (n.position.x < at.x + 340 && n.position.x + w > at.x - 20 && n.position.y < at.y + 200 && n.position.y + h > at.y - 20) at.y = Math.round(n.position.y + h + 40);
		}
		return ed.addNote({ position: at });
	}

	function onpaneclick() {
		ed.openNode = null;
	}

	// Right-click menu. Svelte Flow reports what was clicked; the menu then
	// offers what can be done with it (a step, a note, a connection, the canvas).
	type Target =
		| { kind: 'pane'; pos: { x: number; y: number } }
		| { kind: 'node'; id: string }
		| { kind: 'note'; id: string }
		| { kind: 'edge'; edge: Edge };
	let target = $state<Target>({ kind: 'pane', pos: { x: 0, y: 0 } });
	function resetTarget(event: MouseEvent) {
		target = { kind: 'pane', pos: flow.screenToFlowPosition({ x: event.clientX, y: event.clientY }) };
	}
	function onpanecontextmenu({ event }: { event: MouseEvent }) {
		resetTarget(event);
	}
	function onnodecontextmenu({ node }: { event: MouseEvent; node: Node }) {
		target = isNote(node.id) ? { kind: 'note', id: node.id.slice(5) } : { kind: 'node', id: node.id };
	}
	function onedgecontextmenu({ edge }: { event: MouseEvent; edge: Edge }) {
		target = { kind: 'edge', edge };
	}
	const targetNode = $derived(target.kind === 'node' ? ed.node(target.id) : undefined);

	function renameStep(id: string) {
		const n = ed.node(id);
		if (!n) return;
		askText({ title: t('Rename step'), label: t('Name'), value: n.name, action: t('Rename') }).then((name) => {
			if (name && name !== n.name) ed.updateNode(id, { name });
		});
	}
	function stepsSelected(): string[] {
		return nodes.filter((n) => n.selected && !isNote(n.id)).map((n) => n.id);
	}

	// The first view of a workflow: the whole flow when it fits at a size
	// that can be read, otherwise the start of the flow at a readable zoom
	// (its first step at the left, centred vertically), so a long flow does
	// not open as a row of tiny boxes.
	const readable = 0.8;
	let placed = $state(false);
	const mobile = new IsMobile();
	// The assistant's panel lies over the right of the canvas: the flow goes in
	// the part that is left. On a phone it covers the whole screen, for a while.
	function covered(el: Element | null): number {
		if (!el || !dock.open || mobile.current) return 0;
		const { right, width } = el.getBoundingClientRect();
		return Math.max(0, Math.min(right - (window.innerWidth - dock.width), width - 360));
	}
	function fitAll(options: { maxZoom: number; duration: number }) {
		const right = 64 + covered(document.querySelector('.svelte-flow'));
		return flow.fitView({ padding: { top: '64px', bottom: '64px', left: '64px', right: `${right}px` }, ...options });
	}
	function openView(duration = 0, tries = 0) {
		const el = document.querySelector('.svelte-flow');
		const steps = nodes.filter((n) => !isNote(n.id));
		// Steps are measured a moment after they render; wait for them.
		if (el && (ed.graph.nodes.length && (!steps.length || !steps.every((n) => n.measured?.width))) && tries < 20) {
			setTimeout(() => openView(duration, tries + 1), 50);
			return;
		}
		placed = true;
		if (!el || !steps.length) return fitAll({ maxZoom: 1, duration });
		const { width, height: H } = el.getBoundingClientRect();
		const W = width - covered(el);
		const b = flow.getNodesBounds(steps);
		const fit = Math.min((W - 128) / Math.max(b.width, 1), (H - 128) / Math.max(b.height, 1));
		if (fit >= readable) return fitAll({ maxZoom: 1, duration });
		// The first step: one nothing leads into (a trigger), leftmost.
		const fed = new Set(ed.graph.edges.map((e) => e.target));
		const first = [...steps].sort((a, z) => a.position.x - z.position.x).find((n) => !fed.has(n.id)) ?? steps[0];
		const zoom = Math.max(readable, Math.min(1, fit));
		const h = first.measured?.height ?? 120;
		flow.setViewport({ x: 64 - first.position.x * zoom, y: H / 2 - (first.position.y + h / 2) * zoom, zoom }, { duration });
	}

	export function center() {
		fitAll({ maxZoom: 1.1, duration: 250 });
	}

	/** Lays the flow out (on the server) and fits it on screen once it is drawn. */
	export async function arrange() {
		await ed.tidy();
		// The steps are drawn and measured again first: wait for them.
		await tick();
		setTimeout(center, 120);
	}
</script>

<ContextMenu.Root>
<ContextMenu.Trigger class="block h-full w-full" oncontextmenucapture={resetTarget}>
<SvelteFlow
	bind:nodes
	bind:edges
	{nodeTypes}
	class={placed ? '' : 'opacity-0'}
	oninit={() => openView()}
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
	{onnodecontextmenu}
	{onedgecontextmenu}
	{onnodeclick}
	{onpaneclick}
>
	<Background variant={BackgroundVariant.Lines} gap={28} lineWidth={1} patternColor="var(--canvas-line)" />
	<!-- Zoom only: fitting the flow is the animated button of the toolbar (center). -->
	<Controls position="bottom-left" orientation="horizontal" showLock={false} showFitView={false} />
	{#if ed.graph.nodes.length > 6 && beyond}
		<MiniMap position="top-right" pannable zoomable nodeColor={(n) => (n.type === 'note' ? 'color-mix(in oklch, var(--muted-foreground) 25%, transparent)' : catColor(nodeType((n.data as any).node.type)?.category))} nodeBorderRadius={6} />
	{/if}
</SvelteFlow>
</ContextMenu.Trigger>
<ContextMenu.Content class="w-56">
	{#if target.kind === 'node' && targetNode}
		{@const id = target.id}
		<ContextMenu.Label class="truncate">{targetNode.name}</ContextMenu.Label>
		<ContextMenu.Item onSelect={() => (ed.openNode = id)}><Pencil />{editable ? t('Edit') : t('Open')}</ContextMenu.Item>
		{#if editable}
			<ContextMenu.Item onSelect={() => (nodeType(targetNode.type)?.kind === 'trigger' ? ui.test({ from: id }) : ed.run(id))} disabled={ed.running}><Play />{t('Run from here')}</ContextMenu.Item>
			<ContextMenu.Separator />
			<ContextMenu.Item onSelect={() => renameStep(id)}><Pencil />{t('Rename')}</ContextMenu.Item>
			<ContextMenu.Item onSelect={() => ed.duplicate(id)}><Copy />{t('Duplicate')}</ContextMenu.Item>
			<ContextMenu.Item onSelect={() => ed.updateNode(id, { disabled: !targetNode.disabled })}><Power />{targetNode.disabled ? t('Enable') : t('Disable')}</ContextMenu.Item>
			<ContextMenu.Item onSelect={() => ed.addNote({ around: stepsSelected().includes(id) ? stepsSelected() : [id] })}><StickyNote />{t('Frame with a note')}</ContextMenu.Item>
			<ContextMenu.Separator />
			<ContextMenu.Item variant="destructive" onSelect={() => ed.removeNodes(stepsSelected().includes(id) ? stepsSelected() : [id])}><Trash2 />{t('Delete')}</ContextMenu.Item>
		{/if}
	{:else if target.kind === 'note'}
		{@const id = target.id}
		{#if editable}
			<ContextMenu.Item variant="destructive" onSelect={() => ed.removeNotes([id])}><Trash2 />{t('Delete note')}</ContextMenu.Item>
		{:else}
			<ContextMenu.Item disabled>{t('Note')}</ContextMenu.Item>
		{/if}
	{:else if target.kind === 'edge'}
		{@const e = target.edge}
		{#if editable}
			<ContextMenu.Item onSelect={() => ui.openPalette({ connectFrom: { source: e.source, port: e.sourceHandle ?? 'main', into: { target: e.target, port: e.targetHandle ?? 'main' } } })}><Plus />{t('Insert a step here')}</ContextMenu.Item>
			<ContextMenu.Item variant="destructive" onSelect={() => ed.disconnect([{ source: e.source, sourcePort: e.sourceHandle ?? 'main', target: e.target, targetPort: e.targetHandle ?? 'main' }])}><Unlink />{t('Remove connection')}</ContextMenu.Item>
		{:else}
			<ContextMenu.Item disabled>{t('Connection')}</ContextMenu.Item>
		{/if}
	{:else if target.kind === 'pane'}
		{@const pos = target.pos}
		{#if editable}
			<ContextMenu.Item onSelect={() => ui.openPalette({ position: pos })}><Plus />{t('Add step here')}</ContextMenu.Item>
			<ContextMenu.Item onSelect={() => ed.addNote({ position: { x: Math.round(pos.x), y: Math.round(pos.y) } })}><StickyNote />{t('Add note here')}</ContextMenu.Item>
			<ContextMenu.Separator />
			<ContextMenu.Item onSelect={arrange}><LayoutGrid />{t('Arrange')}</ContextMenu.Item>
		{/if}
		<ContextMenu.Item onSelect={() => { nodes = nodes.map((n) => ({ ...n, selected: true })); }}><SquareDashedMousePointer />{t('Select all')}</ContextMenu.Item>
		<ContextMenu.Item onSelect={center}><Maximize />{t('Fit view')}</ContextMenu.Item>
	{/if}
</ContextMenu.Content>
</ContextMenu.Root>
