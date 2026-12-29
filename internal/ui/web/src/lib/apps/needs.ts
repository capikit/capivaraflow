import type { AppBlock } from '#lib/types.js';

// What a block still has to be told before there is anything to show, so
// that it is not asked for before that.

/** The blocks drawn from the rows of a table. */
export const DATA_BLOCKS = ['stat', 'gauge', 'chart', 'table', 'list'];

/** The text (its key) that says what is still to be chosen; '' when nothing is.
 *  Whoever only opens the app is told by the server that something is missing,
 *  and not what: it is not theirs to choose. */
export function needs(block: Pick<AppBlock, 'type' | 'props' | 'ready'>): string {
	if (block.ready !== undefined) return block.ready ? '' : 'block.unfinished';
	const p = block.props ?? {};
	if (block.type === 'image') return p.url ? '' : 'Set the image address';
	if (block.type === 'video') {
		if (!p.volume || !(p.file || p.table)) return 'Choose the volume and the video file';
		return p.file || p.column ? '' : 'Choose the column in the block settings';
	}
	if (!DATA_BLOCKS.includes(block.type)) return '';
	if (!p.table) return 'Choose a table in the block settings';
	const combines = ['sum', 'avg', 'min', 'max'].includes(p.op);
	switch (block.type) {
		case 'stat':
		case 'gauge':
			return !p.column && (combines || p.op === 'latest') ? 'Choose the column in the block settings' : '';
		case 'chart':
			if (!p.x) return 'Choose the column of the horizontal axis in the block settings';
			// Rows are counted, each day or month is a point, or each value of
			// another column has a line of its own: none needs a column of numbers.
			return p.y || p.op === 'count' || ((p.by || (p.series && p.kind !== 'pie')) && !combines) ? '' : 'Choose the value column in the block settings';
		case 'list':
			return p.titleColumn || p.subtitle || p.meta ? '' : 'Choose the main text column in the block settings';
	}
	return '';
}
