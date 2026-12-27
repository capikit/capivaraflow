// The theme a page starts with, for who never chose one. The panel is dark; an
// app follows the device of who comes for it (its owner can fix a theme in the
// app's settings), and coming for an app is not a choice for the panel. The
// theme library would record a start of its own as if it had been chosen, so
// this runs before it, with a mark of its own.
const MODE = 'mode-watcher-mode'; // the library's key
const VISITOR = 'capivaraflow.visitor';

/** The pages of an app, as its visitors see them: not the list nor the editor. */
const appPage = /^\/apps\/[^/]+(\/(?!edit\/?$)[^/]+)?\/?$/;

export function startingMode(store: Storage, path: string, ownAddress: boolean) {
	const mode = store.getItem(MODE);
	if (mode && (mode !== 'system' || !store.getItem(VISITOR))) {
		store.removeItem(VISITOR); // chosen in the top bar or in Settings
		return;
	}
	if (ownAddress || appPage.test(path)) {
		store.setItem(MODE, 'system');
		store.setItem(VISITOR, '1');
	} else {
		store.setItem(MODE, 'dark');
		store.removeItem(VISITOR);
	}
}
