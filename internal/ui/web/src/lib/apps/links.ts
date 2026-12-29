import { getContext, setContext } from 'svelte';
import type { AppPage } from '#lib/types.js';

// Links inside an app: "/setup" is its page with that path and "#steps" the
// heading called that, wherever the app is served (/apps/<id> or an address
// of its own), so a text can link without knowing.

/** The id a heading is reached by. The prefix keeps words like "title" from
 *  shadowing the document's own properties. The server checks links with the
 *  same rule (domain.SlugOf). */
export function anchorOf(text: string): string {
	const slug = text
		.toLowerCase()
		.normalize('NFD')
		.replace(/[\u0300-\u036f]/g, '')
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 63)
		.replace(/-+$/, '');
	return 'h-' + (slug || 'app');
}

const read = (s: string) => {
	try {
		return decodeURIComponent(s);
	} catch {
		return s;
	}
};

/** The real address of a link to a page or a heading of the app; undefined
 *  when the link goes anywhere else. */
export function innerLink(href: string, paths: string[], address: (path: string) => string): string | undefined {
	if (href.startsWith('#') && href.length > 1) return '#' + anchorOf(read(href.slice(1)));
	if (!href.startsWith('/') || href.startsWith('//')) return;
	const [path, hash] = href.split('#', 2);
	const page = path.replace(/^\/+|\/+$/g, '').toLowerCase();
	if (!paths.includes(page)) return;
	return address(page) + (hash ? '#' + anchorOf(read(hash)) : '');
}

type Resolve = (href: string) => string | undefined;
const KEY = Symbol('app links');
/** Set by the page that shows an app to its visitors. */
export const provideLinks = (resolve: Resolve) => setContext(KEY, resolve);
/** Without a provider (the editor) links stay as they were written. */
export const useLinks = (): Resolve | undefined => getContext<Resolve | undefined>(KEY);

/** The app's pages and their addresses, for the blocks that list them. */
export interface Site {
	pages: AppPage[];
	address: (path: string) => string;
}
const SITE = Symbol('app pages');
/** Set by the page that shows an app, and by the editor. */
export const provideSite = (site: () => Site | undefined) => setContext(SITE, site);
export const useSite = () => getContext<(() => Site | undefined) | undefined>(SITE);
