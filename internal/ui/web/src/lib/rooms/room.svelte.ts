// The state of one open agent room: its agents, messages, decisions and
// tasks, kept live from the room's event stream. Everything runs on the
// server: this page only reads and asks; closing it stops nothing.
import { api, ApiError, subscribe } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import type {
	Interaction,
	Room,
	RoomMessage,
	RoomParticipant,
	RoomProvider,
	RoomTask,
	RoomView
} from '#lib/types.js';

export interface Person {
	id: string;
	name: string;
}

export class RoomState {
	id: string;
	room = $state<Room | null>(null);
	participants = $state<RoomParticipant[]>([]);
	messages = $state<RoomMessage[]>([]);
	tasks = $state<RoomTask[]>([]);
	providers = $state<RoomProvider[]>([]);
	pending = $state<(Interaction & { onlyBy?: string })[]>([]);
	people = $state<Person[]>([]);
	busy = $state(false);
	canPost = $state(false);
	canManage = $state(false);
	hasMore = $state(false);
	missing = $state(false);
	/** Text streamed so far for answers still being written, by message id. */
	live = $state<Record<string, string>>({});
	private stop?: () => void;

	constructor(id: string) {
		this.id = id;
	}

	path(p = '') {
		return wsPath(`/rooms/${this.id}${p}`);
	}

	get decisions() {
		return this.messages.filter((m) => m.decision);
	}

	/** Providers of the room's agents that nobody confirmed yet. */
	get unconfirmed(): RoomProvider[] {
		const ack = new Set(this.room?.acknowledged ?? []);
		return this.providers.filter((p) => !ack.has(p.id));
	}

	async load() {
		try {
			const [view, page, members] = await Promise.all([
				api.get<RoomView>(this.path()),
				api.get<{ messages: RoomMessage[]; hasMore: boolean }>(this.path('/messages?limit=100')),
				api.get<{ userId: string; user?: { name: string } }[]>(wsPath('/members')).catch(() => [])
			]);
			this.apply(view);
			this.messages = page.messages;
			this.hasMore = page.hasMore;
			this.people = members
				.filter((m) => m.user)
				.map((m) => ({ id: m.userId, name: m.user!.name }));
		} catch (e) {
			if (e instanceof ApiError && e.status === 404) this.missing = true;
			else throw e;
		}
	}

	private apply(v: RoomView) {
		this.room = v.room;
		this.participants = v.participants;
		this.tasks = v.tasks;
		this.providers = v.providers;
		this.pending = v.pending;
		this.busy = v.busy;
		this.canPost = v.canPost;
		this.canManage = v.canManage;
	}

	/** Reloads what is not a message (agents, tasks, providers). */
	async refresh() {
		const v = await api.get<RoomView>(this.path()).catch(() => null);
		if (v) this.apply(v);
	}

	async older() {
		const first = this.messages[0];
		if (!first) return;
		const page = await api.get<{ messages: RoomMessage[]; hasMore: boolean }>(
			this.path(`/messages?limit=100&before=${first.seq}`)
		);
		this.messages = [...page.messages, ...this.messages];
		this.hasMore = page.hasMore;
	}

	connect() {
		this.stop?.();
		this.stop = subscribe(this.path('/events'), (ev) => this.on(ev.type, ev.data));
	}

	close() {
		this.stop?.();
		this.stop = undefined;
	}

	private upsert(m: RoomMessage) {
		const i = this.messages.findIndex((x) => x.id === m.id);
		if (i >= 0) this.messages[i] = m;
		else {
			const list = [...this.messages, m];
			list.sort((a, b) => a.seq - b.seq);
			this.messages = list;
		}
		if (m.state !== 'thinking' && this.live[m.id] !== undefined) {
			const { [m.id]: _, ...rest } = this.live;
			this.live = rest;
		}
	}

	private on(type: string, d: any) {
		switch (type) {
			case 'room.message':
				this.upsert(d as RoomMessage);
				break;
			case 'room.delta':
				this.live = { ...this.live, [d.messageId]: (this.live[d.messageId] ?? '') + d.text };
				break;
			case 'room.round':
				this.busy = !!d.running;
				break;
			case 'room.updated':
				this.room = d as Room;
				break;
			case 'room.participants':
				this.refresh();
				break;
			case 'room.task': {
				const t = d as RoomTask;
				const i = this.tasks.findIndex((x) => x.id === t.id);
				if (i >= 0) this.tasks[i] = t;
				else this.tasks = [...this.tasks, t];
				if (t.state !== 'running')
					this.pending = this.pending.filter((p) => p.conversationId !== t.conversationId);
				break;
			}
			case 'room.deleted':
				this.missing = true;
				break;
			case 'agent.interaction':
				if (!this.pending.some((p) => p.id === d.id)) this.pending = [...this.pending, d];
				break;
			case 'agent.interaction.resolved':
				this.pending = this.pending.filter((p) => p.id !== d.id);
				break;
		}
	}
}
