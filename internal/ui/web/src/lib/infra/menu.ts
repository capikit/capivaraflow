import type { Component } from 'svelte';
import {
	CircleCheck,
	FlaskConical,
	FolderOpen,
	History,
	Link,
	ListChecks,
	ListOrdered,
	Pause,
	Play,
	Radio,
	RotateCw,
	ScrollText,
	Square,
	SquareChevronRight,
	SquareTerminal,
	Tag,
	Undo2,
	Unlink,
	Zap
} from '@lucide/svelte';
import type { KindAction, Resource } from './kinds.js';

// A resource's actions as a menu: grouped by what they are for, each with
// its own icon, and only those that fit its state (no Start while it runs,
// no Resume unless it is paused).

// 'advanced' holds what few people need often; the menu shows it as a
// submenu so the rest stays short.
export type Group = 'see' | 'operate' | 'change' | 'workflow' | 'advanced';
export const groupOrder: Group[] = ['see', 'operate', 'change', 'workflow', 'advanced'];

const groupOf: Record<string, Group> = {
	logs: 'see',
	events: 'see',
	revisions: 'see',
	runs: 'see',
	check: 'see',
	request: 'advanced',
	files: 'see',
	shell: 'operate',
	exec: 'advanced',
	run: 'operate',
	start: 'operate',
	stop: 'operate',
	restart: 'operate',
	pause: 'operate',
	resume: 'operate',
	signal: 'advanced',
	tag: 'operate',
	rollback: 'change',
	attach: 'workflow',
	detach: 'workflow'
};
export const actionGroup = (name: string): Group => groupOf[name] ?? 'operate';

const icons: Record<string, Component> = {
	logs: ScrollText,
	events: History,
	revisions: ListOrdered,
	runs: ListChecks,
	check: CircleCheck,
	request: FlaskConical,
	files: FolderOpen,
	shell: SquareTerminal,
	exec: SquareChevronRight,
	run: Play,
	start: Play,
	stop: Square,
	restart: RotateCw,
	pause: Pause,
	resume: Play,
	signal: Radio,
	tag: Tag,
	rollback: Undo2,
	attach: Link,
	detach: Unlink
};
export const actionIcon = (name: string): Component => icons[name] ?? Zap;

// The most used actions of each kind, shown as buttons in a list's row.
const quick: Record<string, string[]> = {
	container: ['logs', 'shell'],
	job: ['run', 'logs'],
	build: ['run', 'logs'],
	domain: ['check'],
	volume: ['files']
};
export const quickActions = (kind: string): string[] => quick[kind] ?? [];

// Turning a container off and stopping a run are the same action by name,
// and not the same thing to a person.
const own: Record<string, string> = { 'job.stop': 'infra.action.stop.run', 'build.stop': 'infra.action.stop.build' };

/** The text that names an action of a kind. */
export const actionKey = (kind: string, name: string): string => own[`${kind}.${name}`] ?? `infra.action.${name}`;

export type Phase = 'running' | 'paused' | 'stopped' | 'busy' | 'other';

/** phase is what a resource is doing, as far as its actions care. */
export function phase(r: Resource): Phase {
	if (r.status?.reason === 'Paused') return 'paused';
	if (r.status?.state === 'stopped' || r.stopped === true) return 'stopped';
	if (r.status?.state === 'progressing') return 'busy';
	if (r.status?.state === 'ready') return 'running';
	return 'other';
}

// Actions that need the workload running (or starting); a failed one has
// nothing to enter or signal.
const needsRunning = new Set(['shell', 'exec', 'restart', 'pause', 'signal', 'request']);

/** Shown as tabs of the resource's own page, so not in its menu. */
export const onThePage = new Set(['events', 'revisions', 'why', 'visits']);

/** fits says whether an action makes sense for the resource now. */
export function fits(kind: string, a: Pick<KindAction, 'name'>, r: Resource): boolean {
	const p = phase(r);
	// A container's own service is given to a workflow with its container.
	if (r.meta?.owner && ['attach', 'detach'].includes(a.name)) return false;
	if (kind === 'container') {
		// Start is for what was stopped; 0 copies is changed with Edit.
		if (a.name === 'start') return p === 'stopped' && r.stopped === true;
		if (a.name === 'stop') return p !== 'stopped';
		if (a.name === 'resume') return p === 'paused';
		if (a.name === 'pause') return p !== 'paused' && p !== 'stopped';
		// One that ended by itself (not stopped) is run again with restart,
		// as the server does.
		if (a.name === 'restart') return r.stopped !== true && p !== 'paused' && r.copies !== 0;
		if (needsRunning.has(a.name)) return p === 'running' || p === 'busy';
	}
	// A job or a build is stopped while one of its runs goes on.
	if ((kind === 'job' || kind === 'build') && a.name === 'stop') return p === 'busy';
	if (a.name === 'attach') return !r.meta?.managedBy && !r.meta?.owner;
	if (a.name === 'detach') return !!r.meta?.managedBy;
	return true;
}

/** grouped splits the actions into the menu's groups, in order, leaving out
 * empty ones. */
export function grouped<A extends { name: string }>(actions: A[]): { group: Group; items: A[] }[] {
	return groupOrder
		.map((group) => ({ group, items: actions.filter((a) => actionGroup(a.name) === group) }))
		.filter((g) => g.items.length > 0);
}
