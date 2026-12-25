// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { inOrder } from './order.js';

const m = (id, createdAt) => ({ id, createdAt });
const ids = (list) => list.map((x) => x.id).join(' ');

test('a message goes where it was written, whenever it arrives', () => {
	const old = m('a', '2026-03-02T10:00:00Z');
	const question = m('b', '2026-03-02T10:00:05.1Z');
	const answer = m('c', '2026-03-02T10:00:05.123456Z');
	expect(ids(inOrder([old, question], answer))).toBe('a b c');
	expect(ids(inOrder([old, answer], question))).toBe('a b c');
	expect(ids(inOrder([], question))).toBe('b');
	// The same millisecond: by id, as they were made.
	expect(ids(inOrder([m('d', question.createdAt)], question))).toBe('b d');
	// A clock written with its zone.
	expect(ids(inOrder([m('z', '2026-03-02T07:00:06-03:00')], question))).toBe('b z');
	// One without a date stays at the end.
	expect(ids(inOrder([old, question], m('e', '')))).toBe('a b e');
});
