// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { readLines, severalCopies } from './logs';

describe('logs', () => {
	test('one object on each line; the rest is text', () => {
		expect(readLines('{"copy":"api-1","time":"2026-01-02T03:04:05Z","stream":"stderr","text":"no disk"}\n\nerror: it left\n{"a":1}\n')).toEqual([
			{ copy: 'api-1', time: '2026-01-02T03:04:05Z', stream: 'stderr', text: 'no disk' },
			{ text: 'error: it left' },
			{ text: '{"a":1}' }
		]);
		expect(readLines('')).toEqual([]);
	});
	test('several copies', () => {
		expect(severalCopies(null)).toBe(false);
		expect(severalCopies([{ text: 'a' }])).toBe(false);
		expect(severalCopies([{ copy: 'a', text: 'x' }, { copy: 'a', text: 'y' }])).toBe(false);
		expect(severalCopies([{ copy: 'a', text: 'x' }, { copy: 'b', text: 'y' }])).toBe(true);
	});
});
