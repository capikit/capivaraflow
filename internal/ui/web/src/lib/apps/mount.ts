// An app can be served at an address of its owner's choice (a route: a domain
// or a path of one, beside others) instead of /apps/<id>. The server then sends
// the same page with a <meta name="capivaraflow-app"> saying which app lives
// there and under which path; the router shows the app for those addresses
// (hooks.ts), the app's own links stay under them and so does what the page
// asks of the server: the rest of the domain belongs to somebody else.
const meta = typeof document === 'undefined' ? null : document.querySelector<HTMLMetaElement>('meta[name="capivaraflow-app"]');

interface Mount {
	id: string;
	/** As it is in an address (/card%C3%A1pio), with no trailing slash: '' for a whole domain. */
	base: string;
}
/** The app this page was opened through a route for, if any. */
export const mounted: Mount | null = meta?.content ? { id: meta.content, base: (meta.dataset.base ?? '/').replace(/\/+$/, '') } : null;

/** The page was opened from the home screen, in a window of its own. */
const onHomeScreen = () =>
	typeof window !== 'undefined' && (window.matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true);

/** The app has the window to itself, at an address of its own or on a home
 *  screen: the panel, with its editor and its sign-in page, is elsewhere. */
export const alone = !!mounted || onHomeScreen();

const parts = (path: string) => path.split('/').filter(Boolean);
/** The same part of an address, written with or without %XX. */
const same = (a: string, b: string) => {
	try {
		return decodeURIComponent(a) === decodeURIComponent(b);
	} catch {
		return a === b;
	}
};

/** The route the router should render for an address under the mount, or
 *  nothing. An address outside it gets one no page has: the browser then
 *  leaves for it, instead of a page of the panel with the same name. */
export function mountedRoute(pathname: string, mount = mounted): string | undefined {
	if (!mount) return;
	const own = '/apps/' + mount.id;
	if (!mount.base && (pathname === own || pathname.startsWith(own + '/'))) return;
	const base = parts(mount.base);
	const asked = parts(pathname);
	if (!base.every((p, i) => same(p, asked[i] ?? ''))) return own + '/-/-';
	return [own, ...asked.slice(base.length)].join('/');
}

/** The address of one of an app's pages: under the mount when there is one. */
export function appHref(id: string, pagePath = '', mount = mounted): string {
	const base = mount?.id === id ? mount.base : '/apps/' + id;
	return base + (pagePath ? '/' + pagePath : '') || '/';
}

/** What the server answers by itself: its API, with the pictures uploaded to
 *  it, and the pictures and icons it brings for a site made from its guide. */
const OWN = /^\/(api\/v1\/.*|guide\/[\w-]+\/[\w-]+\.webp|icon-\d+\.png)$/;

/** An address of the server's own as this page reaches it; any other address
 *  as it is. */
export function ownHref(address: string, mount = mounted): string {
	return OWN.test(address) ? (mount?.base ?? '') + address : address;
}
