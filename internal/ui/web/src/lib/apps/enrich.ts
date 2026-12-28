import { t } from '#lib/i18n/index.svelte.js';

/** Asked by a picture of a text to be seen at its own size. */
export const PICTURE = 'app-picture';
export interface Picture {
	src: string;
	alt: string;
}

/** Svelte action for a text that was drawn from Markdown: colours its code
 *  and lets its pictures be opened. Give it the text, so it runs again when
 *  that changes. */
export function enrich(node: HTMLElement, _text: unknown) {
	function open(img: HTMLImageElement) {
		node.dispatchEvent(new CustomEvent<Picture>(PICTURE, { detail: { src: img.src, alt: img.alt }, bubbles: true }));
	}
	async function run() {
		for (const img of node.querySelectorAll<HTMLImageElement>('img:not(a img)')) {
			img.tabIndex = 0;
			img.setAttribute('role', 'button');
			img.setAttribute('aria-label', [t('Enlarge the picture'), img.alt].filter(Boolean).join(': '));
		}
		const codes = [...node.querySelectorAll<HTMLElement>('code[data-lang]:not([data-lang=""])')];
		if (!codes.length) return;
		const { coloured } = await import('./highlight.js');
		for (const code of codes) {
			const html = code.isConnected && !code.childElementCount ? coloured(code.textContent ?? '', code.dataset.lang!) : undefined;
			if (html) code.innerHTML = html;
		}
	}
	const pictureOf = (e: Event) => ((e.target as HTMLElement | null)?.closest?.('img[role="button"]') as HTMLImageElement | null) ?? undefined;
	const onClick = (e: Event) => {
		const img = pictureOf(e);
		if (img) open(img);
	};
	const onKey = (e: KeyboardEvent) => {
		const img = e.key === 'Enter' || e.key === ' ' ? pictureOf(e) : undefined;
		if (!img) return;
		e.preventDefault();
		open(img);
	};
	node.addEventListener('click', onClick);
	node.addEventListener('keydown', onKey);
	void run();
	return {
		update: () => void run(),
		destroy() {
			node.removeEventListener('click', onClick);
			node.removeEventListener('keydown', onKey);
		}
	};
}
