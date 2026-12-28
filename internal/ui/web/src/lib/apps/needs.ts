import type { AppBlock } from '#lib/types.js';

// What a block still has to be told before there is anything to show, so
// that it is not asked for before that.

/** The blocks drawn from the rows of a table. */
export const DATA_BLOCKS = ['stat', 'gauge', 'chart', 'table', 'list'];

/** The text (its key) that says what is still to be chosen; '' when nothing is. */
export function needs(block: Pick<AppBlock, 'type' | 'props'>): string {
	const p = block.props ?? {};
	if (block.type === 'video') return p.volume && (p.file || p.table) ? '' : 'Choose the volume and the video file';
	if (!DATA_BLOCKS.includes(block.type)) return '';
	if (!p.table) return 'Choose a table in the block settings';
	const combines = ['sum', 'avg', 'min', 'max'].includes(p.op);
	switch (block.type) {
		case 'stat':
		case 'gauge':
			return !p.column && (combines || p.op === 'latest') ? 'Choose the column in the block settings' : '';
		case 'chart':
			if (!p.x) return 'Choose the column of the horizontal axis in the block settings';
			// Rows are counted, or each value of another column has a line of
			// its own: neither needs a column of numbers.
			return p.y || p.op === 'count' || (p.series && p.kind !== 'pie' && !combines) ? '' : 'Choose the value column in the block settings';
		case 'list':
			return p.titleColumn || p.subtitle || p.meta ? '' : 'Choose the main text column in the block settings';
	}
	return '';
}
