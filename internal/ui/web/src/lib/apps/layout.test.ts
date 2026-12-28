// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { bands, reading, resize, settle, shift, toSide } from './layout.js';

const block = (id, x, y, w, h) => ({ id, type: 'text', x, y, w, h, props: {} });
/** A page as people make them: a title, three numbers, a chart beside a table. */
const page = () => [block('title', 0, 0, 12, 2), block('n1', 0, 2, 4, 3), block('n2', 4, 2, 4, 3), block('n3', 8, 2, 4, 3), block('chart', 0, 5, 6, 7), block('table', 6, 5, 6, 7)];
const order = (blocks) => reading(blocks).map((b) => b.id).join(' ');
const at = (blocks, id) => {
	const b = blocks.find((x) => x.id === id);
	return [b.x, b.y, b.w, b.h];
};
const apart = (blocks) => {
	for (const a of blocks) for (const b of blocks) if (a !== b) expect(a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h).toBe(false);
	for (const b of blocks) expect(b.x >= 0 && b.x + b.w <= 12 && b.y >= 0).toBe(true);
};

test('the rows of a section', () => {
	expect(bands(page()).map((r) => r.map((b) => b.id).join(' '))).toEqual(['title', 'n1 n2 n3', 'chart table']);
	expect(bands([])).toEqual([]);
});

test('beside others, a block changes places with its neighbour', () => {
	const moved = shift(page(), 'n3', -1);
	expect(order(moved)).toBe('title n1 n3 n2 chart table');
	expect(at(moved, 'n3')).toEqual([4, 2, 4, 3]);
	expect(order(shift(page(), 'chart', 1))).toBe('title n1 n2 n3 table chart');
	// Of different widths, they fill the same room.
	const two = [block('a', 0, 0, 8, 4), block('b', 8, 0, 4, 4)];
	expect(shift(two, 'b', -1).map((b) => b.x)).toEqual([4, 0]);
	apart(shift(two, 'b', -1));
});

test('at the end of its row, the row changes places with the next', () => {
	const up = shift(page(), 'chart', -1);
	expect(order(up)).toBe('title chart table n1 n2 n3');
	expect(at(up, 'table')).toEqual([6, 2, 6, 7]);
	expect(at(up, 'n1')).toEqual([0, 9, 4, 3]);
	apart(up);
	expect(order(shift(page(), 'title', 1))).toBe('n1 n2 n3 title chart table');
	expect(order(shift(page(), 'n3', 1))).toBe('title chart table n1 n2 n3');
	// There and back, nothing moved.
	expect(shift(shift(page(), 'title', 1), 'title', -1)).toEqual(page());
});

test('the first goes no further up, nor the last down', () => {
	expect(shift(page(), 'title', -1)).toEqual(page());
	expect(shift(page(), 'table', 1)).toEqual(page());
	expect(shift(page(), 'nobody', 1)).toEqual(page());
});

test('one over the other beside a taller one', () => {
	const tall = [block('tall', 0, 0, 6, 10), block('up', 6, 0, 6, 4), block('low', 6, 4, 6, 6)];
	const moved = shift(tall, 'low', -1);
	expect(at(moved, 'low')).toEqual([6, 0, 6, 6]);
	expect(at(moved, 'up')).toEqual([6, 6, 6, 4]);
	expect(at(moved, 'tall')).toEqual([0, 0, 6, 10]);
	for (const id of ['tall', 'up', 'low']) for (const by of [-1, 1]) apart(shift(tall, id, by));
});

test('another size keeps the block on the page and the others make room', () => {
	expect(at(resize(page(), 'n1', { w: 12 }), 'n1')).toEqual([0, 2, 12, 3]);
	apart(resize(page(), 'n1', { w: 12 }));
	expect(at(resize(page(), 'n3', { w: 6 }), 'n3')).toEqual([6, 2, 6, 3]);
	expect(at(resize(page(), 'title', { h: 0 }), 'title')).toEqual([0, 0, 12, 1]);
	apart(resize(page(), 'title', { h: 4 }));
});

test('to a side, beside the row above when it fits there', () => {
	const two = [block('a', 0, 0, 6, 5), block('b', 0, 5, 6, 5)];
	expect(at(toSide(two, 'b', 'right'), 'b')).toEqual([6, 0, 6, 5]);
	expect(at(toSide(two, 'b', 'left'), 'b')).toEqual([0, 5, 6, 5]);
	expect(at(toSide([block('a', 0, 0, 8, 5), block('b', 0, 5, 6, 5)], 'b', 'right'), 'b')).toEqual([6, 5, 6, 5]);
	apart(toSide(page(), 'chart', 'right'));
	expect(toSide(two, 'nobody', 'left')).toEqual(two);
	expect(settle(two)).toEqual(two);
});
