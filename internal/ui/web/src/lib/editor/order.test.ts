// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import type { Graph, GraphNode } from '#lib/types.js';
import { besideDraft, inOrder, nobodyAsked } from './order';

const step = (id: string, x: number, params: Record<string, unknown> = {}): GraphNode =>
	({ id, type: 'core.set', name: id, params, position: { x, y: 0 } }) as GraphNode;
const line = (source: string, target: string) => ({ id: source + target, source, target, sourcePort: 'main', targetPort: 'main' });

describe('the steps of a workflow', () => {
	test('come in the order they run', () => {
		const g: Graph = { nodes: [step('last', 0), step('first', 500), step('middle', 900)], edges: [line('first', 'middle'), line('middle', 'last')] };
		expect(inOrder(g).map((n) => n.id)).toEqual(['first', 'middle', 'last']);
	});
	test('are told apart from the draft', () => {
		const version: Graph = { nodes: [step('a', 0, { x: 1, y: [1] }), step('b', 1, { to: 'ana' }), step('c', 2)], edges: [] };
		const draft: Graph = { nodes: [step('a', 9, { y: [1], x: 1 }), step('b', 1, { to: 'bruno' }), step('d', 3)], edges: [] };
		expect(besideDraft(version, draft).map((s) => `${s.step.id} ${s.now}`)).toEqual(['a same', 'b changed', 'c gone', 'd new']);
	});
	test('that wait for somebody say when nobody is asked', () => {
		const ask = { ...step('ask', 2), type: 'core.approval' } as GraphNode;
		const mail = step('mail', 1, { text: ['Please answer: {{ $execution.approvalUrl }}'] });
		const line2 = [line('start', 'mail'), line('mail', 'ask')];
		expect(nobodyAsked({ nodes: [step('start', 0), mail, ask], edges: line2 }, ask)).toBe('');
		expect(nobodyAsked({ nodes: [step('start', 0), { ...mail, disabled: true }, ask], edges: line2 }, ask)).toBe('{{ $execution.approvalUrl }}');
		expect(nobodyAsked({ nodes: [ask, mail], edges: [line('ask', 'mail')] }, ask)).toBe('{{ $execution.approvalUrl }}');
		const hook = { ...step('hook', 0, { mode: 'webhook' }), type: 'core.wait' } as GraphNode;
		expect(nobodyAsked({ nodes: [hook], edges: [] }, hook)).toBe('{{ $execution.resumeUrl }}');
		expect(nobodyAsked({ nodes: [mail], edges: [] }, mail)).toBe('');
	});
});
