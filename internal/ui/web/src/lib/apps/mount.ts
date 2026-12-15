// An app can be served at an address of its owner's choice (a route: a domain
// or a path) instead of /apps/<id>. The server then sends the same page with
// a <meta name="capivaraflow-app"> saying which app lives there and under which
// path; the router shows the app for those addresses (hooks.ts) and the app's
// own links stay under them.
const meta = typeof document === 'undefined' ? null : document.querySelector<HTMLMetaElement>('meta[name="capivaraflow-app"]');

/** The app this page was opened through a route for, if any; base has no trailing slash ('' for a whole domain). */
export const mounted = meta?.content ? { id: meta.content, base: (meta.dataset.base ?? '/').replace(/\/+$/, '') } : null;

/** The route the router should render for an address under the mount, or nothing. */
export function mountedRoute(pathname: string): string | undefined {
	if (!mounted) return;
	const own = '/apps/' + mounted.id;
	if (pathname === own || pathname.startsWith(own + '/')) return;
	if (pathname !== mounted.base && !pathname.startsWith(mounted.base + '/')) return;
	return (own + pathname.slice(mounted.base.length)).replace(/\/+$/, '');
}

/** The address of one of an app's pages: under the mount when there is one. */
export function appHref(id: string, pagePath = ''): string {
	const base = mounted?.id === id ? mounted.base : '/apps/' + id;
	return base + (pagePath ? '/' + pagePath : '') || '/';
}
