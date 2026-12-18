// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { canScroll } from './touch-lock.js';

// A fake element: its overflow and sizes, linked to a parent.
function box(
	o: {
		y?: string;
		x?: string;
		top?: number;
		left?: number;
		h?: number;
		ch?: number;
		w?: number;
		cw?: number;
	},
	parent = null
) {
	return {
		overflowY: o.y ?? 'visible',
		overflowX: o.x ?? 'visible',
		scrollTop: o.top ?? 0,
		scrollLeft: o.left ?? 0,
		scrollHeight: o.h ?? 100,
		clientHeight: o.ch ?? 100,
		scrollWidth: o.w ?? 100,
		clientWidth: o.cw ?? 100,
		parentElement: parent
	};
}
const style = (el) => ({ overflowX: el.overflowX, overflowY: el.overflowY });

describe('canScroll', () => {
	const list = box({ y: 'auto', h: 1000, ch: 400, top: 0 });
	const item = box({}, list);

	it('lets a finger going up scroll a list at its top', () => {
		expect(canScroll(item, null, 0, -30, style)).toBe(true);
	});
	it('stops a finger going down on a list already at its top', () => {
		expect(canScroll(item, null, 0, 30, style)).toBe(false);
	});
	it('lets a finger going down scroll a list in the middle', () => {
		const mid = box({ y: 'auto', h: 1000, ch: 400, top: 200 });
		expect(canScroll(box({}, mid), null, 0, 30, style)).toBe(true);
	});
	it('stops a finger going up on a list at its end', () => {
		const end = box({ y: 'auto', h: 1000, ch: 400, top: 600 });
		expect(canScroll(box({}, end), null, 0, -30, style)).toBe(false);
	});
	it('stops a drag over a part that does not scroll', () => {
		const header = box({ y: 'hidden', h: 1000, ch: 400 });
		expect(canScroll(box({}, header), null, 0, -30, style)).toBe(false);
	});
	it('ignores a scrolling style with nothing more to show', () => {
		expect(canScroll(box({ y: 'auto', h: 400, ch: 400 }), null, 0, -30, style)).toBe(false);
	});
	it('follows the main direction: sideways drags use the horizontal axis', () => {
		const row = box({ x: 'auto', w: 800, cw: 300, left: 0 });
		expect(canScroll(row, null, -40, 5, style)).toBe(true);
		expect(canScroll(row, null, 40, 5, style)).toBe(false);
	});
	it('does not look past the stop element', () => {
		const outer = box({ y: 'auto', h: 1000, ch: 400 });
		const inner = box({}, outer);
		expect(canScroll(inner, outer, 0, -30, style)).toBe(false);
	});
	it('allows a touch that did not move', () => {
		expect(canScroll(item, null, 0, 0, style)).toBe(true);
	});
});
