// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { after, goesOn, soon } from './runs';
import type { ExecutionSummary } from './types';

const run = (id: string, minute: number, status: ExecutionSummary['status'] = 'success'): ExecutionSummary => ({
	id, status, workflowId: 'w', workflowName: 'Orders', mode: 'manual', startedAt: null, finishedAt: null,
	createdAt: `2026-12-29T10:${String(minute).padStart(2, '0')}:00.${minute}Z`
});
const ids = (list: ExecutionSummary[]) => list.map((e) => e.id).join(' ');

describe('the rows after the ones read again', () => {
	const shown = [run('e', 50), run('d', 40), run('c', 30), run('b', 20), run('a', 10)];

	test('older pages stay, also when new runs came', () => {
		expect(ids(after([run('f', 55), run('e', 50), run('d', 40)], shown))).toBe('c b a');
	});
	test('a run that no longer fits the filter goes', () => {
		expect(ids(after([run('e', 50), run('c', 30)], shown))).toBe('b a');
	});
	test('nothing read, nothing stays', () => {
		expect(after([], shown)).toEqual([]);
	});
	test('runs of the same instant are not lost', () => {
		const twins = [run('y', 30), run('x', 30)];
		expect(ids(after([run('y', 30)], twins))).toBe('x');
	});
});

test('what may still change', () => {
	expect((['queued', 'running', 'waiting', 'success', 'error', 'canceled'] as const).filter((status) => goesOn({ status }))).toEqual(['queued', 'running', 'waiting']);
});

describe('soon', () => {
	const pause = (ms: number) => new Promise((r) => setTimeout(r, ms));

	test('once for all that is asked in a moment', async () => {
		let n = 0;
		const s = soon(async () => n++, 5);
		s.ask();
		s.ask();
		s.ask();
		expect(n).toBe(0);
		await pause(20);
		expect(n).toBe(1);
	});
	test('what is asked meanwhile comes after it, not beside it', async () => {
		let now = 0;
		let most = 0;
		let n = 0;
		const s = soon(async () => {
			n++;
			most = Math.max(most, ++now);
			await pause(20);
			now--;
		}, 1);
		s.ask();
		await pause(10);
		s.ask();
		s.ask();
		await pause(80);
		expect([n, most]).toEqual([2, 1]);
	});
	test('one that fails does not stop the next', async () => {
		let n = 0;
		const s = soon(async () => {
			n++;
			throw new Error('offline');
		}, 1);
		s.ask();
		await pause(15);
		s.ask();
		await pause(15);
		expect(n).toBe(2);
	});
	test('stop takes back what was asked', async () => {
		let n = 0;
		const s = soon(async () => n++, 5);
		s.ask();
		s.stop();
		await pause(20);
		expect(n).toBe(0);
	});
});
