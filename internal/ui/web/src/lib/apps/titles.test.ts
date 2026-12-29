// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { blockTitle } from './titles.js';

test('a block is told apart by its words, or by its table', () => {
	for (const [props, want] of [
		[{ text: '# Prices of **today**\n\nAll of them.' }, 'Prices of today'],
		[{ text: '> *Open* from _seven_, see [the map](/map)' }, 'Open from seven, see the map'],
		[{ text: 'the column due_date and 2 * 3' }, 'the column due_date and 2 * 3'],
		[{ text: '  ', title: 'Quotes', table: 'c_quotes' }, 'Quotes'],
		[{ table: 'c_quotes' }, 'c_quotes'],
		[{ label: 'x'.repeat(60) }, 'x'.repeat(40)],
		[{ text: 7 }, ''],
		[{}, '']
	] as const) expect(blockTitle({ props })).toBe(want);
});
