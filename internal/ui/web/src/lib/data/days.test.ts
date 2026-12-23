// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { dateFromInput, dateLabel, dateToInput, dayOf, localDay, showDate } from './days';

// A date typed as a day ("2026-12-10") is stored as that day's midnight in UTC.
// West of Greenwich it used to show as the evening before, with a time.
describe('a date with no time is a day', () => {
	test('dayOf tells days from instants', () => {
		expect(dayOf('2026-12-10T00:00:00Z')).toEqual([2026, 12, 10]);
		expect(dayOf('2026-12-10T00:00:00.000Z')).toEqual([2026, 12, 10]);
		expect(dayOf('2026-12-10')).toEqual([2026, 12, 10]);
		expect(dayOf(new Date('2026-12-10T00:00:00Z'))).toEqual([2026, 12, 10]);
		expect(dayOf('2026-12-10T09:30:00Z')).toBeNull();
		expect(dayOf('2026-12-10T00:00:00-03:00')).toBeNull();
		expect(dayOf('soon')).toBeNull();
		expect(dayOf(null)).toBeNull();
	});

	test('it is shown as that day, with no time, in any time zone', () => {
		expect(localDay([2026, 12, 10]).getDate()).toBe(10);
		expect(showDate('2026-12-10T00:00:00Z', 'en')).toBe(
			new Date(2026, 11, 10).toLocaleDateString('en', { dateStyle: 'short' })
		);
		expect(dateLabel('2026-12-10T00:00:00Z', 'en')).toBe('Dec 10');
	});

	test('an instant keeps its time', () => {
		const at = '2026-12-10T15:30:00Z';
		expect(showDate(at, 'en')).toBe(
			new Date(at).toLocaleString('en', { dateStyle: 'short', timeStyle: 'short' })
		);
		expect(dateLabel(at, 'en')).toBe(
			new Date(at).toLocaleString('en', {
				month: 'numeric',
				day: 'numeric',
				hour: 'numeric',
				minute: '2-digit'
			})
		);
		expect(dateLabel('soon', 'en')).toBe('soon');
	});

	test('the form shows a day as that day and saves it back as one', () => {
		expect(dateToInput('2026-12-10T00:00:00Z')).toBe('2026-12-10T00:00');
		expect(dateFromInput('2026-12-10T00:00')).toBe('2026-12-10T00:00:00Z');
		expect(dateFromInput('2026-12-10')).toBe('2026-12-10T00:00:00Z');
		expect(dateFromInput('2026-12-10T08:15')).toBe(new Date('2026-12-10T08:15').toISOString());
		expect(dateToInput('soon')).toBe('');
	});
});
