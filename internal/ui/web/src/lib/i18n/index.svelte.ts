// Small runtime i18n: one table, three locales. Keys read as English so a
// missing translation still makes sense.
import { dict } from './dict';
import nodeTexts from './nodes.json';
import infraTexts from './infra.json';

export type Locale = 'en' | 'pt-BR' | 'es';
export const locales: { id: Locale; label: string }[] = [
	{ id: 'en', label: 'English' },
	{ id: 'pt-BR', label: 'Português (Brasil)' },
	{ id: 'es', label: 'Español' }
];
const idx: Record<Locale, number> = { en: 0, 'pt-BR': 1, es: 2 };

function detect(): Locale {
	const saved = typeof localStorage !== 'undefined' ? localStorage.getItem('capivaraflow.locale') : null;
	if (saved && saved in idx) return saved as Locale;
	const nav = typeof navigator !== 'undefined' ? navigator.language : 'en';
	if (nav.startsWith('pt')) return 'pt-BR';
	if (nav.startsWith('es')) return 'es';
	return 'en';
}

export const i18n = $state({ locale: detect() });

export function setLocale(l: Locale) {
	i18n.locale = l;
	localStorage.setItem('capivaraflow.locale', l);
	document.documentElement.lang = l;
}

/** Translate a key; {name} placeholders are replaced from vars. */
export function t(key: string, vars?: Record<string, string | number>): string {
	const row = dict[key];
	let s = row ? (row[idx[i18n.locale]] ?? row[0]) : key;
	if (vars) for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
	return s;
}

// Texts of the step catalog come from the server in English; nodes.json holds
// their pt-BR and es versions, keyed by the English text, and modules/*.json
// those of the modules that come with capivaraflow (Go tests keep both
// complete; modules installed by hand fall back to English).
// One file per group of modules under ./modules, so groups are written apart.
const moduleTexts = Object.assign(
	{},
	...Object.values(import.meta.glob<Record<string, [string, string]>>('./modules/*.json', { eager: true, import: 'default' }))
) as Record<string, [string, string]>;
const nodeDict = {
	...moduleTexts,
	...(nodeTexts as unknown as Record<string, [string, string]>),
	...(infraTexts as unknown as Record<string, [string, string]>)
};
export function tn<T extends string | undefined>(s: T): T {
	const i = idx[i18n.locale];
	if (!s || !i) return s;
	return (nodeDict[s]?.[i - 1] ?? s) as T;
}

export function relTime(iso: string | null | undefined): string {
	if (!iso) return '';
	const d = new Date(iso).getTime();
	const diff = (d - Date.now()) / 1000;
	const rtf = new Intl.RelativeTimeFormat(i18n.locale, { numeric: 'auto' });
	const a = Math.abs(diff);
	if (a < 60) return rtf.format(Math.round(diff), 'second');
	if (a < 3600) return rtf.format(Math.round(diff / 60), 'minute');
	if (a < 86400) return rtf.format(Math.round(diff / 3600), 'hour');
	if (a < 86400 * 30) return rtf.format(Math.round(diff / 86400), 'day');
	return new Date(iso).toLocaleDateString(i18n.locale);
}

export function duration(ms: number): string {
	if (ms < 1000) return `${ms} ms`;
	if (ms < 60000) return `${(ms / 1000).toFixed(1)} s`;
	return `${Math.floor(ms / 60000)} min ${Math.round((ms % 60000) / 1000)} s`;
}

/** A number written the user's way (1,234 or 1.234). */
export function n(v: number): string {
	return v.toLocaleString(i18n.locale);
}
