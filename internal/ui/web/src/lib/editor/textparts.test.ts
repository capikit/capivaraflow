// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { partsOf } from './textparts.js';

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
