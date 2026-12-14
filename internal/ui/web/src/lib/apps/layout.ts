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
