import type { HandleClientError } from '@sveltejs/kit/hooks';
import { zoomAllowed } from '#lib/zoom.js';
import { lockTouchScroll } from '#lib/touch-lock.js';

// Dark is the default theme. The theme library starts anyone who never chose
// at "system", so record the default before it reads the choice; a choice made
// in Settings or the top bar is kept.
try {
	if (!localStorage.getItem('mode-watcher-mode')) localStorage.setItem('mode-watcher-mode', 'dark');
} catch {
	/* storage blocked: the library falls back on its own */
}

// When the server was updated or restarted while this page was open, the
// code for the next screen may no longer exist. Reload once to pick up the
// current build instead of showing an error.
const chunkFailure = /dynamically imported module|Importing a module script failed|error loading dynamically imported/i;

export const handleError: HandleClientError = ({ error }) => {
	const message = error instanceof Error ? error.message : String(error);
	if (chunkFailure.test(message) && !sessionStorage.getItem('capivaraflow.reloaded')) {
		sessionStorage.setItem('capivaraflow.reloaded', '1');
		location.reload();
		return { message: 'reloading' };
	}
	return { message };
};

// Safari ignores maximum-scale for pinch gestures: cancel page zoom by hand.
// The canvas still zooms, since it handles touches itself, and so does a
// published app's page, which is something to read (lib/zoom.ts).
if (typeof document !== 'undefined') {
	const stop = (e: Event) => {
		if (!zoomAllowed()) e.preventDefault();
	};
	document.addEventListener('gesturestart', stop, { passive: false });
	document.addEventListener('gesturechange', stop, { passive: false });
	document.addEventListener(
		'touchmove',
		(e) => {
			if (e.touches.length > 1 && !zoomAllowed() && !(e.target as Element)?.closest?.('.svelte-flow')) e.preventDefault();
		},
		{ passive: false }
	);
}

// A finger dragged over an open dialog scrolls the dialog, never the page or
// the canvas behind it (Safari on an iPhone lets it through otherwise).
if (typeof document !== 'undefined') lockTouchScroll();
