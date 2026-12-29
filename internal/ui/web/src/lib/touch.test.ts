// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { sends } from './touch';

const enter = { key: 'Enter', shiftKey: false, isComposing: false };

test('Enter sends on a keyboard, and starts a new line on a touch screen', () => {
	expect(sends(enter, false)).toBe(true);
	expect(sends(enter, true)).toBe(false);
	expect(sends({ ...enter, shiftKey: true }, false)).toBe(false);
	// Enter that picks a word while writing in Japanese or Chinese.
	expect(sends({ ...enter, isComposing: true }, false)).toBe(false);
	expect(sends({ ...enter, key: 'a' }, false)).toBe(false);
});
