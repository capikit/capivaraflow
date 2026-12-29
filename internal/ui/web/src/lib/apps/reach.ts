import { tick } from 'svelte';

/** How long a heading is kept in its place after a link led to it. */
const settles = 5000;

/** What tells that the person took over. */
const acts = ['wheel', 'touchstart', 'pointerdown', 'keydown'];

/** Goes to a heading of a page and keeps it in its place while what is above it
 *  still changes its height (a phone's list of the headings folds, a picture
 *  arrives), until the person does something. Gives the way to stop it. */
export function reach(id: string, root: HTMLElement): () => void {
	const go = () => document.getElementById(id)?.scrollIntoView();
	const sizes = new ResizeObserver(go);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let over = false;
	const end = () => {
		over = true;
		sizes.disconnect();
		clearTimeout(timer);
		for (const a of acts) window.removeEventListener(a, end);
	};
	(async () => {
		await tick();
		// A window that is closing (the search, a phone's menu) still holds the page.
		const until = performance.now() + 2000;
		while (!over && getComputedStyle(document.body).overflow === 'hidden' && performance.now() < until) await new Promise(requestAnimationFrame);
		if (over) return;
		go();
		sizes.observe(root);
		for (const a of acts) window.addEventListener(a, end, { passive: true });
		timer = setTimeout(end, settles);
	})();
	return end;
}
