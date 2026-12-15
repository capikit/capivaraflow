// A backup schedule as a person picks it, and the cron line the server keeps.
export type Every = 'off' | 'hours' | 'day' | 'week' | 'month' | 'cron';
export type Plan = { every: Every; hours: number; time: string; weekday: number; day: number; cron: string };

export const HOURS = [1, 2, 3, 4, 6, 8, 12];

const pad = (n: number | string) => String(n).padStart(2, '0');

export function parseSchedule(cron: string): Plan {
	const plan: Plan = { every: 'off', hours: 6, time: '03:00', weekday: 0, day: 1, cron: cron.trim() };
	const c = plan.cron;
	if (!c) return plan;
	let m = c.match(/^0 \*\/(\d{1,2}) \* \* \*$/);
	if (m && HOURS.includes(+m[1])) return { ...plan, every: 'hours', hours: +m[1] };
	if (c === '0 * * * *') return { ...plan, every: 'hours', hours: 1 };
	m = c.match(/^(\d{1,2}) (\d{1,2}) (\*|\d{1,2}) \* (\*|[0-7])$/);
	if (m && +m[1] < 60 && +m[2] < 24) {
		const time = `${pad(m[2])}:${pad(m[1])}`;
		if (m[3] === '*' && m[4] === '*') return { ...plan, every: 'day', time };
		if (m[3] === '*') return { ...plan, every: 'week', time, weekday: +m[4] % 7 };
		if (m[4] === '*' && +m[3] >= 1 && +m[3] <= 28) return { ...plan, every: 'month', time, day: +m[3] };
	}
	return { ...plan, every: 'cron' };
}

export function toCron(p: Plan): string {
	const [h, m] = (p.time || '03:00').split(':').map((x) => +x || 0);
	switch (p.every) {
		case 'off':
			return '';
		case 'hours':
			return p.hours === 1 ? '0 * * * *' : `0 */${p.hours} * * *`;
		case 'day':
			return `${m} ${h} * * *`;
		case 'week':
			return `${m} ${h} * * ${p.weekday}`;
		case 'month':
			return `${m} ${h} ${p.day} * *`;
	}
	return p.cron.trim();
}
