// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { joinArgs, splitArgs, serviceFromForm, serviceToForm } from './resources.js';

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
	it('keeps only ports with a container port and publishes those with a server port', () => {
		const s = serviceFromForm({
			name: ' web ',
			image: 'nginx',
			ports: [{ target: 80 }, { target: 81, port: 8081 }, {}],
			healthPath: '/health'
		});
		expect(s.name).toBe('web');
		expect(s.ports).toEqual([{ port: 8081, target: 81, public: false }]);
		expect(s.health).toEqual({ path: '/health', port: 80 });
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
			{ name: 'A', value: '1' }
		]);
	});
});
