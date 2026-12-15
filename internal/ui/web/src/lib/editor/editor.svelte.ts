// Editor state for one workflow: the graph, live execution data and the
// assistant conversation, all kept in sync with the server over SSE.
import { toast } from 'svelte-sonner';
import { api, ApiError, subscribe } from '#lib/api.js';
import { session, wsPath, nodeType } from '#lib/session.svelte.js';
import { outputsOf } from '#lib/node-meta.js';
import { t } from '#lib/i18n/index.svelte.js';
import { autosave } from '#lib/autosave.svelte.js';
import type {
	AgentEffort, AgentMode, ChatMessage, ContextInfo, Execution, ExecStatus, Graph, GraphEdge, GraphNode, GraphNote, Interaction, NodeRun, Part, SubagentRecord, Workflow
} from '#lib/types.js';

export interface PatchOp {
	op: 'add_node' | 'update_node' | 'remove_node' | 'connect' | 'disconnect' | 'move_node' | 'add_note' | 'update_note' | 'remove_note';
	text?: string; width?: number; height?: number; color?: string; around?: string[];
	id?: string; type?: string; name?: string; params?: Record<string, unknown>; position?: { x: number; y: number };
	disabled?: boolean; retryOnFail?: number; continueOnFail?: boolean; notes?: string; credential?: string; pinnedData?: Record<string, unknown>[];
	replaceParams?: boolean; source?: string; sourcePort?: string; target?: string; targetPort?: string;
}

export interface ToolActivity { id: string; name: string; status: 'preparing' | 'running' | 'done' | 'error' }

/** Canvas grid shared with the server's auto layout (domain.LayoutColumn/Row). */
export const LAYOUT = { column: 380, row: 150 };

export class Editor {
	wf = $state<Workflow | null>(null);
	graph = $state<Graph>({ nodes: [], edges: [] });
	revision = $state(0);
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
	/** Why the provider failed (llm.Problem), '' when the failure is something else. */
	agentWhy = $state('');
	mode = $state<AgentMode>((localStorage.getItem('capivaraflow.mode') as AgentMode) || 'auto');
	providerId = $state(localStorage.getItem('capivaraflow.provider') || '');
	model = $state(localStorage.getItem('capivaraflow.model') || '');
	effort = $state<AgentEffort>((localStorage.getItem('capivaraflow.effort') as AgentEffort) || '');
	/** How full the selected model's context window is. */
	context = $state<ContextInfo | null>(null);
	/** The provider failed and the assistant waits to try again (until is a Date.now() time). */
	retry = $state<{ reason: string; attempt: number; max: number; until: number } | null>(null);
	/** The assistant is summarising the conversation. */
	compacting = $state(false);
	/** Provider per subagent role; a missing role uses the assistant's. */
	subagentModels = $state<Record<string, { providerId: string; model: string }>>(
		JSON.parse(localStorage.getItem('capivaraflow.subagents') || '{}')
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
	/** A note just created, waiting to open for writing on the canvas. */
	editingNote = $state<string | null>(null);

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
		this.restoreHistory();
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
		this.saveHistory();
	}

	// Undo/redo survives leaving the workflow and coming back (and a reload),
	// for this browser tab. If the flow changed while away (the assistant, a
	// teammate), the graph as it was left becomes one more undo step.
	private get historyKey() {
		return 'capivaraflow.history.' + this.id;
	}
	saveHistory() {
		const data = JSON.stringify({ past: this.past.slice(-50), future: this.future.slice(-50), left: this.snapshot() });
		try {
			sessionStorage.setItem(this.historyKey, data);
		} catch {
			// Storage full: keep only this workflow's history.
			for (const k of Object.keys(sessionStorage)) if (k.startsWith('capivaraflow.history.')) sessionStorage.removeItem(k);
			try {
				sessionStorage.setItem(this.historyKey, data);
			} catch {
				/* too large to keep; history stays in memory only */
			}
		}
	}
	private restoreHistory() {
		const raw = sessionStorage.getItem(this.historyKey);
		if (!raw) return;
		try {
			const h = JSON.parse(raw) as { past: Graph[]; future: Graph[]; left: Graph };
			const same = JSON.stringify(h.left) === JSON.stringify(this.snapshot());
			this.past = same ? h.past : [...h.past, h.left].slice(-50);
			this.future = same ? h.future : [];
		} catch {
			sessionStorage.removeItem(this.historyKey);
		}
	}

	private setWorkflow(wf: Workflow) {
		this.wf = wf;
		this.graph = wf.graph ?? { nodes: [], edges: [] };
		this.revision = wf.revision;
		this.publishedRevision = wf.publishedRevision;
		this.graphVersion++;
	}

	node(id: string): GraphNode | undefined {
		return this.graph.nodes.find((n) => n.id === id);
	}

	get dirty() {
		// Changes not published yet: the draft moved on since the last publish
		// (or has something still to save).
		return !!this.wf && (!this.wf.publishedVersionId || this.unsaved || this.revision !== this.publishedRevision);
	}
	publishedRevision = $state(0);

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

	/** Changes made with auto-save off that the server does not have yet. */
	unsaved = $state(false);
	saving = $state(false);

	/**
	 * Applies patch operations. With auto-save on the server saves them; with
	 * it off the server only works out the result (dryRun) from the graph on
	 * the canvas, which stays here until save().
	 */
	patch(ops: PatchOp[], before: Graph = this.snapshot()): Promise<{ created?: Record<string, string> } | undefined> {
		const run = async () => {
			this.inflight++;
			try {
				const hold = !autosave.on || this.unsaved;
				const res = await api.post<{ revision: number; graph: Graph; created?: Record<string, string> }>(
					this.path('/patch'),
					hold ? { operations: ops, dryRun: true, graph: this.snapshot() } : { operations: ops }
				);
				if (hold) this.unsaved = true;
				else this.revision = res.revision;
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

	/**
	 * Moves are batched: dragging sends one patch when the pointer rests.
	 * Ids starting with "note:" move notes.
	 */
	move(id: string, pos: { x: number; y: number }) {
		if (!this.pendingMoves.size && !this.moveStart) this.moveStart = this.snapshot();
		const n = id.startsWith('note:') ? this.note(id.slice(5)) : this.node(id);
		if (n) n.position = pos;
		this.pendingMoves.set(id, { x: Math.round(pos.x), y: Math.round(pos.y) });
		if (this.moveTimer) clearTimeout(this.moveTimer);
		this.moveTimer = setTimeout(() => this.flushMoves(), 400);
	}

	/**
	 * Lays the whole graph out left to right: one column per step of depth, and
	 * inside a column, steps follow the height of what feeds them (and the order
	 * of the output they come from), so branches do not cross.
	 */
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
		const columns = new Map<number, GraphNode[]>();
		for (const n of nodes) {
			const d = depth.get(n.id) ?? 0;
			columns.set(d, [...(columns.get(d) ?? []), n]);
		}
		// Each step sits at the mean height of what feeds it, shifted by the output
		// it comes from (first output higher, last lower), so branches get their own
		// lanes; then steps of a column are pushed apart until none overlap.
		const placedY = new Map<string, number>();
		const portShift = (e: GraphEdge) => {
			const src = this.node(e.source);
			const outs = src ? outputsOf(nodeType(src.type), src) : [];
			if (outs.length < 2) return 0;
			return (Math.max(0, outs.indexOf(e.sourcePort || 'main')) - (outs.length - 1) / 2) * LAYOUT.row;
		};
		let roots = 0;
		for (const d of [...columns.keys()].sort((a, b) => a - b)) {
			const col = columns.get(d)!;
			const want = new Map<string, number>();
			for (const n of col) {
				const ins = edges.filter((e) => e.target === n.id && placedY.has(e.source));
				want.set(n.id, ins.length ? ins.reduce((a, e) => a + placedY.get(e.source)! + portShift(e), 0) / ins.length : roots++ * LAYOUT.row);
			}
			col.sort((a, b) => want.get(a.id)! - want.get(b.id)! || a.position.y - b.position.y);
			let last = -Infinity;
			for (const n of col) {
				const y = Math.max(want.get(n.id)!, last + LAYOUT.row);
				last = y;
				placedY.set(n.id, y);
				this.move(n.id, { x: d * LAYOUT.column, y });
			}
		}
		this.graphVersion++;
	}

	private flushMoves() {
		if (!this.pendingMoves.size) return;
		const ops: PatchOp[] = [...this.pendingMoves].map(([id, position]) =>
			id.startsWith('note:') ? { op: 'update_note', id: id.slice(5), position } : { op: 'move_node', id, position }
		);
		this.pendingMoves.clear();
		const before = this.moveStart ?? undefined;
		this.moveStart = null;
		this.patch(ops, before);
	}

	/** Sends the graph on the canvas to the server (auto-save off, or Ctrl+S). */
	save(): Promise<void> {
		this.flushMoves();
		const run = async () => {
			if (!this.unsaved) return;
			this.inflight++;
			this.saving = true;
			try {
				const res = await api.put<{ revision: number; graph: Graph }>(this.path('/graph'), { revision: this.revision, graph: this.snapshot() });
				this.revision = res.revision;
				this.unsaved = false;
				if (this.wf) this.wf.updatedAt = new Date().toISOString();
			} catch (e) {
				toast.error(e instanceof ApiError && e.status === 409 ? t('save.conflict') : e instanceof ApiError ? e.message : t('error.generic'));
			} finally {
				this.saving = false;
				this.inflight--;
			}
		};
		const p = this.queue.then(run, run);
		this.queue = p;
		return p;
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
			if (!autosave.on || this.unsaved) {
				to.push(current);
				this.graph = target;
				this.graphVersion++;
				this.unsaved = true;
				return;
			}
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

	async addNode(
		type: string,
		position?: { x: number; y: number },
		connectFrom?: { source: string; port: string },
		preset?: { params?: Record<string, unknown>; name?: string }
	) {
		const nt = session.nodeTypes.find((n) => n.type === type);
		const params: Record<string, unknown> = {};
		for (const p of nt?.params ?? []) if (p.default !== undefined) params[p.name] = p.default;
		Object.assign(params, preset?.params ?? {});
		// A preset that picks a language also takes that language's starter code.
		for (const p of nt?.params ?? []) {
			const lang = p.languageFrom ? params[p.languageFrom] : undefined;
			if (lang !== undefined && p.languageDefaults?.[String(lang)] !== undefined && !preset?.params?.[p.name])
				params[p.name] = p.languageDefaults[String(lang)];
		}
		if ((type === 'trigger.webhook' || type === 'trigger.git') && !params.path) params.path = crypto.randomUUID().slice(0, 8);
		// A git trigger refuses requests without a secret: start with a strong one.
		if (type === 'trigger.git' && !params.secret) params.secret = crypto.randomUUID().replace(/-/g, '') + crypto.randomUUID().replace(/-/g, '');
		const nid = Math.random().toString(36).slice(2, 10);
		const ops: PatchOp[] = [{ op: 'add_node', id: nid, type, name: preset?.name ?? nt?.displayName ?? type, params, position }];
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

	note(id: string): GraphNote | undefined {
		return this.graph.notes?.find((n) => n.id === id);
	}

	/** Adds a note framing the given steps, or at a position; it opens for writing. */
	async addNote(opts: { position?: { x: number; y: number }; around?: string[] }) {
		this.flushMoves();
		const res = await this.patch([{ op: 'add_note', text: '', ...opts }]);
		const id = res?.created?.['0'];
		if (id) this.editingNote = id;
		return id;
	}

	updateNote(id: string, changes: Omit<PatchOp, 'op' | 'id'>) {
		return this.patch([{ op: 'update_note', id, ...changes }]);
	}

	removeNotes(ids: string[]) {
		if (!ids.length) return;
		return this.patch(ids.map((id) => ({ op: 'remove_note', id })));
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

	/** Runs the draft; check: change nothing and show what would change. */
	async run(startNode?: string, check = false) {
		this.flushMoves();
		await this.save();
		if (this.unsaved) return;
		try {
			this.running = true;
			this.live = {};
			this.early.clear();
			const res = await api.post<{ executionId: string }>(this.path('/run'), { ...(startNode ? { startNode } : {}), ...(check ? { check: true } : {}) });
			this.trackExecution(res.executionId);
		} catch (e) {
			this.running = false;
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	private trackedExecution = '';
	private early = new Set<string>();
	private trackExecution(id: string) {
		this.trackedExecution = id;
		if (this.early.has(id)) this.finished(id);
		this.early.clear();
	}
	private finished(id: string) {
		this.running = false;
		this.showExecution(id).then((ex) => {
			if (ex.status === 'error' && ex.error && ex.mode === 'manual' && !ex.check) toast.error(ex.error);
		});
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
		await this.save();
		if (this.unsaved) return;
		try {
			const res = await api.post<{ version: { number: number }; workflow: Workflow }>(this.path('/publish'), {});
			if (this.wf) {
				this.wf.publishedVersionId = res.workflow.publishedVersionId;
				this.wf.active = res.workflow.active;
			}
			this.publishedRevision = res.workflow.publishedRevision;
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

	/** Sends a message. With replaceFrom (the id of an earlier message of
	 *  the person) that message and what followed leave the conversation
	 *  first: an edited message, or an answer asked for again. */
	async send(text: string, replaceFrom = '') {
		// The assistant edits the saved draft: give it what is on the canvas.
		await this.save();
		this.agentError = '';
		this.agentWhy = '';
		localStorage.setItem('capivaraflow.mode', this.mode);
		try {
			const msg = await api.post<ChatMessage>(this.path('/conversation/messages'), {
				text, mode: this.mode, providerId: this.providerId, model: this.model, effort: this.effort,
				subagents: this.subagentModels, ...(replaceFrom ? { replaceFrom } : {})
			});
			if (replaceFrom) {
				const i = this.messages.findIndex((m) => m.id === replaceFrom);
				if (i >= 0) this.messages = this.messages.slice(0, i);
			}
			this.addMessage(normalize(msg));
			this.busy = true;
		} catch (e) {
			this.agentError = e instanceof ApiError ? e.message : t('error.generic');
		}
	}

	stopAgent() {
		return api.post(this.path('/conversation/stop'));
	}

	async loadContext() {
		const q = new URLSearchParams({ providerId: this.providerId, model: this.model });
		try {
			this.context = (await api.get<ContextInfo | undefined>(this.path('/conversation/context?' + q))) ?? null;
		} catch {
			this.context = null;
		}
	}

	/** Summarises the older messages for the model; focus says what to keep. */
	async compact(focus = '') {
		this.agentError = '';
		this.agentWhy = '';
		try {
			await api.post(this.path('/conversation/compact'), {
				focus, providerId: this.providerId, model: this.model, effort: this.effort
			});
			this.busy = true;
			this.compacting = true;
		} catch (e) {
			this.agentError = e instanceof ApiError ? e.message : t('error.generic');
		}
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
				// Someone else (the assistant, a teammate) saved while changes
				// here were waiting: theirs is shown, ours stays one undo away.
				if (!this.inflight && this.unsaved) {
					this.unsaved = false;
					toast.info(t('save.replaced'));
				}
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
				if (this.wf) Object.assign(this.wf, { name: d.name, description: d.description, errorWorkflowId: d.errorWorkflowId ?? '' });
				break;
			case 'workflow.published':
				if (this.wf) {
					this.wf.publishedVersionId = d.version?.id ?? this.wf.publishedVersionId;
					if (typeof d.revision === 'number') this.publishedRevision = d.revision;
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
				if (d.executionId === this.trackedExecution) this.finished(d.executionId);
				// A run that fails at once can end before the answer that names it.
				else if (this.running) this.early.add(d.executionId);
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
			case 'agent.compacting':
				this.compacting = true;
				break;
			case 'agent.retry':
				this.retry = { reason: d.reason, attempt: d.attempt, max: d.max, until: Date.now() + (d.seconds ?? 0) * 1000 };
				break;
			case 'agent.delta':
				this.retry = null;
				this.streamText += d.text;
				break;
			case 'agent.thinking':
				this.retry = null;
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
			{
				this.retry = null;
				const m = normalize(d);
				this.addMessage(m);
				if (m.parts.some((p) => p.type === 'summary')) this.compacting = false;
			}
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
				this.retry = null;
				this.busy = false;
				this.compacting = false;
				this.streamText = '';
				this.thinking = '';
				this.tools = [];
				this.pending = [];
				this.agentWhy = d.error ? (d.reason ?? '') : '';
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
