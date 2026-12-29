// One conversation with the assistant: its messages, what the assistant is
// doing now, the model chosen, and the calls that change it. A workflow's
// editor has one (about that workflow); the workspace assistant, opened from
// any other screen, has its own. Live agent.* events come from whoever owns
// the event stream (the editor's, or the dock's) through onEvent.
import { toast } from 'svelte-sonner';
import { api, ApiError } from '#lib/api.js';
import { session, wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import type {
	AgentEffort, AgentMode, ChatMessage, ContextInfo, Interaction, Part, SubagentRecord
} from '#lib/types.js';
import { timezone } from '#lib/data/days.js';
import { inOrder } from './order.js';

export interface ToolActivity {
	id: string; name: string; status: 'preparing' | 'running' | 'done' | 'error';
	/** how far a long call is, and what it did last (write_site) */
	done?: number; total?: number; about?: string;
}

/** The screen a message to the workspace assistant is written from. */
export interface PageContext { kind: string; id?: string; name?: string; path?: string }

export interface ChatHooks {
	/** runs before a message is sent (the editor saves the canvas first) */
	beforeSend?: () => Promise<void>;
	/** the screen the person is on, sent with each message */
	page?: () => PageContext | undefined;
}

export class Chat {
	messages = $state<ChatMessage[]>([]);
	busy = $state(false);
	streamText = $state('');
	thinking = $state('');
	tools = $state<ToolActivity[]>([]);
	pending = $state<Interaction[]>([]);
	agentError = $state('');
	// Why the last turn failed, in a word (quota, auth…), when the server knows.
	agentWhy = $state('');
	mode = $state<AgentMode>((localStorage.getItem('capivaraflow.mode') as AgentMode) || 'auto');
	providerId = $state(localStorage.getItem('capivaraflow.provider') || '');
	model = $state(localStorage.getItem('capivaraflow.model') || '');
	effort = $state<AgentEffort>((localStorage.getItem('capivaraflow.effort') as AgentEffort) || '');
	// How full the model's context window is (null: unknown or no provider).
	context = $state<ContextInfo | null>(null);
	// A provider asked to wait (rate limit, overload): when it tries again.
	retry = $state<{ reason: string; attempt: number; max: number; until: number } | null>(null);
	// Older messages are being summarised for the model.
	compacting = $state(false);
	// The message is written; the assistant looks over its work before it ends.
	checking = $state(false);
	// The model of each subagent role; empty uses the assistant's.
	subagentModels = $state<Record<string, { providerId: string; model: string }>>(
		JSON.parse(localStorage.getItem('capivaraflow.subagents') || '{}')
	);
	// Subagents of the running turn, by the call that started them.
	subagents = $state<Record<string, SubagentRecord>>({});
	// Assistant messages that arrived while this page was open keep revealing
	// their text from where the live stream had got to (StreamingText).
	fresh = new Map<string, number>();
	streamShown = 0;

	/** base: the conversation's address under the workspace, e.g.
	 *  /workflows/ID or /assistant. */
	constructor(
		private base: string,
		private hooks: ChatHooks = {}
	) {}

	path(p = '') {
		return wsPath(`${this.base}${p}`);
	}

	async load() {
		const res = await api.get<{ messages: ChatMessage[]; busy: boolean; pending: Interaction[] }>(this.path('/conversation'));
		this.messages = res.messages.map(normalize);
		this.busy = res.busy;
		this.pending = res.pending ?? [];
	}

	/** Catches up with the server after this page may have missed events
	 *  (the connection dropped, the phone slept): the steps saved meanwhile
	 *  appear, and a turn that ended is no longer shown as working, with
	 *  its error when it failed. */
	async resync() {
		const res = await api
			.get<{ messages: ChatMessage[]; busy: boolean; pending: Interaction[]; lastError?: string }>(this.path('/conversation'))
			.catch(() => null);
		if (!res) return;
		if (res.messages.length !== this.messages.length) this.messages = res.messages.map(normalize);
		this.pending = res.pending ?? [];
		if (this.busy && !res.busy) {
			this.busy = false;
			this.retry = null;
			this.compacting = false;
			this.checking = false;
			this.streamText = '';
			this.thinking = '';
			this.tools = [];
			this.agentWhy = '';
			if (res.lastError) this.agentError = res.lastError;
		} else if (!this.busy && res.busy) this.busy = true;
	}

	/** While a turn runs, checks with the server now and then, and when the
	 *  page comes back into view, so a missed "finished" never leaves the
	 *  panel working forever. Returns the function that stops it. */
	follow(every = 20000) {
		const check = () => {
			if (this.busy && document.visibilityState === 'visible') void this.resync();
		};
		const timer = setInterval(check, every);
		document.addEventListener('visibilitychange', check);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', check);
		};
	}

	/** Sends a message. With replaceFrom (the id of an earlier message of
	 *  the person) that message and what followed leave the conversation
	 *  first: an edited message, or an answer asked for again. */
	async send(text: string, replaceFrom = '') {
		await this.hooks.beforeSend?.();
		this.agentError = '';
		this.agentWhy = '';
		localStorage.setItem('capivaraflow.mode', this.mode);
		this.dropMissingProviders(session.providers.map((p) => p.id));
		// Busy before the request: a turn that fails at once can publish
		// agent.finished before this answer arrives, and setting busy after
		// it would leave the panel working forever.
		this.busy = true;
		// What leaves the conversation is what it had until now: the new
		// answer may begin to arrive before the reply to this request.
		const from = replaceFrom ? this.messages.findIndex((m) => m.id === replaceFrom) : -1;
		const gone = new Set(from < 0 ? [] : this.messages.slice(from).map((m) => m.id));
		try {
			const page = this.hooks.page?.();
			const msg = await api.post<ChatMessage>(this.path('/conversation/messages'), {
				text, mode: this.mode, providerId: this.providerId, model: this.model, effort: this.effort,
				subagents: this.subagentModels, timezone: timezone(), ...(replaceFrom ? { replaceFrom } : {}), ...(page ? { page } : {})
			});
			if (gone.size) this.messages = this.messages.filter((m) => !gone.has(m.id));
			this.addMessage(normalize(msg));
		} catch (e) {
			this.busy = false;
			this.agentError = e instanceof ApiError ? e.message : t('error.generic');
		}
	}

	/** Stops the turn. When the server has no turn running (it ended while
	 *  this page missed the news), no "finished" event will come: the page
	 *  asks the server whether it is still busy instead of waiting. */
	async stopAgent() {
		await api.post(this.path('/conversation/stop')).catch(() => {});
		await new Promise((r) => setTimeout(r, 1200));
		if (!this.busy) return;
		const res = await api.get<{ busy: boolean }>(this.path('/conversation')).catch(() => null);
		if (res && !res.busy) {
			this.busy = false;
			this.streamText = '';
			this.thinking = '';
			this.tools = [];
		}
	}

	/** Forgets a remembered provider (or subagent provider) the workspace no
	 *  longer has, e.g. one saved by this browser for another server: the
	 *  workspace's default is used instead. */
	dropMissingProviders(ids: string[]) {
		if (this.providerId && !ids.includes(this.providerId)) {
			this.providerId = '';
			this.model = '';
			localStorage.removeItem('capivaraflow.provider');
			localStorage.removeItem('capivaraflow.model');
		}
		const subs = Object.fromEntries(
			Object.entries(this.subagentModels).filter(([, v]) => ids.includes(v.providerId))
		);
		if (Object.keys(subs).length !== Object.keys(this.subagentModels).length) {
			this.subagentModels = subs;
			localStorage.setItem('capivaraflow.subagents', JSON.stringify(subs));
		}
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
		// Busy first, for the same reason as in send.
		this.busy = true;
		this.compacting = true;
		try {
			await api.post(this.path('/conversation/compact'), {
				focus, providerId: this.providerId, model: this.model, effort: this.effort
			});
		} catch (e) {
			this.busy = false;
			this.compacting = false;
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

	private addMessage(m: ChatMessage) {
		if (this.messages.some((x) => x.id === m.id)) return;
		this.messages = inOrder(this.messages, m);
	}

	/** Applies a live event; false when it is not the assistant's. */
	onEvent(ev: { type: string; data: any }): boolean {
		const d = ev.data ?? {};
		switch (ev.type) {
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
				return true;
			}
			case 'agent.started':
				this.streamShown = 0;
				this.subagents = {};
				this.checking = false;
				this.busy = true;
				this.streamText = '';
				this.thinking = '';
				this.tools = [];
				return true;
			case 'agent.checking':
				this.checking = true;
				return true;
			case 'agent.compacting':
				this.compacting = true;
				return true;
			case 'agent.retry':
				// A stalled answer is asked again from its start: what was
				// shown of it goes, or the new answer would follow the old half.
				if (d.reason === 'stalled') {
					this.streamText = '';
					this.thinking = '';
				}
				this.retry = { reason: d.reason, attempt: d.attempt, max: d.max, until: Date.now() + (d.seconds ?? 0) * 1000 };
				return true;
			case 'agent.delta':
				this.retry = null;
				this.streamText += d.text;
				return true;
			case 'agent.thinking':
				this.retry = null;
				this.thinking += d.text;
				return true;
			case 'agent.tool': {
				this.checking = false;
				this.retry = null; // a tool that asks a model may have waited for it
				const list = [...this.tools];
				const i = list.findIndex((x) => (d.id && x.id === d.id) || (!x.id && x.name === d.name));
				const item = { id: d.id ?? '', name: d.name, status: d.status, done: d.done, total: d.total, about: d.about };
				if (i >= 0) list[i] = item;
				else list.push(item);
				this.tools = list;
				return true;
			}
			case 'agent.message': {
				if (d.role === 'assistant' && d.id) this.fresh.set(d.id, this.streamShown);
				this.retry = null;
				const m = normalize(d);
				this.addMessage(m);
				if (m.parts.some((p) => p.type === 'summary')) this.compacting = false;
				if (d.role === 'assistant') {
					this.checking = false;
					this.streamShown = 0;
					this.streamText = '';
					this.thinking = '';
				}
				return true;
			}
			case 'agent.interaction':
				if (!this.pending.some((p) => p.id === d.id)) this.pending = [...this.pending, d];
				return true;
			case 'agent.interaction.resolved':
				this.pending = this.pending.filter((p) => p.id !== d.id);
				return true;
			case 'agent.finished':
				this.retry = null;
				this.busy = false;
				this.compacting = false;
				this.checking = false;
				this.streamText = '';
				this.thinking = '';
				this.tools = [];
				this.pending = [];
				this.agentWhy = d.error ? (d.reason ?? '') : '';
				if (d.error) this.agentError = d.error;
				else if (d.stopped) this.agentError = t('Agent stopped');
				return true;
		}
		return false;
	}
}

export function normalize(m: any): ChatMessage {
	let parts: Part[] = m.parts;
	if (typeof parts === 'string') parts = JSON.parse(parts);
	return { ...m, parts: parts ?? [] };
}
