// Dates of chat messages, the way messaging apps show them: the time under
// each message, and a label for each day (Today, Yesterday, the weekday in
// the last week, else the date).

/** 14:40 (or 2:40 PM), in the given locale. */
export function clock(iso: string | undefined, locale: string): string {
	if (!iso) return '';
	return new Date(iso).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
}

/** The full date and time, for a hint. */
export function fullTime(iso: string | undefined, locale: string): string {
	if (!iso) return '';
	return new Date(iso).toLocaleString(locale, { dateStyle: 'full', timeStyle: 'short' });
}

/** The calendar day of a moment, in local time: 2026-12-19. */
export function dayKey(iso: string | undefined): string {
	if (!iso) return '';
	const d = new Date(iso);
	return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;
}

/** Today, Yesterday, a weekday within the last week, or the date (with the
 *  year only when it is not this one). today and yesterday are the words
 *  in the person's language. */
export function dayLabel(
	iso: string,
	locale: string,
	today: string,
	yesterday: string,
	now = new Date()
): string {
	const d = new Date(iso);
	const start = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
	const days = Math.round((start(now) - start(d)) / 86400000);
	if (days === 0) return today;
	if (days === 1) return yesterday;
	if (days > 1 && days < 7) {
		const w = d.toLocaleDateString(locale, { weekday: 'long' });
		return w.charAt(0).toUpperCase() + w.slice(1);
	}
	return d.toLocaleDateString(locale, {
		day: 'numeric',
		month: 'long',
		...(d.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' })
	});
}

/** Whether a day label goes before item i: its day differs from the one
 *  before it. */
export function newDay<T extends { createdAt?: string }>(items: T[], i: number): boolean {
	if (!items[i]?.createdAt) return false;
	return i === 0 || dayKey(items[i - 1]?.createdAt) !== dayKey(items[i].createdAt);
}
