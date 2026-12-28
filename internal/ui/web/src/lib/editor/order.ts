import type { Graph, GraphNode } from '#lib/types.js';

/** The steps in the order they run: those without inputs first, then each one
 *  after all the steps that feed it; ties follow the canvas, left to right,
 *  top to bottom. */
export function inOrder(graph: Graph): GraphNode[] {
	const nodes = graph.nodes;
	const indeg = new Map(nodes.map((n) => [n.id, 0]));
	for (const e of graph.edges) indeg.set(e.target, (indeg.get(e.target) ?? 0) + 1);
	const pos = (n: GraphNode) => n.position.x * 10000 + n.position.y;
	const ready = nodes.filter((n) => !indeg.get(n.id)).sort((a, b) => pos(a) - pos(b));
	const byId = new Map(nodes.map((n) => [n.id, n]));
	const out: GraphNode[] = [];
	while (ready.length) {
		const n = ready.shift()!;
		out.push(n);
		const next = graph.edges.filter((e) => e.source === n.id).map((e) => e.target);
		for (const id of next) {
			indeg.set(id, (indeg.get(id) ?? 1) - 1);
			if (indeg.get(id) === 0 && byId.has(id)) {
				ready.push(byId.get(id)!);
				ready.sort((a, b) => pos(a) - pos(b));
			}
		}
	}
	for (const n of nodes) if (!out.includes(n)) out.push(n);
	return out;
}

/** The same value, whatever the order its settings were written in. */
function same(a: unknown, b: unknown): boolean {
	if (a === b) return true;
	if (!a || !b || typeof a !== 'object' || typeof b !== 'object' || Array.isArray(a) !== Array.isArray(b)) return false;
	const x = a as Record<string, unknown>;
	const y = b as Record<string, unknown>;
	return [...new Set([...Object.keys(x), ...Object.keys(y)])].every((k) => same(x[k], y[k]));
}

export type StepNow = { step: GraphNode; now: 'same' | 'changed' | 'gone' | 'new' };

/** The steps of a version beside the draft: changed since, no longer there,
 *  or new in the draft (at the end). */
export function besideDraft(version: Graph, draft: Graph): StepNow[] {
	const now = new Map(draft.nodes.map((n) => [n.id, n]));
	const then = new Set(version.nodes.map((n) => n.id));
	const does = (n: GraphNode) => [n.type, n.name, n.params ?? {}, !!n.disabled, n.credential || ''];
	return [
		...inOrder(version).map((step): StepNow => {
			const other = now.get(step.id);
			return { step, now: !other ? 'gone' : same(does(step), does(other)) ? 'same' : 'changed' };
		}),
		...inOrder(draft)
			.filter((n) => !then.has(n.id))
			.map((step): StepNow => ({ step, now: 'new' }))
	];
}

const mentions = (v: unknown, word: string): boolean =>
	typeof v === 'string' ? v.includes(word) : !!v && typeof v === 'object' && Object.values(v).some((x) => mentions(x, word));

/** The address a step that waits for somebody's answer needs to send, when no
 *  step before it does: nobody would know there is something to answer. */
export function nobodyAsked(graph: Graph, n: GraphNode): string {
	const link = n.type === 'core.approval' ? 'approvalUrl' : n.type === 'core.wait' && n.params?.mode === 'webhook' ? 'resumeUrl' : '';
	if (!link) return '';
	const before = new Set<string>();
	const todo = [n.id];
	while (todo.length) {
		const id = todo.pop();
		for (const e of graph.edges) if (e.target === id && !before.has(e.source)) todo.push((before.add(e.source), e.source));
	}
	const told = graph.nodes.some((x) => before.has(x.id) && x.id !== n.id && !x.disabled && mentions(x.params, link));
	return told ? '' : `{{ $execution.${link} }}`;
}
