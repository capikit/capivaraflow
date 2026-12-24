// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { remedy, stretches, type Stop, type Why } from './why.js';

const stop = (what: Stop['what'], state: Stop['state'] = 'ok'): Stop => ({ what, state, code: what, text: what });
const why = (solve?: Partial<Why['solve']>): Why => ({
	kind: 'container',
	name: 'site',
	works: false,
	path: [],
	solve: solve && { code: 'x', text: 'x', ...solve }
});

describe('the path', () => {
	it('has a stretch for each way in and one for what answers', () => {
		const p = [stop('domain'), stop('https'), stop('firewall'), stop('port'), stop('firewall'), stop('copies')];
		expect(stretches(p).map((s) => s.map((x) => x.what).join(' '))).toEqual(['domain https firewall', 'port firewall', 'copies']);
		expect(stretches([])).toEqual([]);
	});
});

describe('the button that solves it', () => {
	it('acts, changes, opens the form or goes to the other one', () => {
		expect(remedy(why({ kind: 'container', name: 'db', action: 'start' }))).toBe('act');
		expect(remedy(why({ kind: 'container', name: 'site', set: { memoryMb: 64 } }))).toBe('set');
		expect(remedy(why({ kind: 'container', name: 'site' }))).toBe('edit');
		expect(remedy(why({ kind: 'secret', name: 'key' }))).toBe('go');
		expect(remedy(why({}))).toBe(null);
		expect(remedy(why())).toBe(null);
	});
});
