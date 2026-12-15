// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import {
	joinArgs,
	splitArgs,
	serviceFromForm,
	serviceToForm,
	jobFromForm,
	jobToForm
} from './resources.js';
import { attempt, pendingRetry, runState, waitingRetries } from './jobs.js';

describe('command lines', () => {
	it('splits on spaces and keeps quoted words together', () => {
		expect(splitArgs(`sh -c "echo hi there" ''`)).toEqual(['sh', '-c', 'echo hi there', '']);
	});
	it('round-trips', () => {
		const args = ['python', '-c', 'print("x y")', ''];
		expect(splitArgs(joinArgs(args))).toEqual(args);
	});
});

describe('application form', () => {
	it('leaves the registry login out unless one is picked', () => {
		expect(serviceFromForm({ name: 'web', image: 'ghcr.io/me/web' }).registry).toBeUndefined();
		expect(serviceFromForm({ name: 'web', image: 'nginx', registry: '' }).registry).toBeUndefined();
		const v = serviceToForm({ name: 'web', image: 'ghcr.io/me/web', registry: 'ghcr' });
		expect(v.registry).toBe('ghcr');
		expect(serviceFromForm(v).registry).toBe('ghcr');
	});
	it('keeps only ports with a container port and publishes those with a server port', () => {
		const s = serviceFromForm({
			name: ' web ',
			image: 'nginx',
			ports: [{ target: 80 }, { target: 81, port: 8081 }, {}],
			readinessType: 'http',
			readinessPath: '/health'
		});
		expect(s.name).toBe('web');
		expect(s.ports).toEqual([{ port: 8081, target: 81, public: false }]);
		expect(s.health).toEqual({ readiness: { type: 'http', path: '/health', port: 80 } });
	});
	it('reads the older one-check form as a readiness check and keeps its port', () => {
		const v = serviceToForm({
			name: 'web',
			image: 'nginx',
			ports: [],
			health: { path: '/health', port: 80 }
		} as any);
		expect(v.readinessType).toBe('http');
		expect(v.readinessPath).toBe('/health');
		expect(v.ports).toEqual([{ target: 80, port: undefined, public: false }]);
		expect(serviceFromForm(v).health).toEqual({
			readiness: { type: 'http', path: '/health', port: 80 }
		});
	});
	it('builds liveness and startup checks and the stop settings', () => {
		const s = serviceFromForm({
			name: 'api',
			image: 'x',
			ports: [{ target: 8080 }],
			livenessType: 'exec',
			livenessCommand: 'cat /tmp/alive',
			livenessPeriod: '10',
			startupType: 'tcp',
			startupFailures: 30,
			stopSignal: ' SIGQUIT ',
			stopTimeoutSec: 30
		});
		expect(s.health).toEqual({
			readiness: { type: 'tcp', port: 8080 },
			liveness: { type: 'exec', command: ['cat', '/tmp/alive'], periodSec: 10 },
			startup: { type: 'tcp', port: 8080, failureThreshold: 30 }
		});
		expect(s.stopSignal).toBe('SIGQUIT');
		expect(s.stopTimeoutSec).toBe(30);
		const back = serviceToForm({ ...(s as any), ports: [] });
		expect(back.readinessType).toBeUndefined();
		expect(back.livenessCommand).toBe('cat /tmp/alive');
		expect(back.startupFailures).toBe(30);
	});
	it('turns env pairs into an object and back', () => {
		const s = serviceFromForm({
			name: 'a',
			image: 'x',
			env: [
				{ name: 'A', value: '1' },
				{ name: ' ', value: 'skip' }
			]
		});
		expect(s.env).toEqual({ A: '1' });
		expect(serviceToForm({ ...(s as any), status: undefined }).env).toEqual([
			{ name: 'A', source: 'value', value: '1' }
		]);
	});
	it('keeps values from connections and files apart from plain values', () => {
		const s = serviceFromForm({
			name: 'a',
			image: 'x',
			env: [
				{ name: 'MODE', value: 'prod' },
				{ name: 'DB_PASSWORD', source: 'connection', secret: 'main-db', key: ' password ' }
			],
			files: [
				{ path: '/etc/a.conf', content: 'x=1', mode: '' },
				{ path: 'db', source: 'connection', secret: 'main-db', key: 'password' },
				{ path: ' ' }
			]
		});
		expect(s.env).toEqual({ MODE: 'prod' });
		expect(s.secretEnv).toEqual({ DB_PASSWORD: { secret: 'main-db', key: 'password' } });
		expect(s.files).toEqual([
			{ path: '/etc/a.conf', content: 'x=1', mode: undefined },
			{ path: 'db', secret: 'main-db', key: 'password', mode: undefined }
		]);
		const back = serviceToForm({ ...(s as any), status: undefined });
		expect(back.env.map((r: any) => r.source)).toEqual(['connection', 'value']);
		expect(back.files[1].source).toEqual('connection');
	});
	it('keeps the rollout settings, leaving the defaults out', () => {
		const fresh = serviceToForm();
		expect(fresh.autoRollback).toBe(true);
		const s = serviceFromForm({ ...fresh, name: 'a', image: 'x' });
		expect(s.progressDeadlineSec).toBeUndefined();
		expect(s.autoRollback).toBeUndefined();
		const off = serviceFromForm({
			name: 'a',
			image: 'x',
			progressDeadlineSec: '120',
			autoRollback: false
		});
		expect(off.progressDeadlineSec).toBe(120);
		expect(off.autoRollback).toBe(false);
		const back = serviceToForm({ ...(off as any), status: undefined });
		expect(back.progressDeadlineSec).toBe(120);
		expect(back.autoRollback).toBe(false);
	});
});

describe('job form', () => {
	it('keeps retries, concurrency and the kept runs, leaving the defaults out', () => {
		const j = jobFromForm({
			name: 'n',
			image: 'alpine',
			retries: '3',
			concurrency: 'queue',
			historyLimit: '10'
		});
		expect([j.retries, j.concurrency, j.historyLimit]).toEqual([3, 'queue', 10]);
		const plain = jobFromForm({ name: 'n', image: 'alpine' });
		expect([plain.retries, plain.concurrency, plain.historyLimit]).toEqual([0, 'skip', undefined]);
		const v = jobToForm({ ...(j as any), historyLimit: 50, retries: 0 });
		expect([v.retries, v.concurrency, v.historyLimit]).toEqual([undefined, 'queue', undefined]);
	});
});

describe('job runs', () => {
	const run: any = {
		id: 'r',
		jobId: 'j',
		trigger: 'manual',
		status: 'error',
		exitCode: 1,
		startedAt: ''
	};
	it('shows the attempt of a job with retries only', () => {
		expect(attempt({ ...run, attempt: 2, attempts: 4 })).toEqual({ n: 2, total: 4 });
		expect(attempt({ ...run, attempt: 1, attempts: 1 })).toBeNull();
	});
	it('shows a failed attempt as retrying until its next attempt starts', () => {
		const retryAt = '2026-01-01T00:00:00Z';
		const first = { ...run, id: 'a', attempt: 1, attempts: 3, retryAt };
		const second = { ...run, id: 'b', attempt: 2, attempts: 3, retryOf: 'a', retryAt };
		expect(pendingRetry(first, true)).toBe(true);
		expect([...waitingRetries([first])]).toEqual(['a']);
		expect([...waitingRetries([second, first])]).toEqual(['b']);
		expect(runState(first, true).label).toBe('Retrying');
		expect(runState(first, false).label).toBe('Failed');
	});
});
