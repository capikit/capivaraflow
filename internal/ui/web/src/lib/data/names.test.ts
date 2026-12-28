// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { plainName } from './names';

test('the name of a table or a column reads as words', () => {
	for (const [name, title] of [
		['due_date', 'Due date'],
		['orders', 'Orders'],
		['número_do_pedido', 'Número do pedido'],
		['__total__', 'Total'],
		['Já com título', 'Já com título'],
		['', ''],
		[undefined, '']
	])
		expect(plainName(name)).toBe(title);
});
