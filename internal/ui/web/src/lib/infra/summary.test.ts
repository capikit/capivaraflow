// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { readSummary } from './summary';

describe('summaries of the server', () => {
	test('the ones with words of their own', () => {
		expect(readSummary('2 running')).toEqual({ key: 'infra.said.running', vars: { n: '2' }, paused: false });
		expect(readSummary('last run: success (paused)')).toEqual({ key: 'infra.said.lastRun', vars: { status: 'success' }, paused: true });
		expect(readSummary('never ran')?.key).toBe('infra.said.neverRan');
		expect(readSummary('1 key')?.key).toBe('infra.said.key');
		expect(readSummary('12 keys')?.vars).toEqual({ n: '12' });
		expect(readSummary('empty')?.key).toBe('infra.said.empty');
	});
	test('the rest stays as it came', () => {
		expect(readSummary('12.3 MB of 2048 MB')).toBeNull();
		expect(readSummary('')).toBeNull();
	});
});
