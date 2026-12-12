import {
	ArrowUpDown, CircleDashed, Clock, Code, Filter, GitBranch, Globe, Group, Hammer, KeyRound, ListEnd, Mail,
	Merge, MessageSquare, PenLine, Play, Send, Server, Sparkles, Split, Terminal, Timer, Ungroup, Webhook,
	Workflow, Box, ListFilter, Layers, CornerDownRight, Network, HardDrive
} from '@lucide/svelte';
import type { Component } from 'svelte';
import type { GraphNode, NodeType } from './types';

const icons: Record<string, Component<any>> = {
	'arrow-up-down': ArrowUpDown, 'circle-dashed': CircleDashed, clock: Clock, code: Code, filter: Filter,
	'git-branch': GitBranch, globe: Globe, group: Group, hammer: Hammer, 'key-round': KeyRound, 'list-end': ListEnd,
	mail: Mail, merge: Merge, 'message-square': MessageSquare, 'pen-line': PenLine, play: Play, send: Send,
	server: Server, sparkles: Sparkles, split: Split, terminal: Terminal, timer: Timer, ungroup: Ungroup,
	webhook: Webhook, workflow: Workflow, 'list-filter': ListFilter, layers: Layers, 'corner-down-right': CornerDownRight, network: Network, 'hard-drive': HardDrive
};

export function iconFor(name: string | undefined): Component<any> {
	return (name && icons[name]) || Box;
}

export const categories = ['trigger', 'logic', 'data', 'http', 'ai', 'communication', 'infra'];

export function catColor(category: string | undefined): string {
	return `var(--cat-${category && categories.includes(category) ? category : 'data'})`;
}

/** Output ports of a node, resolving dynamic outputs (Switch rules). */
export function outputsOf(t: NodeType | undefined, n: GraphNode): string[] {
	if (!t) return ['main'];
	if (!t.dynamicOutputs) return t.outputs ?? [];
	const list = n.params?.[t.dynamicOutputs.param];
	const ports = Array.isArray(list) ? list.map((_, i) => String(i)) : [];
	if (t.dynamicOutputs.fallback) ports.push('fallback');
	return ports;
}

export function portLabel(t: NodeType | undefined, n: GraphNode, port: string): string {
	if (port === 'main') return '';
	if (t?.dynamicOutputs && /^\d+$/.test(port)) {
		const list = n.params?.[t.dynamicOutputs.param] as any[] | undefined;
		const key = t.dynamicOutputs.labelKey;
		const label = key && list?.[Number(port)]?.[key];
		return label ? String(label) : `#${Number(port) + 1}`;
	}
	return port;
}

/** A one-line summary of the most telling parameter, shown under the node name. */
export function subtitle(t: NodeType | undefined, n: GraphNode): string {
	const p = n.params ?? {};
	switch (n.type) {
		case 'trigger.schedule':
			return p.mode === 'cron' ? String(p.cron ?? '') : `every ${p.minutes ?? 60} min`;
		case 'trigger.webhook':
			return `${p.method ?? 'POST'} /${p.path ?? ''}`;
		case 'http.request':
			return `${p.method ?? 'GET'} ${String(p.url ?? '').replace(/^https?:\/\//, '')}`;
		case 'ssh.command':
		case 'shell.command':
			return String(p.command ?? '');
		case 'ai.llm':
			return String(p.prompt ?? '');
		case 'core.code':
			return p.mode === 'each' ? 'per item' : 'all items';
	}
	return t?.displayName ?? n.type;
}
