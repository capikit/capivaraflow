import type { NodeType } from '../types';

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

export function toolsOf(types: NodeType[], triggersOnly = false): { own: Tool[]; outside: Tool[] } {
	const own = new Map<string, Tool>(
		ownGroups.map((g) => [g, { id: g, name: 'steps.' + g, outside: false, starts: [], steps: [] }])
	);
	const outside = new Map<string, Tool>();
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
		const id = n.product.toLowerCase();
		if (!outside.has(id))
			outside.set(id, { id: 'tool:' + id, name: n.product, outside: true, starts: [], steps: [] });
		put(outside.get(id)!, n);
		// Everything that starts a workflow is also under "Start the workflow".
		if (n.kind === 'trigger') own.get('trigger')!.starts.push(n);
	}
	const some = (t: Tool) => t.starts.length + t.steps.length > 0;
	return {
		own: [...own.values()].filter(some),
		outside: [...outside.values()].filter(some).sort((a, b) => a.name.localeCompare(b.name))
	};
}

/** A step's title inside its tool: "Slack: post message" reads "Post message" there. */
export function titleIn(tool: Tool, title: string): string {
	const prefix = tool.name + ': ';
	if (!tool.outside || !title.startsWith(prefix)) return title;
	const rest = title.slice(prefix.length);
	return rest.charAt(0).toUpperCase() + rest.slice(1);
}
