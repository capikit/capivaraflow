// A schedule as a person picks it (every day, weekdays, some days, once a
// week or a month, every few hours, or a cron line), and the cron line the
// server keeps: minute hour day-of-month month day-of-week, server-local.
import { t, i18n } from '#lib/i18n/index.svelte.js';

export type Every = 'off' | 'hours' | 'day' | 'weekdays' | 'days' | 'week' | 'month' | 'cron';
/** A day of the month; L is the last one, whichever that is, and LW the last from Monday to Friday. */
export type MonthDay = number | 'L' | 'LW';
export type Plan = { every: Every; hours: number; time: string; weekday: number; days: number[]; day: MonthDay; cron: string };

export const HOURS = [1, 2, 3, 4, 6, 8, 12];
// Monday first; cron counts Sunday as 0.
export const WEEK = [1, 2, 3, 4, 5, 6, 0];

const pad = (n: number | string) => String(n).padStart(2, '0');

// The days a weekday field names, when it is only numbers, lists and ranges.
function weekdayField(f: string): number[] | null {
	const out = new Set<number>();
	for (const part of f.split(',')) {
		const m = part.match(/^([0-7])(?:-([0-7]))?$/);
		if (!m) return null;
		const a = +m[1];
		const b = m[2] === undefined ? a : +m[2];
		if (b < a) return null;
		for (let d = a; d <= b; d++) out.add(d % 7);
	}
	return [...out].sort((x, y) => x - y);
}

/** Reads a cron line into the plan that says it; `allowed` limits the choices (anything else is Custom). */
export function parseSchedule(cron: string, allowed?: Every[]): Plan {
	const c = cron.trim().split(/\s+/).join(' ');
	const plan: Plan = { every: 'off', hours: 6, time: '03:00', weekday: 1, days: [1, 2, 3, 4, 5], day: 1, cron: c };
	const ok = (p: Plan): Plan => (!allowed || allowed.includes(p.every) ? p : { ...p, every: 'cron' });
	if (!c) return allowed && !allowed.includes('off') ? { ...plan, every: 'day' } : plan;
	let m = c.match(/^0 \*\/(\d{1,2}) \* \* \*$/);
	if (m && HOURS.includes(+m[1])) return ok({ ...plan, every: 'hours', hours: +m[1] });
	if (c === '0 * * * *') return ok({ ...plan, every: 'hours', hours: 1 });
	m = c.match(/^(\d{1,2}) (\d{1,2}) (\*|LW?|\d{1,2}) \* (\S+)$/i);
	if (m && +m[1] < 60 && +m[2] < 24) {
		const time = `${pad(m[2])}:${pad(m[1])}`;
		const end = m[3].toUpperCase();
		if (end === 'L' || end === 'LW') {
			if (m[4] === '*') return ok({ ...plan, every: 'month', time, day: end });
		} else if (m[3] !== '*') {
			if (m[4] === '*' && +m[3] >= 1 && +m[3] <= 28) return ok({ ...plan, every: 'month', time, day: +m[3] });
		} else if (m[4] === '*') {
			return ok({ ...plan, every: 'day', time });
		} else {
			const days = weekdayField(m[4]);
			if (days?.length === 7) return ok({ ...plan, every: 'day', time });
			if (days?.join() === '1,2,3,4,5') return ok({ ...plan, every: 'weekdays', time, days });
			if (days?.length === 1) return ok({ ...plan, every: 'week', time, weekday: days[0], days });
			if (days && days.length > 1) return ok({ ...plan, every: 'days', time, days });
		}
	}
	return { ...plan, every: 'cron' };
}

/** The cron line of a plan ('' for off). */
export function toCron(p: Plan): string {
	const [h, m] = (p.time || '03:00').split(':').map((x) => +x || 0);
	switch (p.every) {
		case 'off':
			return '';
		case 'hours':
			return p.hours === 1 ? '0 * * * *' : `0 */${p.hours} * * *`;
		case 'day':
			return `${m} ${h} * * *`;
		case 'weekdays':
			return `${m} ${h} * * 1-5`;
		case 'days': {
			const days = [...new Set(p.days.map((d) => d % 7))].sort((x, y) => x - y);
			return `${m} ${h} * * ${days.length === 7 ? '*' : days.join(',')}`;
		}
		case 'week':
			return `${m} ${h} * * ${p.weekday % 7}`;
		case 'month':
			return `${m} ${h} ${p.day} * *`;
	}
	return p.cron.trim().split(/\s+/).join(' ');
}

/** Whether the plan can be saved: some day picked, a cron line written. */
export function planReady(p: Plan): boolean {
	if (p.every === 'days') return p.days.length > 0;
	if (p.every === 'cron') return p.cron.trim() !== '';
	return true;
}

/** A day of the week (cron number) in the panel's language. */
export function weekdayName(d: number, width: 'long' | 'short' = 'long'): string {
	// 2023-01-01 was a Sunday (cron day 0).
	return new Date(Date.UTC(2023, 0, 1 + (d % 7))).toLocaleDateString(i18n.locale, { weekday: width, timeZone: 'UTC' });
}

function list(words: string[]): string {
	return new Intl.ListFormat(i18n.locale, { style: 'long', type: 'conjunction' }).format(words);
}

/** A cron line in plain words; anything unusual is shown as the line itself. */
export function describeSchedule(cron: string): string {
	const p = parseSchedule(cron);
	switch (p.every) {
		case 'hours':
			return t(p.hours === 1 ? 'schedule.say.hours.one' : 'schedule.say.hours', { n: p.hours });
		case 'day':
			return t('schedule.say.daily', { time: p.time });
		case 'weekdays':
			return t('schedule.say.weekdays', { time: p.time });
		case 'days':
			return t('schedule.say.days', { days: list(WEEK.filter((d) => p.days.includes(d)).map((d) => weekdayName(d))), time: p.time });
		case 'week':
			return t('schedule.say.weekly', { day: weekdayName(p.weekday), time: p.time });
		case 'month':
			if (p.day === 'L') return t('schedule.say.monthEnd', { time: p.time });
			if (p.day === 'LW') return t('schedule.say.monthLastWeekday', { time: p.time });
			return t('schedule.say.monthly', { day: p.day, time: p.time });
	}
	return t('schedule.say.cron', { cron: p.cron });
}

/**
 * A time the server sent (RFC 3339 with its own offset) written as the
 * server's clock reads it, whatever the browser's time zone: "Mon 21 Dec, 04:00".
 */
export function serverClock(iso: string): string {
	const m = iso.match(/^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/);
	if (!m) return iso;
	const d = new Date(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]));
	return d.toLocaleString(i18n.locale, {
		weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC'
	});
}
