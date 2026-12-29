// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { columnsOf } from './columns.js';

const tables = [
	{ name: 'orders', columns: [{ name: 'item', type: 'text' }, { name: 'paid', type: 'boolean' }] },
	{ name: 'people', columns: [{ name: 'item', type: 'number' }, { name: 'phone', type: 'text' }] }
];
const names = (...of: string[]) => columnsOf(tables, of).map((c) => c.name).join(' ');

test('a field is filled with the columns of its table', () => {
	expect(names('orders')).toBe('item paid id created_at updated_at');
	expect(names('orders', 'people')).toBe('item paid phone id created_at updated_at');
	expect(columnsOf(tables, ['orders', 'people'])[0]).toEqual({ name: 'item', type: 'text' });
	expect(names('not_made_yet')).toBe('');
	expect(columnsOf([], [undefined])).toEqual([]);
});
