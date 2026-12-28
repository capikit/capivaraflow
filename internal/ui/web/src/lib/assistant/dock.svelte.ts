// The assistant dock: the round button in the corner of every screen and
// the side panel it opens, with the assistant or the rooms. In a workflow's
// editor the panel shows that workflow's conversation (the editor hands it
// over with useEditor); everywhere else, the person's conversation with the
// workspace assistant, which knows the screen it is opened from.
import { untrack } from 'svelte';
import { page } from '$app/state';
import { subscribe } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import { Chat, type PageContext } from './chat.svelte.js';

export type DockView = 'assistant' | 'room';

const WIDTH_KEY = 'capivaraflow.dock.width';
const OPEN_KEY = 'capivaraflow.dock.open';

function stored(key: string) {
	try {
		return localStorage.getItem(key);
	} catch {
		return null;
	}
}
function store(key: string, v: string) {
	try {
		localStorage.setItem(key, v);
	} catch {
		/* private mode: kept for this visit */
	}
}

/** What a screen is, from its address and title: "this app" for the assistant. */
export function pageContext(): PageContext {
	const url = page.url;
	const [first = '', second = ''] = url.pathname.split('/').filter(Boolean);
	const kinds: Record<string, string> = {
		'': 'automations', apps: 'app', data: 'table', infra: 'infrastructure', credentials: 'connections',
		executions: 'execution history', project: 'project', rooms: 'rooms', settings: 'settings'
	};
	let kind = kinds[first] ?? first;
	let id = '';
	if (first === 'apps') {
		if (second) id = decodeURIComponent(second);
		else kind = 'apps';
	} else if (first === 'data') {
		id = url.searchParams.get('table') ?? '';
		if (!id) kind = 'tables';
	} else if (first === 'project' || first === 'rooms') id = second;
	// Pages title themselves "Name · capivaraflow".
	const name = typeof document === 'undefined' ? '' : document.title.split(' · ')[0];
	return { kind, id: id || undefined, name: name && name !== 'capivaraflow' ? name : undefined, path: url.pathname + url.search };
}

class Dock {
	open = $state(stored(OPEN_KEY) === '1');
	view = $state<DockView>('assistant');
	width = $state(Math.min(640, Math.max(320, Number(stored(WIDTH_KEY)) || 400)));
	// The open workflow's conversation, while its editor is on screen.
	editor = $state<{ chat: Chat; workflowId: string } | null>(null);
	// The workspace assistant's conversation, made the first time it is shown.
	workspace = $state<{ ws: string; chat: Chat } | null>(null);
	// Counts the changes the workspace assistant saved (a workflow, an app, a
	// table, infrastructure): screens that show them load again (onAssistantChange).
	changes = $state(0);
	// Counts the messages it worked on: what it changes about one is one change.
	turns = 0;
	// On a phone, how high the button goes over what a screen has at its bottom
	// (a panel, the message box of a room): a CSS length, where var(--lift) is
	// its own place; '' leaves it there.
	above = $state('');
	// The tour's step about the dock lights the button up.
	spotlight = $state(false);
	private unsub: (() => void) | null = null;

	/** The conversation the panel shows now. */
	get chat(): Chat | null {
		return this.editor?.chat ?? this.workspace?.chat ?? null;
	}
	get workflowId() {
		return this.editor?.workflowId ?? '';
	}
	/** The assistant is working, in the conversation shown here. */
	get busy() {
		return !!this.chat?.busy;
	}
	/** The assistant stopped to ask something: nothing happens until someone answers. */
	get waiting() {
		return !!this.chat?.pending.length;
	}

	/** Makes sure the workspace assistant's conversation is loaded and live
	 *  for workspace ws (another workspace starts another conversation). */
	connect(ws: string) {
		if (!ws || this.workspace?.ws === ws) return;
		this.unsub?.();
		const chat = new Chat('/assistant', { page: pageContext });
		this.workspace = { ws, chat };
		const stop = subscribe(
			wsPath('/assistant/events'),
			(ev) => {
				chat.onEvent(ev);
				if (ev.type === 'agent.started') this.turns++;
				if (ev.type === 'agent.tool' && ev.data?.status === 'done' && SAVES.has(ev.data?.name)) this.changes++;
			},
			() => void chat.resync()
		);
		const unfollow = chat.follow();
		this.unsub = () => {
			stop();
			unfollow();
		};
		chat.load().catch(() => {});
	}

	/** The editor of a workflow lends its conversation while it is open. */
	useEditor(chat: Chat, workflowId: string) {
		this.editor = { chat, workflowId };
		return () => {
			if (this.editor?.chat === chat) this.editor = null;
		};
	}

	show(view: DockView = this.view) {
		this.view = view;
		this.open = true;
		store(OPEN_KEY, '1');
	}
	hide() {
		this.open = false;
		store(OPEN_KEY, '0');
	}
	resize(w: number) {
		this.width = Math.round(Math.min(Math.max(w, 320), Math.min(720, window.innerWidth * 0.6)));
		store(WIDTH_KEY, String(this.width));
	}
}

export const dock = new Dock();

// The workspace assistant's tools that save something a screen shows.
const SAVES = new Set([
	'save_app', 'save_app_page', 'write_site', 'create_table', 'edit_table', 'create_project',
	'create_workflow', 'apply_patch', 'set_workflow_info', 'run_workflow',
	'create_infra', 'edit_infra', 'delete_infra', 'apply_infra', 'infra_action', 'container_action'
]);

/** Calls fn each time the workspace assistant saves a change, so a screen
 *  shows it at once. Call it while a component starts. */
export function onAssistantChange(fn: () => void) {
	let seen = untrack(() => dock.changes);
	$effect(() => {
		const n = dock.changes;
		if (n === seen) return;
		seen = n;
		untrack(fn);
	});
}
