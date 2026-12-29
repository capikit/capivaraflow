// Markdown for what a model or a person wrote (assistant messages, notes,
// app texts, release notes): the usual syntax (headings, lists inside
// lists, tables, quotes, task lists, code blocks, links), rendered to HTML
// and then cleaned, since the text is never trusted. Code blocks get a
// header with their language and a copy button (see copyCode).
import { Marked, type Tokens } from 'marked';
import DOMPurify from 'dompurify';
import { toast } from 'svelte-sonner';
import { ownHref } from '#lib/apps/mount.js';
import { toClipboard } from '#lib/copy.js';
import { t } from '#lib/i18n/index.svelte.js';
import { plain, wideTable } from './textparts.js';

function esc(s: string) {
	return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/** How the text being rendered reaches its own headings and pages, if it can. */
let own: { anchor: (text: string) => string; link: (href: string) => string | undefined } | undefined;

/** The kinds of a note set apart: a quote that begins with [!TIP], as many
 *  Markdown readers write it. */
const NOTES: Record<string, string> = { note: 'note', info: 'note', tip: 'tip', important: 'warning', warning: 'warning', caution: 'danger', danger: 'danger' };

const md = new Marked({
	gfm: true,
	breaks: true,
	renderer: {
		// HTML written in the text is shown as it was typed, never run.
		html({ text }: Tokens.HTML | Tokens.Tag) {
			return esc(text);
		},
		heading(this: { parser: { parseInline(tokens: Tokens.Generic[]): string } }, h: Tokens.Heading) {
			const id = own ? ` id="${own.anchor(plain(h.tokens))}"` : '';
			return `<h${h.depth}${id}>${this.parser.parseInline(h.tokens)}</h${h.depth}>`;
		},
		// A task list shows a drawn box: nothing to press in a message.
		checkbox({ checked }: Tokens.Checkbox) {
			return `<span class="md-check${checked ? ' md-checked' : ''}" aria-hidden="true"></span>`;
		},
		code({ text, lang }: Tokens.Code) {
			const name = (lang ?? '').trim().split(/\s+/)[0];
			const words = /^(text|plain|txt|plaintext)$/i.test(name);
			// Sentences are read whole; what stands in columns keeps them and scrolls.
			const wraps = words && !/\S {2,}\S/.test(text);
			return (
				`<div class="md-code"><div class="md-code-head"><span>${words ? '' : esc(name)}</span>` +
				`<button type="button" data-copy-code>${esc(t('Copy'))}</button></div>` +
				`<pre${wraps ? ' data-wrap' : ''}><code data-lang="${esc(name.toLowerCase())}">${esc(text)}</code></pre></div>`
			);
		},
		// An option such as --image is not split after its dashes.
		codespan({ text }: Tokens.Codespan) {
			return `<code>${esc(text).replace(/(^|\s)(--[\w-]+)/g, '$1<span class="md-whole">$2</span>')}</code>`;
		},
		blockquote(this: { parser: { parse(tokens: Tokens.Generic[]): string } }, quote: Tokens.Blockquote) {
			const m = /^\s*\[!(\w+)\][ \t]*(?:\n|$)/.exec(quote.text);
			const kind = NOTES[m?.[1].toLowerCase() ?? ''];
			if (!kind) return `<blockquote>${this.parser.parse(quote.tokens)}</blockquote>`;
			const body = this.parser.parse(md.lexer(quote.text.slice(m![0].length)));
			return `<div class="md-note" data-note="${kind}"><p class="md-note-title">${esc(t('note.' + kind))}</p>${body}</div>`;
		},
		// A list that goes on after a picture or a block of code keeps counting.
		list(this: { listitem(item: Tokens.ListItem): string }, list: Tokens.List) {
			const items = list.items.map((i) => this.listitem(i)).join('');
			if (!list.ordered) return `<ul>${items}</ul>`;
			const from = Number(list.start) || 1;
			return `<ol${from === 1 ? '' : ` start="${from}"`} style="--from: ${from - 1}">${items}</ol>`;
		},
		image({ href, text }: Tokens.Image) {
			return `<img src="${esc(ownHref(href))}" alt="${esc(text)}">`;
		},
		// A wide table scrolls inside its own box instead of widening the chat.
		// The page of a site shows it row by row on a phone (reading.css), each
		// cell after the name of its column.
		table(this: { parser: { parseInline(tokens: Tokens.Generic[]): string } }, token: Tokens.Table) {
			const names = token.header.map((c) => plain(c.tokens).trim());
			const cell = (c: Tokens.TableCell, tag: string, column = '') =>
				`<${tag}${c.align ? ` style="text-align:${c.align}"` : ''}${column ? ` data-column="${esc(column)}"` : ''}>${this.parser.parseInline(c.tokens)}</${tag}>`;
			const head = '<tr>' + token.header.map((c) => cell(c, 'th')).join('') + '</tr>';
			const body = token.rows.map((r) => '<tr>' + r.map((c, i) => cell(c, 'td', i ? names[i] : '')).join('') + '</tr>').join('');
			return `<div class="md-table"${wideTable(token) ? ' data-rows' : ''}><table><thead>${head}</thead><tbody>${body}</tbody></table></div>`;
		}
	}
});

// Links open in another tab and never hand this page to the one they open.
DOMPurify.addHook('afterSanitizeAttributes', (node) => {
	if (node.tagName === 'A') {
		const href = node.getAttribute('href') ?? '';
		const inner = own?.link(href);
		if (inner || href) node.setAttribute('href', inner || ownHref(href));
		if (inner) return;
		node.setAttribute('target', '_blank');
		node.setAttribute('rel', 'noopener noreferrer');
	}
});

const REFUSED = ['style', 'form', 'input', 'textarea', 'select', 'iframe', 'video', 'audio'];

/** within: for a text that is part of a site, how its headings are named and
 *  its links to other parts of the site resolved (those open in place).
 *  pictures: the text was written by whoever makes the site, so the pictures
 *  it names are loaded. What a model says in a chat never loads one: asking
 *  for its address would tell somebody else what was in the conversation. */
export function markdown(src: string, within?: typeof own, pictures = false): string {
	own = within;
	try {
		const html = md.parse(src ?? '', { async: false }) as string;
		return DOMPurify.sanitize(html, {
			USE_PROFILES: { html: true },
			FORBID_TAGS: pictures ? REFUSED : [...REFUSED, 'img'],
			ALLOWED_URI_REGEXP: /^(?:https?:|mailto:|#|\/)/i,
			ADD_ATTR: ['data-copy-code', 'target'],
			ADD_URI_SAFE_ATTR: ['start']
		});
	} finally {
		own = undefined;
	}
}

/** Svelte action for a container of rendered Markdown: makes the copy
 *  button of its code blocks work. */
export function mdActions(node: HTMLElement) {
	const onClick = (e: MouseEvent) => {
		const btn = (e.target as HTMLElement | null)?.closest?.('[data-copy-code]') as HTMLElement | null;
		if (!btn || !node.contains(btn)) return;
		const code = btn.closest('.md-code')?.querySelector('pre code')?.textContent ?? '';
		toClipboard(code).then(
			() => {
				btn.textContent = t('Copied');
				setTimeout(() => (btn.textContent = t('Copy')), 1500);
			},
			() => toast.error(t('copy.refused'))
		);
	};
	node.addEventListener('click', onClick);
	return { destroy: () => node.removeEventListener('click', onClick) };
}
