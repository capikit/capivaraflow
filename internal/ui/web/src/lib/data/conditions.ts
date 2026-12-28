import type { ColumnType, DataColumn } from '#lib/types.js';

// The conditions of the Data page's filter: words a person reads, and what the
// server is asked.

/** A filter as chosen on the screen. */
export interface RowFilter {
	column: string;
	op: string;
	value: string;
}

const byType: Record<ColumnType, string[]> = {
	text: ['contains', 'is', 'isNot', 'startsWith', 'empty', 'filled'],
	number: ['is', 'isNot', 'more', 'less', 'empty', 'filled'],
	boolean: ['yes', 'no', 'empty'],
	date: ['since', 'before', 'empty', 'filled'],
	json: ['contains', 'empty', 'filled']
};
/** The conditions a column takes, the usual one first. */
export const conditionsOf = (type: ColumnType): string[] => byType[type] ?? byType.text;

/** Whether a condition compares with a value that the person writes. */
export const takesValue = (op: string): boolean => !['yes', 'no', 'empty', 'filled'].includes(op);

const asked: Record<string, string> = { is: 'eq', isNot: 'ne', more: 'gt', less: 'lt', since: 'gte', before: 'lt', yes: 'eq', no: 'eq', filled: 'notEmpty' };

// A day typed in a table is that day's midnight in UTC (days.ts), but these two
// are the moment capivaraflow wrote the row: their day begins on the reader's clock.
const written = ['created_at', 'updated_at'];
const startOfDay = (day: string) => new Date(`${day}T00:00:00`).toISOString();

/** The filter as the server takes it. */
export function toQuery(f: RowFilter, type: ColumnType): { column: string; op: string; value?: unknown } {
	const op = asked[f.op] ?? f.op;
	if (f.op === 'yes' || f.op === 'no') return { column: f.column, op, value: f.op === 'yes' };
	if (!takesValue(f.op)) return { column: f.column, op };
	if (type === 'number') return { column: f.column, op, value: Number(f.value.trim().replace(',', '.')) };
	if (type === 'date') return { column: f.column, op, value: written.includes(f.column) ? startOfDay(f.value) : `${f.value}T00:00:00Z` };
	return { column: f.column, op, value: f.value };
}

/** The columns a person may filter and sort by: the table's own, and the ones
 *  every table has. */
export const allColumns = (own: DataColumn[]): DataColumn[] => [
	{ name: 'id', type: 'number' },
	...own,
	{ name: 'created_at', type: 'date' },
	{ name: 'updated_at', type: 'date' }
];

/** A name as the server keeps it: small letters, no spaces or accents. */
export const slug = (s: string): string =>
	s
		.normalize('NFD')
		.replace(/[̀-ͯ]/g, '')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '_')
		.replace(/^_+|_+$/g, '');
