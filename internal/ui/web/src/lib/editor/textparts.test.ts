// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { marked } from 'marked';
import { partsOf, wideTable } from './textparts.js';

describe('a text as its headings and words', () => {
	test('words come without marks, links or notes', () => {
		expect(partsOf('Hello **you**, see [the _page_](/x).\n\n> [!TIP]\n> Try `capi`.\n\n## A `b` *c*\n\n- one\n- two\n  1. three\n\n---\n\n![a picture](/x.png)')).toEqual([
			{ depth: 0, heading: '', words: 'Hello you, see the page. Try capi.' },
			{ depth: 2, heading: 'A b c', words: 'one two three a picture' }
		]);
	});
	test('tables and code count', () => {
		expect(partsOf('| A | B |\n|---|---|\n| **1** | 2 |\n\n```sh\ncapi use\n```')[0].words).toBe('A · B · 1 · 2 capi use');
	});
	test('an empty text has no parts', () => expect(partsOf('')).toEqual([]));
});

describe('a table on a phone', () => {
	const wide = (src: string) => wideTable(marked.lexer(src)[0]);
	test('two columns of words fit', () => expect(wide('| A `x` | B |\n|---|---|\n| one | **two** |')).toBe(false));
	test('a third column does not', () => expect(wide('| A | B | C |\n|---|---|---|\n| 1 | 2 | 3 |')).toBe(true));
	test('nor does code, bold or not', () => {
		expect(wide('| A | B |\n|---|---|\n| one | run `capi use` |')).toBe(true);
		expect(wide('| A | B |\n|---|---|\n| **`capi`** | one |')).toBe(true);
	});
});
