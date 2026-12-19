// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { clock, dayKey, dayLabel, fullTime, newDay } from './chatTime';

const now = new Date(2026, 11, 19, 14, 40);
const at = (y: number, m: number, d: number, h = 9) => new Date(y, m, d, h, 5).toISOString();

describe('chat dates', () => {
	test('day labels', () => {
		expect(dayLabel(at(2026, 11, 19), 'pt-BR', 'Hoje', 'Ontem', now)).toBe('Hoje');
		expect(dayLabel(at(2026, 11, 18, 23), 'pt-BR', 'Hoje', 'Ontem', now)).toBe('Ontem');
		expect(dayLabel(at(2026, 11, 15), 'en', 'Today', 'Yesterday', now)).toBe('Tuesday');
		expect(dayLabel(at(2026, 10, 2), 'en', 'Today', 'Yesterday', now)).toBe('November 2');
		expect(dayLabel(at(2025, 10, 2), 'en', 'Today', 'Yesterday', now)).toBe('November 2, 2025');
	});
	test('time and keys', () => {
		expect(clock(at(2026, 11, 19), 'pt-BR')).toBe('09:05');
		expect(clock(undefined, 'pt-BR')).toBe('');
		expect(fullTime(undefined, 'en')).toBe('');
		expect(fullTime(at(2026, 11, 19), 'en')).toContain('2026');
		expect(dayKey(undefined)).toBe('');
		expect(dayKey(at(2026, 11, 19))).toBe('2026-12-19');
	});
	test('a label where the day changes', () => {
		const items = [
			{ createdAt: at(2026, 11, 18) },
			{ createdAt: at(2026, 11, 18, 10) },
			{ createdAt: at(2026, 11, 19) },
			{}
		];
		expect(items.map((_, i) => newDay(items, i))).toEqual([true, false, true, false]);
	});
});
