import {
	ArrowUpDown, CircleDashed, Clock, Code, Filter, GitBranch, Globe, Group, Hammer, KeyRound, ListEnd, Mail,
	Merge, MessageSquare, PenLine, Play, Send, Server, Sparkles, Split, Terminal, Timer, Ungroup, Webhook,
	Workflow, Box, ListFilter, Layers, CornerDownRight, Network, HardDrive,
	Banknote, Puzzle, Database, Cloud, Calendar, FileText, Bell, ShoppingCart, Users, ChartLine, GitPullRequest,
	Sigma, CopyMinus, Replace, GitCompare, CalendarClock, ShieldCheck, BadgeCheck, CodeXml, FileCode, FileType,
	Sheet, Braces, FilePlus, FileInput,
	Repeat, OctagonX, Reply, UserCheck, Siren, ClipboardList, Rss,
	FileCog, FolderSync, TextCursorInput, Package, Activity, UserCog, BrickWall, Table2, Zap, Share2, Type as TypeIcon
} from '@lucide/svelte';
import type { Component } from 'svelte';
import type { GraphNode, NodeType } from './types';
import { known, t as text, tn } from './i18n/index.svelte.js';
import { declared, declaredKind } from './infra/declared';
import { describeSchedule } from './schedule';

const icons: Record<string, Component<any>> = {
	'arrow-up-down': ArrowUpDown, 'circle-dashed': CircleDashed, clock: Clock, code: Code, filter: Filter,
	'git-branch': GitBranch, globe: Globe, group: Group, hammer: Hammer, 'key-round': KeyRound, 'list-end': ListEnd,
	mail: Mail, merge: Merge, 'message-square': MessageSquare, 'pen-line': PenLine, play: Play, send: Send,
	'file-cog': FileCog, 'folder-sync': FolderSync, 'text-cursor-input': TextCursorInput, package: Package, activity: Activity, 'user-cog': UserCog, 'brick-wall': BrickWall,
	table: Table2, zap: Zap, 'share-2': Share2,
	server: Server, sparkles: Sparkles, split: Split, terminal: Terminal, timer: Timer, ungroup: Ungroup,
	webhook: Webhook, workflow: Workflow, 'list-filter': ListFilter, layers: Layers, 'corner-down-right': CornerDownRight, network: Network, 'hard-drive': HardDrive,
	// Data shaping and formats.
	sigma: Sigma, 'copy-minus': CopyMinus, replace: Replace, 'git-compare': GitCompare, 'calendar-clock': CalendarClock,
	'shield-check': ShieldCheck, 'badge-check': BadgeCheck, 'code-xml': CodeXml, 'file-code': FileCode, 'file-type': FileType,
	sheet: Sheet, braces: Braces, 'file-plus': FilePlus, 'file-input': FileInput, type: TypeIcon,
	repeat: Repeat, 'octagon-x': OctagonX, reply: Reply, 'user-check': UserCheck, siren: Siren, 'clipboard-list': ClipboardList, rss: Rss,
	// For modules (docs/modules.md lists them).
	banknote: Banknote, puzzle: Puzzle, database: Database, cloud: Cloud, calendar: Calendar, 'file-text': FileText,
	bell: Bell, 'shopping-cart': ShoppingCart, users: Users, 'chart-line': ChartLine, 'git-pull-request': GitPullRequest
};

export function iconFor(name: string | undefined): Component<any> {
	return (name && icons[name]) || Box;
}

export const categories = ['trigger', 'logic', 'data', 'http', 'ai', 'communication', 'infra'];

/** The wire colour of a step: its layer's (data, apps, infra), else its category's. */
export function stepColor(t: NodeType | undefined): string {
	if (t?.layer && t.layer !== 'flow') return `var(--layer-${t.layer})`;
	return catColor(t?.category);
}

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
	// Ways out with a translation (port.onlyA, port.fallback…) read as words.
	return known('port.' + port) ? text('port.' + port) : port;
}

const host = (u: unknown) => String(u ?? '').replace(/^https?:\/\//, '');
const short = (v: unknown, n = 60) => {
	const s = typeof v === 'string' ? v : v == null ? '' : JSON.stringify(v);
	const one = s.replace(/\s+/g, ' ').trim();
	return one.length > n ? one.slice(0, n - 1) + '…' : one;
};
const isExpr = (v: unknown) => typeof v === 'string' && v.includes('{{');
type Tr = (k: string, v?: Record<string, string | number>) => string;
/** A count, whose key has a ".one" row for a single thing ("1 line"). */
const count = (tr: Tr, key: string, n: number, vars: Record<string, string> = {}) => tr(n === 1 ? key + '.one' : key, { ...vars, n });

/**
 * What a step does, in up to two short lines built from its settings, so the
 * canvas reads without opening each step. Known types get a tailored
 * sentence; others list their first filled-in settings ("Label: value").
 */
export function summary(t: NodeType | undefined, n: GraphNode, tr: Tr): string[] {
	const p = n.params ?? {};
	switch (n.type) {
		case 'trigger.schedule':
			return [p.mode === 'cron' && p.cron ? describeSchedule(String(p.cron)) : tr('summary.every', { n: String(p.minutes ?? 60) })];
		case 'trigger.webhook':
			return [`${p.method ?? 'POST'} /webhook/${p.path ?? ''}`];
		case 'trigger.git':
			return [`/webhook/${p.path ?? ''}`, String(p.branches ?? '')].filter(Boolean);
		case 'git.fetch':
			return [`${p.volume ?? ''}/${p.folder ?? 'src'}`];
		case 'image.build':
			return [String(p.image ?? '')].filter(Boolean);
		case 'infra.apply':
			return [`${p.volume ?? ''}/${p.folder ?? 'src/deploy'}`];
		case 'trigger.manual':
			return [tr('summary.manual')];
		case 'http.request':
			return [`${p.method ?? 'GET'} ${host(p.url)}`];
		case 'ssh.command':
			return [`$ ${short(p.command)}`];
		case 'ai.llm':
			return [short(p.prompt, 90)];
		case 'ai.classify':
		case 'ai.sentiment': {
			const list = (p[n.type === 'ai.classify' ? 'categories' : 'sentiments'] ?? []) as { name?: string }[];
			const names = Array.isArray(list) ? list.map((c) => c?.name).filter(Boolean) : [];
			return [count(tr, 'summary.aiSort', names.length), short(names.join(', '), 60)];
		}
		case 'ai.extract': {
			const fields = Array.isArray(p.fields) ? (p.fields as { name?: string }[]) : [];
			return [count(tr, 'summary.aiFields', fields.length), short(fields.map((f) => f?.name).filter(Boolean).join(', '), 60)];
		}
		case 'ai.summarize':
			return [p.scope === 'all' ? tr('summary.aiSummaryAll') : tr('summary.aiSummaryEach')];
		case 'ai.translate':
			return [tr('summary.aiTranslate', { lang: isExpr(p.target) ? '{{…}}' : String(p.target ?? '') })];
		case 'ai.agent':
			return [short(p.prompt, 60), count(tr, 'summary.aiTools', Array.isArray(p.tools) ? p.tools.length : 0)];
		case 'core.code': {
			const lines = String(p.code ?? '').split('\n').filter((l) => l.trim()).length;
			const lang = String(p.language ?? 'javascript');
			return [count(tr, 'summary.code', lines, { lang: tr('lang.' + lang) }), p.mode === 'each' ? tr('summary.perItem') : tr('summary.allItems')];
		}
		case 'core.if':
		case 'core.filter':
			if (p.mode === 'compare') {
				const op = t?.params.find((x) => x.name === 'operator')?.options?.find((o) => o.value === (p.operator ?? 'equals'));
				return [short(`${short(p.value, 24)} ${op ? tn(op.label) : String(p.operator ?? '')} ${p.compareTo ?? ''}`, 60)];
			}
			// The condition is one expression; show it without its braces.
			if (typeof p.condition === 'string' && p.condition.trim())
				return [short(p.condition.replace(/^\s*\{\{\s*|\s*\}\}\s*$/g, ''), 60)];
			return Array.isArray(p.conditions) ? [count(tr, 'summary.conditions', p.conditions.length)] : [];
		case 'core.switch':
			return [count(tr, 'summary.rules', Array.isArray(p.rules) ? p.rules.length : 0)];
		case 'core.wait':
			if (p.mode === 'until') return [tr('summary.until', { at: isExpr(p.until) ? '{{…}}' : short(p.until, 30) })];
			if (p.mode === 'webhook') return [tr('summary.waitCall')];
			return [tr('summary.wait', { n: `${p.amount ?? p.seconds ?? 5} ${tr('unit.' + String(p.amount === undefined && p.seconds !== undefined ? 'seconds' : (p.unit ?? 'seconds')))}` })];
		case 'core.loop':
			return [String(p.batchSize) === '1' ? tr('summary.loop.one') : tr('summary.loop', { n: String(p.batchSize ?? 10) })];
		case 'core.approval':
		case 'core.stop':
			return [short(p.message, 90)];
		case 'core.respond':
			return [tr('summary.respond', { status: String(p.status ?? (p.respondWith === 'redirect' ? 302 : 200)) })];
		case 'trigger.form':
			return [`/form/${p.path ?? ''}`];
		case 'trigger.telegram':
			return [p.chatId ? `chat ${p.chatId}` : tr('summary.anyChat')];
		case 'trigger.feed':
			return [host(p.url), tr('summary.every', { n: String(p.minutes ?? 15) })];
		case 'core.feed':
			return [host(p.url)];
		case 'trigger.error':
			return [tr('summary.onError')];
		case 'flow.call':
			return [tr('summary.call')];
		case 'core.text': {
			const op = t?.params.find((x) => x.name === 'operation')?.options?.find((o) => o.value === (p.operation ?? 'removePrefix'));
			return [op ? tn(op.label) : '', p.find ? `"${short(p.find, 30)}" → ${p.field ?? 'text'}` : `→ ${p.field ?? 'text'}`].filter(Boolean);
		}
	}
	// An infrastructure step: the resource it declares.
	if (declaredKind(n.type)) {
		const lines = declared(p.resource);
		if (lines.length) return lines.map((l) => short(l, 60));
	}
	// A module trigger: where the service calls it.
	if (t?.webhook === 'module') return [tr('hook.summary')];
	// Generic: the first settings that have a value, as "Label: value".
	const out: string[] = [];
	for (const spec of t?.params ?? []) {
		if (out.length === 2) break;
		const v = p[spec.name];
		if (v == null || v === '' || spec.secret || spec.type === 'code' || (Array.isArray(v) && !v.length)) continue;
		if (typeof v === 'boolean') {
			if (v) out.push(spec.label); // switched off, there is nothing to say
		} else if (spec.type === 'options') {
			const o = spec.options?.find((x) => x.value === v);
			out.push(`${spec.label}: ${o?.label ?? String(v)}`);
		} else if (Array.isArray(v)) out.push(`${spec.label}: ${v.length}`);
		else out.push(`${spec.label}: ${isExpr(v) ? '{{…}}' : short(v, 44)}`);
	}
	return out.length ? out : [t?.description ? short(t.description, 90) : ''];
}

/** A one-line summary, for lists that have room for one line only. */
export function subtitle(t: NodeType | undefined, n: GraphNode): string {
	return summary(t, n, (k, v) => (v ? `${k} ${Object.values(v).join(' ')}` : k))[0] ?? '';
}
