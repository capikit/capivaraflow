import type { ColumnType } from '#lib/types.js';
import { i18n } from '#lib/i18n/index.svelte.js';

// Converts stored values to form inputs and back.
export function toInput(type: ColumnType, v: unknown): unknown {
	if (v === null || v === undefined) return type === 'boolean' ? false : '';
	if (type === 'json') return JSON.stringify(v, null, 2);
	if (type === 'date') {
		const d = new Date(String(v));
		if (isNaN(d.getTime())) return '';
		const p = (n: number) => String(n).padStart(2, '0');
		return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
	}
	return v;
}

export function fromInput(type: ColumnType, v: unknown): unknown {
	if (type === 'boolean') return !!v;
	if (v === '' || v === null || v === undefined) return null;
	if (type === 'number') return typeof v === 'number' ? v : Number(String(v).replace(',', '.'));
	if (type === 'date') return new Date(String(v)).toISOString();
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
	if (type === 'date') {
		const d = new Date(String(v));
		return isNaN(d.getTime()) ? String(v) : d.toLocaleString(lang, { dateStyle: 'short', timeStyle: 'short' });
	}
	if (type === 'number' && typeof v === 'number') return v.toLocaleString(lang, { maximumFractionDigits: 6 });
	if (type === 'boolean') return v ? '✓' : '—';
	if (typeof v === 'object') return JSON.stringify(v);
	return String(v);
}
