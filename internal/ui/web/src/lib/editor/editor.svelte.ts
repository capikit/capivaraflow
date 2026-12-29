// Editor state for one workflow: the graph, live execution data and the
// assistant conversation, all kept in sync with the server over SSE.
import { toast } from 'svelte-sonner';
import { api, ApiError, subscribe } from '#lib/api.js';
import { session, wsPath } from '#lib/session.svelte.js';
import { outputsOf } from '#lib/node-meta.js';
import { t } from '#lib/i18n/index.svelte.js';
import { autosave } from '#lib/autosave.svelte.js';
import { Chat } from '#lib/assistant/chat.svelte.js';
import { declaredKind } from '#lib/infra/declared.js';
import type { Outcome } from '#lib/infra/kinds.js';
import { SECRET_MARK } from '#lib/types.js';
import type {
	Execution, ExecStatus, Graph, GraphNode, GraphNote, NodeRun, Workflow
} from '#lib/types.js';
import type { ConnectFrom } from './context';

export interface PatchOp {
	op: 'add_node' | 'update_node' | 'remove_node' | 'connect' | 'disconnect' | 'move_node' | 'add_note' | 'update_note' | 'remove_note' | 'arrange';
	text?: string; width?: number; height?: number; color?: string; around?: string[];
	id?: string; type?: string; name?: string; params?: Record<string, unknown>; position?: { x: number; y: number };
	disabled?: boolean; retryOnFail?: number; continueOnFail?: boolean; notes?: string; credential?: string; pinnedData?: Record<string, unknown>[];
	replaceParams?: boolean; source?: string; sourcePort?: string; target?: string; targetPort?: string;
}

export type { ToolActivity } from '#lib/assistant/chat.svelte.js';

/** Canvas grid shared with the server's layout (domain.LayoutColumn/Row), for "add a step after". */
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

	// The assistant's conversation about this workflow.
	chat: Chat;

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

	constructor(public id: string) {
		// The assistant edits the saved draft: give it what is on the canvas.
		this.chat = new Chat(`/workflows/${id}`, { beforeSend: () => this.save() });
	}

	path(p = '') {
		return wsPath(`/workflows/${this.id}${p}`);
	}

	async load() {
		const wf = await api.get<Workflow>(this.path());
		this.setWorkflow(wf);
		this.restoreHistory();
		const stop = subscribe(
			this.path('/events'),
			(ev) => this.onEvent(ev),
			() => {
				void this.chat.resync();
				// The run may have gone on, or ended, while nothing arrived.
				if (this.running || this.execution?.id === this.trackedExecution) this.followed();
			}
		);
		const unfollow = this.chat.follow();
		this.unsub = () => {
			stop();
			unfollow();
		};
		await this.chat.load();
		// Show the latest run on the canvas so results survive a reload.
		const last = await api.get<{ id: string; status: string }[]>(wsPath(`/executions?workflowId=${this.id}&limit=1`)).catch(() => []);
		if (last[0] && !this.execution) {
			// One at work holds the Test button, as when it was started here. A
			// paused one may wait for days: it is followed, and leaves it free.
			if (last[0].status === 'running' || last[0].status === 'queued') {
				this.trackedExecution = last[0].id;
				this.running = true;
			}
			await this.showExecution(last[0].id);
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
	 * Lays the whole graph out. The server does it (the "arrange" patch op),
	 * with the same layered layout it uses for steps added without a place:
	 * left to right by layers, branches stacked, long flows wrapped into rows
	 * and notes fitted around the steps they frame.
	 */
	tidy() {
		this.flushMoves();
		return this.patch([{ op: 'arrange' }]);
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

	/** A copy of a step beside it, connected to nothing. */
	duplicate(id: string) {
		const n = this.node(id);
		if (!n) return;
		// A saved secret comes as the mark, which only keeps a step's own
		// value: the copy starts without it.
		const params = structuredClone($state.snapshot(n.params ?? {})) as Record<string, unknown>;
		for (const [k, v] of Object.entries(params)) if (v === SECRET_MARK) delete params[k];
		return this.patch([{ op: 'add_node', id: Math.random().toString(36).slice(2, 10), type: n.type, name: `${n.name} (${t('copy')})`,
			params, credential: n.credential, position: { x: (n.position?.x ?? 0) + 40, y: (n.position?.y ?? 0) + 60 } }]);
	}

	async addNode(
		type: string,
		position?: { x: number; y: number },
		connectFrom?: ConnectFrom,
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
		if (connectFrom) {
			ops.push({ op: 'connect', source: connectFrom.source, sourcePort: connectFrom.port, target: nid });
			const { into } = connectFrom;
			const out = outputsOf(nt, { type, params } as GraphNode)[0];
			if (into && out) {
				// In the middle of a line: what went to the next step now goes through this one.
				ops.push({ op: 'disconnect', source: connectFrom.source, sourcePort: connectFrom.port, target: into.target, targetPort: into.port });
				ops.push({ op: 'connect', source: nid, sourcePort: out, target: into.target, targetPort: into.port });
				const from = this.node(connectFrom.source)?.position;
				const to = this.node(into.target)?.position;
				if (from && to && to.x > from.x) {
					ops[0].position = { x: from.x + LAYOUT.column, y: to.y };
					// Makes room: what comes next moves one column to the right.
					if (to.x < from.x + 2 * LAYOUT.column)
						for (const n of this.graph.nodes)
							if (n.position.x >= to.x) ops.push({ op: 'move_node', id: n.id, position: { x: n.position.x + LAYOUT.column, y: n.position.y } });
				}
			}
		}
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
	/** startNode: begin there. upTo: stop after that step. data: what the workflow starts with. */
	async run(startNode?: string, check = false, more: { upTo?: string; data?: Record<string, unknown> } = {}) {
		this.flushMoves();
		await this.save();
		if (this.unsaved) return;
		try {
			this.running = true;
			this.trackedExecution = ''; // the next one to be queued
			this.live = {};
			this.early.clear();
			const res = await api.post<{ executionId: string }>(this.path('/run'), {
				...(startNode ? { startNode } : {}),
				...(check ? { check: true } : {}),
				...(more.upTo ? { upTo: more.upTo } : {}),
				...(more.data ? { triggerData: more.data } : {})
			});
			this.trackExecution(res.executionId);
		} catch (e) {
			this.running = false;
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	private trackedExecution = $state('');
	private early = new Set<string>();
	private trackExecution(id: string) {
		this.trackedExecution = id;
		if (this.early.has(id)) this.finished(id);
		this.early.clear();
	}
	private finished(id: string) {
		this.running = false;
		this.showExecution(id).then((ex) => {
			if (ex.status === 'error' && ex.error && !ex.versionId && ex.mode !== 'agent' && !ex.check) toast.error(ex.error);
		});
	}

	private followed() {
		if (this.trackedExecution) void this.showExecution(this.trackedExecution).catch(() => {});
	}

	/** Shows a run on the canvas. One that has not ended is followed as it
	 *  goes on, unless another one is at work here. */
	async showExecution(id: string): Promise<Execution> {
		// What a followed run tells while it is being read is newer than what
		// is read, and stays over it.
		const followed = id === this.trackedExecution;
		if (!followed) this.live = {};
		const ex = await api.get<Execution>(wsPath(`/executions/${id}`));
		const going = ['queued', 'running', 'waiting'].includes(ex.status);
		if (going && !followed && !this.running) {
			this.trackedExecution = id;
			return this.showExecution(id);
		}
		this.execution = ex;
		const runs: Record<string, NodeRun> = {};
		for (const r of ex.nodeRuns ?? []) runs[r.nodeId] = r;
		this.runs = runs;
		if (!going) {
			this.live = {};
			if (followed) this.running = false;
		}
		return ex;
	}

	/** How a step stands in the run shown: what the run just told, else what
	 *  was read of it. A run that begins hides what the one before it left. */
	statusOf(id: string): ExecStatus | undefined {
		const stale = this.running && this.execution?.id !== this.trackedExecution;
		return this.live[id]?.status ?? (stale ? undefined : this.runs[id]?.status);
	}

	/** The run in which a step is paused now; '' when it is in none. */
	pausedIn(id: string): string {
		if (this.statusOf(id) !== 'waiting') return '';
		return this.live[id] ? this.trackedExecution : (this.execution?.id ?? '');
	}

	async stopExecution() {
		if (this.trackedExecution) await api.post(wsPath(`/executions/${this.trackedExecution}/stop`));
	}

	// --- publishing ------------------------------------------------------------

	/** What publishing changes in the infrastructure, asked before it. */
	infraPlan = $state<Outcome[] | null>(null);
	publishing = $state(false);

	async publish() {
		this.flushMoves();
		await this.save();
		if (this.unsaved) return;
		// Published before: a step taken out since may have declared something.
		const declares = (n: { type: string; disabled?: boolean }) => !n.disabled && (n.type.startsWith('run.') || !!declaredKind(n.type));
		if (this.wf?.publishedVersionId || this.graph.nodes.some(declares)) {
			try {
				const plan = await api.post<{ results: Outcome[] }>(this.path('/infra/plan'), {});
				if (plan.results.some((o) => o.action !== 'unchanged')) {
					this.infraPlan = plan.results;
					return;
				}
			} catch (e) {
				toast.error(e instanceof ApiError ? e.message : t('error.generic'));
				return;
			}
		}
		await this.publishNow();
	}

	/** turnOff: containers with no step any more, to turn off instead of leaving on. */
	async publishNow(turnOff: string[] = []) {
		this.publishing = true;
		try {
			const res = await api.post<{ version: { number: number }; workflow: Workflow }>(this.path('/publish'), turnOff.length ? { turnOff } : {});
			const wasOn = !!this.wf?.active;
			if (this.wf) {
				this.wf.publishedVersionId = res.workflow.publishedVersionId;
				this.wf.active = res.workflow.active;
			}
			this.publishedRevision = res.workflow.publishedRevision;
			toast.success(t(res.workflow.active && !wasOn ? 'published.on.toast' : 'published.toast', { n: res.version.number }));
			this.infraPlan = null;
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		} finally {
			this.publishing = false;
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
			case 'execution.started': {
				// Somebody filled in the form of the draft, or called its test address.
				const sent = d.draft && (d.mode === 'form' || d.mode === 'webhook');
				if (d.mode === 'manual' || d.mode === 'agent' || sent) {
					if (!this.trackedExecution || d.mode === 'agent' || (sent && !this.running)) this.trackedExecution = d.executionId;
					if (d.executionId === this.trackedExecution) {
						this.running = true;
						if (ev.type === 'execution.queued') this.live = {};
					}
				}
				break;
			}
			case 'node.started':
				if (d.executionId === this.trackedExecution) this.live = { ...this.live, [d.nodeId]: { status: 'running' } };
				break;
			case 'node.status': // paused, or going on again
				if (d.executionId === this.trackedExecution) this.live = { ...this.live, [d.nodeId]: { status: d.status } };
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
			case 'agent.execution':
				this.trackedExecution = d.executionId;
				this.running = true;
				this.live = {};
				break;
			default:
				this.chat.onEvent(ev);
		}
	}

	private expireTouches() {
		const cutoff = Date.now() - 2400;
		this.touched = Object.fromEntries(Object.entries(this.touched).filter(([, v]) => v > cutoff));
		this.agentEdges = Object.fromEntries(Object.entries(this.agentEdges).filter(([, v]) => v > cutoff));
	}
}
