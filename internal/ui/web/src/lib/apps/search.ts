import MiniSearch from 'minisearch';
import type { AppPage } from '#lib/types.js';
import { fold, piecesOf, type Piece } from './reading.js';

/** What was found: a page or one of its headings, and the words that matched. */
export interface Found extends Piece {
	terms: string[];
}

/** The search over a site: a piece for every page and every heading of it.
 *  Every word asked for has to be there (as it is, as the beginning of a
 *  longer one, or with a letter wrong); when no piece has them all, any. */
export function searcher(pages: AppPage[]): (asked: string) => Found[] {
	const pieces = piecesOf(pages);
	const byId = new Map(pieces.map((p) => [p.id, p]));
	const titles = new Map(pages.map((p) => [p.id, p.title]));
	const index = new MiniSearch<{ id: string; title: string; heading: string; text: string }>({
		fields: ['title', 'heading', 'text'],
		processTerm: (w) => fold(w) || null
	});
	// The name of a page counts for its opening, not for every part of it.
	index.addAll(pieces.map((p) => ({ id: p.id, title: p.heading ? '' : titles.get(p.page)!, heading: p.heading, text: p.text })));
	return (asked) => {
		const look = (combineWith: 'AND' | 'OR') =>
			index.search(asked, { combineWith, prefix: true, fuzzy: (w) => (w.length > 4 ? 0.2 : false), boost: { title: 6, heading: 3 } });
		let hits = look('AND');
		if (!hits.length) hits = look('OR');
		const perPage = new Map<string, number>();
		const out: Found[] = [];
		for (const h of hits) {
			const piece = byId.get(String(h.id))!;
			const n = perPage.get(piece.page) ?? 0;
			if (n >= 3) continue;
			perPage.set(piece.page, n + 1);
			out.push({ ...piece, terms: h.terms });
			if (out.length === 20) break;
		}
		return out;
	};
}
