import { partsOf } from '../editor/textparts.js';
import { anchorOf } from './links.js';
import type { AppBlock, AppPage } from '#lib/types.js';

// A site to read (theme.layout: docs): what its menu, its index, its table of
// contents and its search need to know about its pages.

export interface PageGroup {
	title: string;
	/** What the index says about the group, when the block that shows it does. */
	text?: string;
	pages: AppPage[];
}

/** The pages under their groups, each group where its first page is. The home
 *  page and those without a group come first, under no heading. */
export function groupsOf(pages: AppPage[]): PageGroup[] {
	const out: PageGroup[] = [];
	for (const p of pages) {
		const title = p.path === '' ? '' : (p.group ?? '').trim();
		let g = out.find((x) => x.title === title);
		if (!g) out.push((g = { title, pages: [] }));
		g.pages.push(p);
	}
	return out.sort((a, b) => Number(!!a.title) - Number(!!b.title));
}

/** What an index block lists: every page but the home one, by group; or only
 *  the groups it names, in its order and with what it says of them. */
export function indexOf(pages: AppPage[], chosen: unknown): PageGroup[] {
	const all = groupsOf(pages.filter((p) => p.path !== ''));
	const named = (Array.isArray(chosen) ? chosen : [])
		.map((c) => (typeof c === 'string' ? { name: c, text: '' } : { name: String(c?.name ?? c?.title ?? ''), text: String(c?.text ?? '') }))
		.filter((c) => c.name.trim());
	if (!named.length) return all;
	return named.flatMap(({ name, text }) => {
		const g = all.find((x) => same(x.title, name));
		return g ? [{ ...g, text: text.trim() || undefined }] : [];
	});
}

/** The pages before and after one, in reading order. */
export function around(pages: AppPage[], id: string): { before?: AppPage; after?: AppPage } {
	const order = groupsOf(pages).flatMap((g) => g.pages);
	const at = order.findIndex((p) => p.id === id);
	if (at < 0) return {};
	return { before: order[at - 1], after: order[at + 1] };
}

const same = (a: unknown, b: unknown) => anchorOf(String(a ?? '')) === anchorOf(String(b ?? '')) && !!String(a ?? '').trim();
const blocksOf = (p: AppPage) => p.sections.flatMap((s) => [...s.blocks].sort((a, b) => a.y - b.y || a.x - b.x));

/** A page without the title its own blocks repeat (the layout writes it), the
 *  line that opens it, and the title to write. */
export function opened(page: AppPage): { title: string; lead: string; page: AppPage } {
	const first = blocksOf(page)[0];
	const p = first?.props ?? {};
	// The room of a block that is taken out goes with it.
	const put = (block?: AppBlock) => ({
		...page,
		sections: page.sections.map((s) => {
			if (!s.blocks.some((b) => b.id === first!.id)) return s;
			const up = block ? 0 : Math.min(...s.blocks.filter((b) => b.id !== first!.id).map((b) => b.y));
			return { ...s, blocks: s.blocks.flatMap((b) => (b.id !== first!.id ? [{ ...b, y: b.y - up }] : block ? [block] : [])) };
		})
	});
	// The home page is often called "Home", and its first heading says more.
	if (first?.type === 'heading' && (page.path === '' || same(p.text, page.title)))
		return { title: String(p.text || page.title), lead: String(p.subtitle ?? ''), page: put() };
	if (first?.type === 'text') {
		const m = /^\s*# +(.+?)\s*(?:\n|$)/.exec(String(p.text ?? ''));
		if (m && (page.path === '' || same(m[1], page.title)))
			return { title: m[1].replace(/[*`]/g, ''), lead: '', page: put({ ...first, props: { ...p, text: String(p.text).slice(m[0].length) } }) };
	}
	return { title: page.title, lead: '', page };
}

export interface Entry {
	depth: 2 | 3;
	text: string;
	id: string;
}

/** The headings of a page, for "On this page". A # in a text counts as a ##. */
export function contents(page: AppPage): Entry[] {
	const out: Entry[] = [];
	const add = (depth: number, text: string) => text && depth <= 3 && out.push({ depth: depth === 3 ? 3 : 2, text, id: anchorOf(text) });
	for (const b of blocksOf(opened(page).page)) {
		if (b.type === 'heading') add(2, String(b.props?.text ?? '').trim());
		if (b.type === 'text') partsOf(String(b.props?.text ?? '')).forEach((x) => x.depth && add(x.depth, x.heading));
	}
	return out;
}

/** A piece of the site the search finds: a page, or one of its headings. */
export interface Piece {
	id: string;
	page: string;
	/** The heading, and its anchor; none for the opening of the page. */
	heading: string;
	anchor: string;
	text: string;
}

export function piecesOf(pages: AppPage[]): Piece[] {
	return pages.flatMap((page) => {
		const out: Piece[] = [{ id: page.id, page: page.id, heading: '', anchor: '', text: page.summary ?? '' }];
		const add = (heading: string, text: string) => {
			if (!heading) out[out.length - 1].text += ' ' + text;
			else out.push({ id: `${page.id}/${out.length}`, page: page.id, heading, anchor: anchorOf(heading), text });
		};
		for (const b of blocksOf(opened(page).page)) {
			const p = b.props ?? {};
			if (b.type === 'heading') add(String(p.text ?? ''), String(p.subtitle ?? ''));
			else if (b.type === 'text') partsOf(String(p.text ?? '')).forEach((x) => add(x.heading, x.words));
			else if (b.type === 'card') add('', [p.eyebrow, p.title, ...partsOf(String(p.text ?? '')).map((x) => x.words)].filter(Boolean).join(' '));
		}
		return out.map((x) => ({ ...x, text: x.text.trim() }));
	});
}

/** Letters without their accents, in lower case: how words are compared. */
export const fold = (s: string) =>
	s
		.normalize('NFD')
		.replace(/[\u0300-\u036f]/g, '')
		.toLowerCase();

/** The words around the first one that was found, in pieces: the odd ones
 *  are what matched. */
export function excerpt(text: string, terms: string[], size = 150): string[] {
	// Folding keeps one letter for each, so positions hold (ß and the like aside).
	const low = [...text].map((c) => fold(c)[0] ?? c).join('');
	const find = terms.map(fold).filter(Boolean).sort((a, b) => b.length - a.length);
	const at = Math.min(...find.map((w) => low.indexOf(w)).filter((i) => i >= 0), text.length);
	let from = at === text.length ? 0 : Math.max(0, at - Math.floor(size / 3));
	if (from > 0) from = text.indexOf(' ', from) + 1 || from;
	let cut = text.slice(from, from + size);
	if (from + size < text.length) cut = cut.replace(/\s+\S*$/, '') + '…';
	if (from > 0) cut = '…' + cut;
	if (!find.length) return [cut];
	const marks = new RegExp(`(${find.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`, 'g');
	const lowCut = [...cut].map((c) => fold(c)[0] ?? c).join('');
	const out: string[] = [];
	let last = 0;
	for (const m of lowCut.matchAll(marks)) {
		out.push(cut.slice(last, m.index), cut.slice(m.index, m.index + m[0].length));
		last = m.index + m[0].length;
	}
	out.push(cut.slice(last));
	return out;
}
