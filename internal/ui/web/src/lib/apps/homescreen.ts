// An app put on the home screen of a phone is itself, not capivaraflow. What a
// phone reads for that is in the head of the page, which is written for the
// panel: while a page shows an app, it says the app's name, picture and
// address instead.

/** Makes the page the app's own for the home screen and the browser's tab.
 *  Returns what puts the panel back. */
export function standFor(app: { id: string; name: string; icon?: string }): () => void {
	const undo: (() => void)[] = [];
	const put = (tags: string, attributes: Record<string, string>) => {
		for (const tag of document.head.querySelectorAll(tags))
			for (const [name, value] of Object.entries(attributes)) {
				const before = tag.getAttribute(name);
				tag.setAttribute(name, value);
				undo.push(() => (before === null ? tag.removeAttribute(name) : tag.setAttribute(name, before)));
			}
	};
	// With credentials: the server only names an app to who may open it.
	put('link[rel=manifest]', { crossorigin: 'use-credentials', href: `/api/v1/apps/${encodeURIComponent(app.id)}/manifest.webmanifest` });
	put('meta[name=apple-mobile-web-app-title]', { content: app.name });
	if (app.icon) put('link[rel=apple-touch-icon], link[rel=icon]', { href: app.icon });
	return () => undo.reverse().forEach((back) => back());
}

/** The page was opened from the home screen, in a window of its own. */
export const onHomeScreen = () =>
	typeof window !== 'undefined' && (window.matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true);
