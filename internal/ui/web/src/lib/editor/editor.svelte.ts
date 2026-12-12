// Editor state for one workflow: the graph, live execution data and the
// assistant conversation, all kept in sync with the server over SSE.
import { toast } from 'svelte-sonner';
import { api, ApiError, subscribe } from '#lib/api.js';
import { session, wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import type {
	AgentMode, ChatMessage, Execution, ExecStatus, Graph, GraphNode, Interaction, NodeRun, Part, SubagentRecord, Workflow
} from '#lib/types.js';

export interface PatchOp {
	op: 'add_node' | 'update_node' | 'remove_node' | 'connect' | 'disconnect' | 'move_node';
	id?: string; type?: string; name?: string; params?: Record<string, unknown>; position?: { x: number; y: number };
	disabled?: boolean; notes?: string; credential?: string; pinnedData?: Record<string, unknown>[];
	replaceParams?: boolean; source?: string; sourcePort?: string; target?: string; targetPort?: string;
}

export interface ToolActivity { id: string; name: string; status: 'preparing' | 'running' | 'done' | 'error' }

export class Editor {
	wf = $state<Workflow | null>(null);
	graph = $state<Graph>({ nodes: [], edges: [] });
	revision = 0;
	/** bumps whenever the graph is replaced from outside the canvas */
	graphVersion = $state(0);

	execution = $state<Execution | null>(null);
	runs = $state<Record<string, NodeRun>>({});
	live = $state<Record<string, { status: ExecStatus; items?: number }>>({});
	running = $state(false);

	touched = $state<Record<string, number>>({});
	agentEdges = $state<Record<string, number>>({});

	messages = $state<ChatMessage[]>([]);
	busy = $state(false);
	streamText = $state('');
	thinking = $state('');
	tools = $state<ToolActivity[]>([]);
	pending = $state<Interaction[]>([]);
	agentError = $state('');
	mode = $state<AgentMode>((localStorage.getItem('llmflow.mode') as AgentMode) || 'auto');
	providerId = $state(localStorage.getItem('llmflow.provider') || '');
	model = $state(localStorage.getItem('llmflow.model') || '');
	/** Provider per subagent role; a missing role uses the assistant's. */
	subagentModels = $state<Record<string, { providerId: string; model: string }>>(
		JSON.parse(localStorage.getItem('llmflow.subagents') || '{}')
	);
	/** Live subagent activity, keyed by the delegate_task call id. */
	subagents = $state<Record<string, SubagentRecord>>({});

	/** Undo/redo history: graph snapshots before each change (user or assistant). */
	private past = $state<Graph[]>([]);
	private future = $state<Graph[]>([]);
	get canUndo() {
		return this.past.length > 0;
	}
	get canRedo() {
		return this.future.length > 0;
	}
	private moveStart: Graph | null = null;
	/** requests of this editor still in flight; their echoes are not new history */
	private inflight = 0;

	selected = $state<string | null>(null);
	openNode = $state<string | null>(null);

	private unsub: (() => void) | null = null;
	private moveTimer: ReturnType<typeof setTimeout> | null = null;
	private pendingMoves = new Map<string, { x: number; y: number }>();
	private queue: Promise<unknown> = Promise.resolve();

	constructor(public id: string) {}

	path(p = '') {
		return wsPath(`/workflows/${this.id}${p}`);
	}

	async load() {
		const wf = await api.get<Workflow>(this.path());
		this.setWorkflow(wf);
		this.unsub = subscribe(this.path('/events'), (ev) => this.onEvent(ev));
		await this.loadConversation();
		// Show the latest run on the canvas so results survive a reload.
		const last = await api.get<{ id: string; status: string }[]>(wsPath(`/executions?workflowId=${this.id}&limit=1`)).catch(() => []);
		if (last[0] && !this.execution) {
			if (last[0].status === 'running' || last[0].status === 'queued') {
				this.trackedExecution = last[0].id;
				this.running = true;
			} else await this.showExecution(last[0].id);
		}
	}

	destroy() {
		this.unsub?.();
		this.flushMoves();
	}

	private setWorkflow(wf: Workflow) {
		this.wf = wf;
		this.graph = wf.graph ?? { nodes: [], edges: [] };
		this.revision = wf.revision;
		this.graphVersion++;
	}

	node(id: string): GraphNode | undefined {
		return this.graph.nodes.find((n) => n.id === id);
	}

	get dirty() {
		return !!this.wf && (!this.wf.publishedVersionId || this.wf.updatedAt > (this.publishedAt ?? ''));
	}
	publishedAt: string | null = null;

	// --- graph edits (serialised so they apply in order) ---------------------

	/** Remembers prev as an undo step; any new change clears the redo stack. */
	private remember(prev: Graph) {
		const last = this.past[this.past.length - 1];
		if (last && JSON.stringify(last) === JSON.stringify(prev)) return;
		this.past = [...this.past.slice(-99), prev];
		this.future = [];
	}

	private snapshot(): Graph {
		return $state.snapshot(this.graph) as Graph;
	}

	patch(ops: PatchOp[], before: Graph = this.snapshot()): Promise<{ created?: Record<string, string> } | undefined> {
		const run = async () => {
			this.inflight++;
			try {
				const res = await api.post<{ revision: number; graph: Graph; created?: Record<string, string> }>(this.path('/patch'), { operations: ops });
				this.revision = res.revision;
				this.remember(before);
				this.graph = res.graph;
				this.graphVersion++;
				if (this.wf) this.wf.updatedAt = new Date().toISOString();
				return res;
			} catch (e) {
				toast.error(e instanceof ApiError ? e.message : t('error.generic'));
				const wf = await api.get<Workflow>(this.path());
				this.setWorkflow(wf);
			} finally {
				this.inflight--;
			}
		};
		const p = this.queue.then(run, run);
		this.queue = p;
		return p;
	}

	/** Moves are batched: dragging sends one patch when the pointer rests. */
	move(id: string, pos: { x: number; y: number }) {
		if (!this.pendingMoves.size && !this.moveStart) this.moveStart = this.snapshot();
		const n = this.node(id);
		if (n) n.position = pos;
		this.pendingMoves.set(id, { x: Math.round(pos.x), y: Math.round(pos.y) });
		if (this.moveTimer) clearTimeout(this.moveTimer);
		this.moveTimer = setTimeout(() => this.flushMoves(), 400);
	}

	/** Lays the whole graph out top to bottom: depth downwards, branches side by side. */
	tidy() {
		const { nodes, edges } = this.graph;
		const depth = new Map<string, number>(nodes.map((n) => [n.id, 0]));
		for (let pass = 0; pass < nodes.length; pass++) {
			let changed = false;
			for (const e of edges) {
				const d = (depth.get(e.source) ?? 0) + 1;
				if (d > (depth.get(e.target) ?? 0)) {
					depth.set(e.target, d);
					changed = true;
				}
			}
			if (!changed) break;
		}
		const rows = new Map<number, string[]>();
		const order = [...nodes].sort((a, b) => a.position.x - b.position.x || a.position.y - b.position.y);
		for (const n of order) {
			const d = depth.get(n.id) ?? 0;
			rows.set(d, [...(rows.get(d) ?? []), n.id]);
		}
		for (const [d, ids] of rows) {
			ids.forEach((id, i) => this.move(id, { x: (i - (ids.length - 1) / 2) * 300, y: d * 150 }));
		}
		this.graphVersion++;
	}

	private flushMoves() {
		if (!this.pendingMoves.size) return;
		const ops: PatchOp[] = [...this.pendingMoves].map(([id, position]) => ({ op: 'move_node', id, position }));
		this.pendingMoves.clear();
		const before = this.moveStart ?? undefined;
		this.moveStart = null;
		this.patch(ops, before);
	}

	undo() {
		this.step(this.past, this.future);
	}

	redo() {
		this.step(this.future, this.past);
	}

	/** Moves one snapshot from `from` to the canvas, pushing the current graph onto `to`. */
	private step(from: Graph[], to: Graph[]) {
		this.flushMoves();
		const run = async () => {
			const target = from.pop();
			if (!target) return;
			const current = this.snapshot();
			this.inflight++;
			try {
				const res = await api.put<{ revision: number; graph: Graph }>(this.path('/graph'), { revision: this.revision, graph: target });
				to.push(current);
				this.revision = res.revision;
				this.graph = res.graph;
				this.graphVersion++;
				if (this.wf) this.wf.updatedAt = new Date().toISOString();
			} catch (e) {
				from.push(target);
				toast.error(e instanceof ApiError ? e.message : t('error.generic'));
				this.setWorkflow(await api.get<Workflow>(this.path()));
			} finally {
				this.inflight--;
			}
		};
		const p = this.queue.then(run, run);
		this.queue = p;
	}

	async addNode(type: string, position?: { x: number; y: number }, connectFrom?: { source: string; port: string }) {
		const nt = session.nodeTypes.find((n) => n.type === type);
		const params: Record<string, unknown> = {};
		for (const p of nt?.params ?? []) if (p.default !== undefined) params[p.name] = p.default;
		if (type === 'trigger.webhook' && !params.path) params.path = crypto.randomUUID().slice(0, 8);
		const nid = Math.random().toString(36).slice(2, 10);
		const ops: PatchOp[] = [{ op: 'add_node', id: nid, type, name: nt?.displayName ?? type, params, position }];
		if (connectFrom) ops.push({ op: 'connect', source: connectFrom.source, sourcePort: connectFrom.port, target: nid });
		const res = await this.patch(ops);
		const id = res?.created?.['0'];
		if (id) {
			this.selected = id;
			if ((nt?.params?.length ?? 0) > 0) this.openNode = id;
		}
		return id;
	}

	updateNode(id: string, changes: Omit<PatchOp, 'op' | 'id'>) {
		return this.patch([{ op: 'update_node', id, ...changes }]);
	}

	removeNodes(ids: string[]) {
		if (!ids.length) return;
		if (this.openNode && ids.includes(this.openNode)) this.openNode = null;
		return this.patch(ids.map((id) => ({ op: 'remove_node', id })));
	}

	connect(source: string, sourcePort: string, target: string, targetPort: string) {
		return this.patch([{ op: 'connect', source, sourcePort, target, targetPort }]);
	}

	disconnect(edges: { source: string; sourcePort: string; target: string; targetPort: string }[]) {
		if (!edges.length) return;
		return this.patch(edges.map((e) => ({ op: 'disconnect', ...e })));
	}

	async rename(name: string) {
		if (!this.wf || !name.trim()) return;
		this.wf.name = name.trim();
		await api.patch(this.path(), { name: name.trim() });
	}

	// --- execution -------------------------------------------------------------

	async run(startNode?: string) {
		this.flushMoves();
		await this.queue;
		try {
			this.running = true;
			this.live = {};
			const res = await api.post<{ executionId: string }>(this.path('/run'), startNode ? { startNode } : {});
			this.trackExecution(res.executionId);
		} catch (e) {
			this.running = false;
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	private trackedExecution = '';
	private trackExecution(id: string) {
		this.trackedExecution = id;
	}

	async showExecution(id: string) {
		const ex = await api.get<Execution>(wsPath(`/executions/${id}`));
		this.execution = ex;
		const runs: Record<string, NodeRun> = {};
		for (const r of ex.nodeRuns ?? []) runs[r.nodeId] = r;
		this.runs = runs;
		this.live = {};
		return ex;
	}

	async stopExecution() {
		if (this.trackedExecution) await api.post(wsPath(`/executions/${this.trackedExecution}/stop`));
	}

	// --- publishing ------------------------------------------------------------

	async publish() {
		this.flushMoves();
		await this.queue;
		try {
			const res = await api.post<{ version: { number: number }; workflow: Workflow }>(this.path('/publish'), {});
			if (this.wf) {
				this.wf.publishedVersionId = res.workflow.publishedVersionId;
				this.wf.active = res.workflow.active;
			}
			this.publishedAt = new Date().toISOString();
			toast.success(t('published.toast', { n: res.version.number }));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	async setActive(active: boolean) {
		if (!this.wf) return;
		try {
			await api.post(this.path('/activate'), { active });
			this.wf.active = active;
			toast.success(active ? t('activated.toast') : t('deactivated.toast'));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	// --- assistant -------------------------------------------------------------

	async loadConversation() {
		const res = await api.get<{ messages: ChatMessage[]; busy: boolean; pending: Interaction[] }>(this.path('/conversation'));
		this.messages = res.messages.map(normalize);
		this.busy = res.busy;
		this.pending = res.pending ?? [];
	}

	async send(text: string) {
		this.agentError = '';
		localStorage.setItem('llmflow.mode', this.mode);
		try {
			const msg = await api.post<ChatMessage>(this.path('/conversation/messages'), {
				text, mode: this.mode, providerId: this.providerId, model: this.model, subagents: this.subagentModels
			});
			this.addMessage(normalize(msg));
			this.busy = true;
		} catch (e) {
			this.agentError = e instanceof ApiError ? e.message : t('error.generic');
		}
	}

	stopAgent() {
		return api.post(this.path('/conversation/stop'));
	}

	async clearConversation() {
		await api.post(this.path('/conversation/clear'));
		this.messages = [];
	}

	async resolve(it: Interaction, answer: { approved: boolean; answers?: Record<string, unknown>; message?: string }) {
		this.pending = this.pending.filter((p) => p.id !== it.id);
		await api.post(wsPath(`/interactions/${it.id}`), answer).catch((e) => {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		});
	}

	// Assistant messages that arrived while this page was open keep revealing
	// their text from where the live stream had got to (StreamingText).
	fresh = new Map<string, number>();
	streamShown = 0;

	private addMessage(m: ChatMessage) {
		if (this.messages.some((x) => x.id === m.id)) return;
		this.messages = [...this.messages, m];
	}

	// --- live events -------------------------------------------------------------

	private onEvent(ev: { type: string; data: any }) {
		const d = ev.data ?? {};
		switch (ev.type) {
			case 'workflow.updated': {
				if (d.revision <= this.revision) break;
				this.revision = d.revision;
				if (!this.inflight) this.remember(this.snapshot());
				const before = new Set(this.graph.nodes.map((n) => n.id));
				const beforeEdges = new Set(this.graph.edges.map((e) => e.id));
				this.graph = d.graph;
				this.graphVersion++;
				if (d.by === 'agent') {
					const now = Date.now();
					const touched = { ...this.touched };
					for (const n of d.graph.nodes as GraphNode[]) if (!before.has(n.id)) touched[n.id] = now;
					for (const id of (d.changed ?? []) as string[]) touched[id] = now;
					this.touched = touched;
					const ae = { ...this.agentEdges };
					for (const e of d.graph.edges) if (!beforeEdges.has(e.id)) ae[e.id] = now;
					this.agentEdges = ae;
					setTimeout(() => this.expireTouches(), 2600);
				}
				break;
			}
			case 'workflow.meta':
				if (this.wf) Object.assign(this.wf, { name: d.name, description: d.description });
				break;
			case 'workflow.published':
				if (this.wf) {
					this.wf.publishedVersionId = d.version?.id ?? this.wf.publishedVersionId;
					this.wf.active = d.active;
				}
				break;
			case 'workflow.activated':
				if (this.wf) this.wf.active = d.active;
				break;
			case 'execution.queued':
			case 'execution.started':
				if (d.mode === 'manual' || d.mode === 'agent') {
					if (!this.trackedExecution || d.mode === 'agent') this.trackedExecution = d.executionId;
					if (d.executionId === this.trackedExecution) {
						this.running = true;
						if (ev.type === 'execution.queued') this.live = {};
					}
				}
				break;
			case 'node.started':
				if (d.executionId === this.trackedExecution) this.live = { ...this.live, [d.nodeId]: { status: 'running' } };
				break;
			case 'node.finished':
				if (d.executionId === this.trackedExecution) {
					const items = d.items && typeof d.items === 'object' ? Object.values(d.items as Record<string, number>).reduce((a, b) => a + b, 0) : d.items;
					this.live = { ...this.live, [d.nodeId]: { status: d.status, items } };
				}
				break;
			case 'execution.finished':
				if (d.executionId === this.trackedExecution) {
					this.running = false;
					this.showExecution(d.executionId).then((ex) => {
						if (ex.status === 'error' && ex.error && ex.mode === 'manual') toast.error(ex.error);
					});
				}
				break;
			case 'agent.subagent': {
				const cur = this.subagents[d.id] ?? { role: d.role, title: d.title, status: 'running', steps: [] };
				const next: SubagentRecord = { ...cur, steps: [...cur.steps] };
				if (d.event === 'model') next.model = d.model;
				if (d.event === 'finished') {
					next.status = d.status;
					next.report = d.report;
				}
				if (d.event === 'tool') {
					const i = next.steps.findIndex((s) => s.id === d.callId);
					const step = { id: d.callId, name: d.name, status: d.status };
					if (i >= 0) next.steps[i] = step;
					else next.steps.push(step);
				}
				this.subagents = { ...this.subagents, [d.id]: next };
				break;
			}
			case 'agent.started':
				this.streamShown = 0;
				this.subagents = {};
				this.busy = true;
				this.streamText = '';
				this.thinking = '';
				this.tools = [];
				break;
			case 'agent.delta':
				this.streamText += d.text;
				break;
			case 'agent.thinking':
				this.thinking += d.text;
				break;
			case 'agent.tool': {
				const list = [...this.tools];
				const i = list.findIndex((x) => (d.id && x.id === d.id) || (!x.id && x.name === d.name));
				const item = { id: d.id ?? '', name: d.name, status: d.status };
				if (i >= 0) list[i] = item;
				else list.push(item);
				this.tools = list;
				break;
			}
			case 'agent.message':
				if (d.role === 'assistant' && d.id) this.fresh.set(d.id, this.streamShown);
				this.addMessage(normalize(d));
				if (d.role === 'assistant') {
					this.streamShown = 0;
					this.streamText = '';
					this.thinking = '';
				}
				break;
			case 'agent.interaction':
				if (!this.pending.some((p) => p.id === d.id)) this.pending = [...this.pending, d];
				break;
			case 'agent.interaction.resolved':
				this.pending = this.pending.filter((p) => p.id !== d.id);
				break;
			case 'agent.execution':
				this.trackedExecution = d.executionId;
				this.running = true;
				this.live = {};
				break;
			case 'agent.finished':
				this.busy = false;
				this.streamText = '';
				this.thinking = '';
				this.tools = [];
				this.pending = [];
				if (d.error) this.agentError = d.error;
				else if (d.stopped) this.agentError = t('Agent stopped');
				break;
		}
	}

	private expireTouches() {
		const cutoff = Date.now() - 2400;
		this.touched = Object.fromEntries(Object.entries(this.touched).filter(([, v]) => v > cutoff));
		this.agentEdges = Object.fromEntries(Object.entries(this.agentEdges).filter(([, v]) => v > cutoff));
	}
}

function normalize(m: any): ChatMessage {
	let parts: Part[] = m.parts;
	if (typeof parts === 'string') parts = JSON.parse(parts);
	return { ...m, parts: parts ?? [] };
}
