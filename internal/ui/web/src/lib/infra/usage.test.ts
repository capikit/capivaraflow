// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { bytes, cpu, fill, memory } from './usage.js';

describe('usage', () => {
	it('shows CPU and memory compactly', () => {
		expect(cpu(2.345)).toBe('2.3%');
		expect(cpu(152.4)).toBe('152%');
		expect(bytes(85 * 1024 * 1024)).toBe('85 MB');
		expect(bytes(3 * 1024 * 1024 * 1024)).toBe('3.0 GB');
		expect(memory(64 << 20, 256 << 20)).toBe('64 MB / 256 MB');
		expect(memory(64 << 20)).toBe('64 MB');
		expect(fill(64, 256)).toBe(0.25);
		expect(fill(64)).toBeNull();
	});
});
