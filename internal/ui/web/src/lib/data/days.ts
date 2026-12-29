// A date column holds instants, kept in UTC. A value typed as a day with no time
// ("2026-12-10") is kept as that day's midnight in UTC: shown as an instant it
// would read as the evening before in every time zone west of Greenwich. So a
// value at exactly midnight UTC is taken as a day and shown as one, with no time.
const dayRe = /^(\d{4})-(\d\d)-(\d\d)(T00:00(:00(\.0+)?)?(Z|\+00:00))?$/;
const pad = (n: number) => String(n).padStart(2, '0');

/** The year, month and day of a value that is a whole day, or null. */
export function dayOf(v: unknown): [number, number, number] | null {
	const iso =
		v instanceof Date
			? isNaN(v.getTime())
				? ''
				: v.toISOString()
			: typeof v === 'string'
				? v
				: '';
	const m = dayRe.exec(iso);
	return m ? [+m[1], +m[2], +m[3]] : null;
}

/** A whole day as a Date at the reader's own midnight, so axes and labels name that day. */
export function localDay(day: [number, number, number]): Date {
	return new Date(day[0], day[1] - 1, day[2]);
}

/** A date value as text: the day alone when it is a whole day, else date and time. */
export function showDate(v: unknown, lang: string): string {
	const day = dayOf(v);
	if (day) return localDay(day).toLocaleDateString(lang, { dateStyle: 'short' });
	const d = new Date(String(v));
	return isNaN(d.getTime())
		? String(v)
		: d.toLocaleString(lang, { dateStyle: 'short', timeStyle: 'short' });
}

/** Parts of a date in the reader's order, and nothing between them: "Dec 12",
 *  "12 dez", "dez 2026". */
function inShort(d: Date, lang: string, parts: Intl.DateTimeFormatOptions): string {
	return new Intl.DateTimeFormat(lang, parts)
		.formatToParts(d)
		.filter((p) => p.type !== 'literal')
		.map((p) => p.value.replace('.', ''))
		.join(' ');
}

/** The point of a chart over time, named by the first day of its day, week,
 *  month or year (by). With long, a day says its year too. */
export function periodLabel(first: Date, by: string, lang: string, long = false): string {
	if (by === 'year') return String(first.getFullYear());
	if (by === 'month') return inShort(first, lang, { month: 'short', year: 'numeric' });
	return inShort(first, lang, { day: 'numeric', month: 'short', ...(long ? { year: 'numeric' } : {}) });
}

/** A date value as a short label for a chart. */
export function dateLabel(v: unknown, lang: string): string {
	const day = dayOf(v);
	if (day) return periodLabel(localDay(day), 'day', lang);
	const d = new Date(String(v));
	// No year: many labels share one axis.
	return isNaN(d.getTime())
		? String(v)
		: d.toLocaleString(lang, {
				month: 'numeric',
				day: 'numeric',
				hour: 'numeric',
				minute: '2-digit'
			});
}

/** A stored date as the value of a datetime-local input ('' when it is not a date). */
export function dateToInput(v: unknown): string {
	const day = dayOf(v);
	if (day) return `${day[0]}-${pad(day[1])}-${pad(day[2])}T00:00`;
	const d = new Date(String(v));
	if (isNaN(d.getTime())) return '';
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** What a datetime-local input holds, as the stored form. Midnight there is a
 *  day with no time: kept as that day, not as an instant of the reader's zone. */
export function dateFromInput(v: unknown): string {
	const day = /^(\d{4}-\d\d-\d\d)(T00:00(:00)?)?$/.exec(String(v));
	return day ? `${day[1]}T00:00:00Z` : new Date(String(v)).toISOString();
}

/** The reader's time zone, by its name ("America/Sao_Paulo"). */
export const timezone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
