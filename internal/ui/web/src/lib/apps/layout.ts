import type { AppBlock } from '#lib/types.js';

// Grid geometry shared by the page view and the editor: 12 columns, rows of
// ROW px with GAP px between them.
export const ROW = 40;
export const GAP = 16;

const overlap = (a: AppBlock, b: AppBlock) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/** Moves blocks down until none overlaps, keeping `fixed` where it was put. */
export function settle(blocks: AppBlock[], fixed?: string): AppBlock[] {
	const order = [...blocks].sort((a, b) => (a.id === fixed ? -1 : b.id === fixed ? 1 : a.y - b.y || a.x - b.x));
	const placed: AppBlock[] = [];
	for (const b of order) {
		const nb = { ...b };
		let moved = true;
		while (moved) {
			moved = false;
			for (const o of placed) {
				if (overlap(nb, o)) {
					nb.y = o.y + o.h;
					moved = true;
				}
			}
		}
		placed.push(nb);
	}
	return blocks.map((b) => placed.find((x) => x.id === b.id)!);
}

/** The first free row below every block. */
export const bottom = (blocks: AppBlock[]) => blocks.reduce((m, b) => Math.max(m, b.y + b.h), 0);

/** Reading order, for phones where blocks stack. */
export const reading = (blocks: AppBlock[]) => [...blocks].sort((a, b) => a.y - b.y || a.x - b.x);

/** The rows a section is read in: what is side by side goes together. */
export function bands(blocks: AppBlock[]): AppBlock[][] {
	const out: AppBlock[][] = [];
	let end = 0;
	for (const b of reading(blocks)) {
		if (!out.length || b.y >= end) out.push([]);
		out.at(-1)!.push(b);
		end = Math.max(end, b.y + b.h);
	}
	return out;
}

const top = (band: AppBlock[]) => Math.min(...band.map((b) => b.y));

/** Moves a block one place up (-1) or down (1) in the reading order. It
 *  changes places with its neighbour of the same row or, at the end of the
 *  row, the whole row does with the next one, so what a wide screen shows side
 *  by side stays so. */
export function shift(blocks: AppBlock[], id: string, by: -1 | 1): AppBlock[] {
	const rows = bands(blocks);
	const i = rows.findIndex((r) => r.some((b) => b.id === id));
	if (i < 0) return blocks;
	const at = rows[i].findIndex((b) => b.id === id);
	const put = (moved: AppBlock[]) => settle(blocks.map((b) => moved.find((m) => m.id === b.id) ?? b), id);

	const mate = rows[i][at + by];
	if (mate) {
		const [first, second] = by < 0 ? [mate, rows[i][at]] : [rows[i][at], mate];
		if (second.y >= first.y + first.h) {
			// One over the other, beside something taller.
			return put([{ ...second, y: first.y }, { ...first, y: second.y + second.h - first.h }]);
		}
		const [left, right] = first.x < second.x ? [first, second] : [second, first];
		const x = new Map([[right.id, left.x], [left.id, right.x + right.w - left.w]]);
		return put([{ ...second, x: x.get(second.id)!, y: first.y }, { ...first, x: x.get(first.id)!, y: second.y }]);
	}

	const other = rows[i + by];
	if (!other) return blocks;
	const [above, below] = by < 0 ? [other, rows[i]] : [rows[i], other];
	const up = top(below) - top(above);
	const down = Math.max(...below.map((b) => b.y + b.h)) - top(below);
	return put([...below.map((b) => ({ ...b, y: b.y - up })), ...above.map((b) => ({ ...b, y: b.y + down }))]);
}

/** Gives a block another width or height; the others make room. */
export function resize(blocks: AppBlock[], id: string, size: { w?: number; h?: number }): AppBlock[] {
	return settle(
		blocks.map((b) => {
			if (b.id !== id) return b;
			const w = Math.min(12, Math.max(1, size.w ?? b.w));
			return { ...b, w, x: Math.min(b.x, 12 - w), h: Math.max(1, size.h ?? b.h) };
		}),
		id
	);
}

/** Puts a block at the left or at the right, beside the row above it when
 *  there is room for it there. */
export function toSide(blocks: AppBlock[], id: string, side: 'left' | 'right'): AppBlock[] {
	const b = blocks.find((x) => x.id === id);
	if (!b) return blocks;
	const moved = { ...b, x: side === 'left' ? 0 : 12 - b.w };
	const above = bands(blocks.filter((x) => x.id !== id)).findLast((row) => row.every((o) => o.y + o.h <= b.y));
	if (above && !above.some((o) => overlap({ ...moved, y: top(above) }, o))) moved.y = top(above);
	return settle(blocks.map((x) => (x.id === id ? moved : x)), id);
}
