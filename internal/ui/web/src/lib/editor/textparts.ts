// A Markdown text taken apart: its headings and the plain words under each,
// for a table of contents and a search. Drawing it is markdown.ts.
import { Marked, type Tokens } from 'marked';

const marked = new Marked({ gfm: true });

/** The words of a heading, without its marks. */
export function plain(tokens: Tokens.Generic[]): string {
	return tokens.map((x) => (x.tokens ? plain(x.tokens) : (x.text ?? ''))).join('');
}

/** Whether a table does not fit a phone side by side: it has three columns or
 *  more, or code, which does not get narrower. */
export function wideTable(token: Tokens.Table): boolean {
	const code = (tokens: Tokens.Generic[]): boolean => tokens.some((x) => x.type === 'codespan' || code(x.tokens ?? []));
	return token.header.length > 2 || token.rows.flat().some((c) => code(c.tokens));
}

/** A part of a text: a heading (depth 0 and no words before the first one)
 *  and the plain words under it. */
export interface TextPart {
	depth: number;
	heading: string;
	words: string;
}

/** A text as its headings and the words under each, for a table of contents
 *  and a search. */
export function partsOf(src: string): TextPart[] {
	const out: TextPart[] = [{ depth: 0, heading: '', words: '' }];
	for (const token of marked.lexer(src ?? '')) {
		if (token.type === 'heading') out.push({ depth: token.depth, heading: plain(token.tokens ?? []).trim(), words: '' });
		else out[out.length - 1].words += ' ' + words(token);
	}
	return out
		.map((p) => ({ ...p, words: p.words.replace(/\[!\w+\]/g, ' ').replace(/\s+/g, ' ').trim() }))
		.filter((p) => p.heading || p.words);
}

function words(token: Tokens.Generic): string {
	if (token.type === 'html' || token.type === 'space') return ' ';
	if (token.type === 'table') return [token.header, ...token.rows].flat().map((c: Tokens.TableCell) => plain(c.tokens)).join(' · ');
	const inside = (token.items ?? token.tokens) as Tokens.Generic[] | undefined;
	const block = ['list', 'list_item', 'blockquote', 'paragraph'].includes(token.type);
	return inside ? inside.map(words).join(block && token.type !== 'paragraph' ? ' ' : '') : token.type === 'br' ? ' ' : (token.text ?? '');
}
