import { cubicInOut } from 'svelte/easing';
import { slide, fade, type SlideParams, type FadeParams } from 'svelte/transition';

// Movement in capivaraflow is short and answers what the person just did: things
// slide or fade into place instead of snapping. Who asked the system for less
// motion gets none. The same timings live in layout.css (--motion*).
export const FAST = 220;
export const BASE = 380;

function calm(): boolean {
	return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/** A strip or block that opens pushing what is below it. */
export function reveal(node: Element, params: SlideParams = {}) {
	return slide(node, { duration: calm() ? 0 : BASE, easing: cubicInOut, ...params });
}

/** Something that shows up in place, without moving the rest. */
export function show(node: Element, params: FadeParams = {}) {
	return fade(node, { duration: calm() ? 0 : FAST, ...params });
}

/** Changes the page inside a short cross-fade, where the browser can. */
export function pageFade(navigation: { from: { url: URL } | null; to: { url: URL } | null; complete: Promise<void> }) {
	const doc = document as Document & { startViewTransition?: (cb: () => Promise<void>) => unknown };
	if (!doc.startViewTransition || calm()) return;
	// the same page with other filters is not a change of page
	if (navigation.from?.url.pathname === navigation.to?.url.pathname) return;
	return new Promise<void>((resolve) => {
		doc.startViewTransition!(async () => {
			resolve();
			await navigation.complete;
		});
	});
}
