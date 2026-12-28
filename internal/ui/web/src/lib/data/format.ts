import type { ColumnType } from '#lib/types.js';
import { i18n, t } from '#lib/i18n/index.svelte.js';
import { dateFromInput, dateToInput, showDate } from './days.js';

// Converts stored values to form inputs and back.
export function toInput(type: ColumnType, v: unknown): unknown {
	if (v === null || v === undefined) return type === 'boolean' ? false : '';
	if (type === 'json') return JSON.stringify(v, null, 2);
	if (type === 'date') return dateToInput(v);
	return v;
}

export function fromInput(type: ColumnType, v: unknown): unknown {
	if (type === 'boolean') return !!v;
	if (v === '' || v === null || v === undefined) return null;
	if (type === 'number') return typeof v === 'number' ? v : Number(String(v).replace(',', '.'));
	if (type === 'date') return dateFromInput(v);
	if (type === 'json') {
		try {
			return JSON.parse(String(v));
		} catch {
			throw new Error('JSON: ' + String(v).slice(0, 40));
		}
	}
	return v;
}

/** A cell as text, in the reader's locale. */
export function show(type: ColumnType | undefined, v: unknown): string {
	if (v === null || v === undefined || v === '') return '';
	const lang = i18n.locale;
	if (type === 'date') return showDate(v, lang);
	if (type === 'number' && typeof v === 'number') return v.toLocaleString(lang, { maximumFractionDigits: 6 });
	if (type === 'boolean') return t(v ? 'Yes' : 'No');
	if (typeof v === 'object') return JSON.stringify(v);
	return String(v);
}
