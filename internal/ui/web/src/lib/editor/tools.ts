import type { ModuleInfo, NodeType } from '../types';

/**
 * The step picker's first list: capivaraflow's own steps in a few groups, then
 * one entry per outside tool with everything it can do, wherever the step
 * comes from (built in or a module).
 */
export interface Tool {
	id: string;
	/** a dictionary key for capivaraflow's own groups; a tool's own name otherwise */
	name: string;
	outside: boolean;
	/** what starts a workflow */
	starts: NodeType[];
	steps: NodeType[];
	/** official modules of this tool that are not installed on this server */
	offers: ModuleInfo[];
}

/** capivaraflow's own groups, in the order they are listed. */
export const ownGroups = [
	'trigger',
	'logic',
	'data',
	'code',
	'ai',
	'tables',
	'http',
	'email',
	'infra',
	'ssh'
];

/** The group of a step with no outside tool. */
export function groupOf(n: NodeType): string {
	const family = n.type.split('.')[0];
	if (n.type === 'core.code') return 'code';
	if (family === 'ssh') return 'ssh';
	if (family === 'email' || n.type === 'trigger.email') return 'email';
	if (n.kind === 'trigger') return 'trigger';
	if (family === 'table') return 'tables';
	return ownGroups.includes(n.category) ? n.category : 'data';
}

export function toolsOf(
	types: NodeType[],
	triggersOnly = false,
	modules: ModuleInfo[] = []
): { own: Tool[]; outside: Tool[]; more: Tool[] } {
	const make = (id: string, name: string, outside: boolean): Tool => ({
		id,
		name,
		outside,
		starts: [],
		steps: [],
		offers: []
	});
	const own = new Map<string, Tool>(ownGroups.map((g) => [g, make(g, 'steps.' + g, false)]));
	const outside = new Map<string, Tool>();
	const toolFor = (name: string) => {
		const id = name.toLowerCase();
		if (!outside.has(id)) outside.set(id, make('tool:' + id, name, true));
		return outside.get(id)!;
	};
	const put = (tool: Tool, n: NodeType) =>
		(n.kind === 'trigger' ? tool.starts : tool.steps).push(n);
	for (const n of types) {
		if (triggersOnly && n.kind !== 'trigger') continue;
		if (!n.product) {
			put(own.get(groupOf(n))!, n);
			// Reading a mailbox starts a workflow too: it is in both places.
			if (n.type === 'trigger.email') own.get('trigger')!.starts.push(n);
			continue;
		}
		put(toolFor(n.product), n);
		// Everything that starts a workflow is also under "Start the workflow".
		if (n.kind === 'trigger') own.get('trigger')!.starts.push(n);
	}
	for (const m of modules) {
		if (!m.included || m.installed || m.error || m.needs || (triggersOnly && !m.triggers.length)) continue;
		toolFor(m.product || m.name).offers.push(m);
	}
	const ready = (t: Tool) => t.starts.length + t.steps.length > 0;
	const tools = [...outside.values()].sort((a, b) => a.name.localeCompare(b.name));
	return {
		own: [...own.values()].filter(ready),
		outside: tools.filter(ready),
		// Tools that need a module this server has not installed yet.
		more: tools.filter((t) => !ready(t))
	};
}

/** A step's title inside its tool: "Slack: post message" reads "Post message" there. */
export function titleIn(tool: Tool, title: string): string {
	const prefix = tool.name + ': ';
	if (!tool.outside || !title.startsWith(prefix)) return title;
	const rest = title.slice(prefix.length);
	return rest.charAt(0).toUpperCase() + rest.slice(1);
}
