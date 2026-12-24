// Markdown for what a model or a person wrote (assistant messages, notes,
// app texts, release notes): the usual syntax (headings, lists inside
// lists, tables, quotes, task lists, code blocks, links), rendered to HTML
// and then cleaned, since the text is never trusted. Code blocks get a
// header with their language and a copy button (see copyCode).
import { Marked, type Tokens } from 'marked';
import DOMPurify from 'dompurify';
import { t } from '#lib/i18n/index.svelte.js';

function esc(s: string) {
	return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/** How the text being rendered reaches its own headings and pages, if it can. */
let own: { anchor: (text: string) => string; link: (href: string) => string | undefined } | undefined;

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
			return (
				`<div class="md-code"><div class="md-code-head"><span>${esc(name)}</span>` +
				`<button type="button" data-copy-code>${esc(t('Copy'))}</button></div>` +
				`<pre><code>${esc(text)}</code></pre></div>`
			);
		},
		// A wide table scrolls inside its own box instead of widening the chat.
		table(this: { parser: { parseInline(tokens: Tokens.Generic[]): string } }, token: Tokens.Table) {
			const cell = (c: Tokens.TableCell, tag: string) =>
				`<${tag}${c.align ? ` style="text-align:${c.align}"` : ''}>${this.parser.parseInline(c.tokens)}</${tag}>`;
			const head = '<tr>' + token.header.map((c) => cell(c, 'th')).join('') + '</tr>';
			const body = token.rows.map((r) => '<tr>' + r.map((c) => cell(c, 'td')).join('') + '</tr>').join('');
			return `<div class="md-table"><table><thead>${head}</thead><tbody>${body}</tbody></table></div>`;
		}
	}
});

// Links open in another tab and never hand this page to the one they open.
DOMPurify.addHook('afterSanitizeAttributes', (node) => {
	if (node.tagName === 'A') {
		const inner = own?.link(node.getAttribute('href') ?? '');
		if (inner) {
			node.setAttribute('href', inner);
			return;
		}
		node.setAttribute('target', '_blank');
		node.setAttribute('rel', 'noopener noreferrer');
	}
});

/** The words of a heading, without its marks. */
function plain(tokens: Tokens.Generic[]): string {
	return tokens.map((x) => (x.tokens ? plain(x.tokens) : (x.text ?? ''))).join('');
}

/** within: for a text that is part of a site, how its headings are named and
 *  its links to other parts of the site resolved (those open in place). */
export function markdown(src: string, within?: typeof own): string {
	own = within;
	try {
		return render(src);
	} finally {
		own = undefined;
	}
}

function render(src: string): string {
	const html = md.parse(src ?? '', { async: false }) as string;
	return DOMPurify.sanitize(html, {
		USE_PROFILES: { html: true },
		FORBID_TAGS: ['style', 'form', 'input', 'textarea', 'select', 'iframe', 'video', 'audio', 'img'],
		ALLOWED_URI_REGEXP: /^(?:https?:|mailto:|#|\/)/i,
		ADD_ATTR: ['data-copy-code', 'target']
	});
}

/** Svelte action for a container of rendered Markdown: makes the copy
 *  button of its code blocks work. */
export function mdActions(node: HTMLElement) {
	const onClick = (e: MouseEvent) => {
		const btn = (e.target as HTMLElement | null)?.closest?.('[data-copy-code]') as HTMLElement | null;
		if (!btn || !node.contains(btn)) return;
		const code = btn.closest('.md-code')?.querySelector('pre code')?.textContent ?? '';
		navigator.clipboard?.writeText(code).then(() => {
			btn.textContent = t('Copied');
			setTimeout(() => (btn.textContent = t('Copy')), 1500);
		});
	};
	node.addEventListener('click', onClick);
	return { destroy: () => node.removeEventListener('click', onClick) };
}
