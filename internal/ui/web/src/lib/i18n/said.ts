// What the server answers comes in English. said.json holds the pt-BR and es
// versions of the messages people meet most, keyed by the English text, as
// nodes.json does for the steps ({1} stands for what the server writes there;
// a Go test keeps the two in step). One nobody translated shows in English.
import { dict } from './dict';
import type { Locale } from './index.svelte.js';
import saidTexts from './said.json';

const texts = saidTexts as unknown as Record<string, [string, string]>;
const place = /\{\d\}/;
const patterns = Object.entries(texts)
	.filter(([en]) => place.test(en))
	.map(([en, row]) => ({
		re: new RegExp('^' + en.split(/\{\d\}/).map((s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('"?(.+?)"?') + '$', 's'),
		row,
		/** what follows a colon at the end is the reason: a message of its own */
		reason: /: \{(\d)\}$/.exec(en)?.[1]
	}));

/** The fields people fill in, by the name they have in the API. */
const fields: Record<string, string> = { name: 'Name', email: 'E-mail', password: 'Password', apiKey: 'API key', baseUrl: 'Base URL' };

/** A message as a sentence of its own: the server writes them in lower case. */
export const sentence = (s: string) => s[0].toUpperCase() + s.slice(1);

/** A message of the server in a language; field is the one it is about. */
export function said(message: string, field: string | undefined, locale: Locale): string {
	const i = locale === 'en' ? 0 : locale === 'pt-BR' ? 1 : 2;
	const bare = field && message.startsWith(field + ': ') ? message.slice(field.length + 2) : message;
	if (field && bare === 'required' && fields[field]) return dict['said.required'][i].replace('{field}', dict[fields[field]][i]);
	if (texts[bare]) return i ? texts[bare][i - 1] : sentence(bare);
	if (!i) return message;
	// A line of a file, a table: where it was, then what.
	const line = /^line (\d+): (.+)$/s.exec(bare);
	if (line) return dict['said.line'][i].replace('{n}', line[1]).replace('{what}', said(line[2], '', locale));
	const table = /^table "?[^":]+"?: (.+)$/s.exec(bare);
	if (table) {
		const inside = said(table[1], '', locale);
		return inside === table[1] ? message : inside;
	}
	for (const { re, row, reason } of patterns) {
		const m = re.exec(bare);
		if (m) return row[i - 1].replace(/\{(\d)\}/g, (_, k) => (k === reason ? said(m[k], '', locale) : m[k]));
	}
	return message;
}
