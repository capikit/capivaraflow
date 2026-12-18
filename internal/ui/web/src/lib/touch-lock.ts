// While a dialog or sheet is open the page behind it must not move. The dialog
// library hides the body's overflow, but Safari on an iPhone still hands a
// finger's drag to the page (or to the canvas behind) when it starts on a part
// of the dialog that does not scroll, or when a list inside is already at its
// end. While the page is locked, this guard lets a drag through only when an
// element under the finger can still scroll that way, and cancels it otherwise.

type Box = Pick<
	HTMLElement,
	| 'scrollTop'
	| 'scrollHeight'
	| 'clientHeight'
	| 'scrollLeft'
	| 'scrollWidth'
	| 'clientWidth'
	| 'parentElement'
>;

/** Whether the element scrolls on this axis (its style allows it and it has more to show). */
function scrolls(
	el: Box,
	style: (el: Box) => { overflowX: string; overflowY: string },
	vertical: boolean
): boolean {
	const s = style(el);
	const o = vertical ? s.overflowY : s.overflowX;
	if (o !== 'auto' && o !== 'scroll') return false;
	return vertical ? el.scrollHeight > el.clientHeight : el.scrollWidth > el.clientWidth;
}

/**
 * Whether some element from `start` up to (not past) `stop` can still scroll
 * for a finger that moved by dx, dy (positive dy: the finger went down, so the
 * content scrolls up, towards its start).
 */
export function canScroll(
	start: Box | null,
	stop: Box | null,
	dx: number,
	dy: number,
	style: (el: Box) => { overflowX: string; overflowY: string } = (el) =>
		getComputedStyle(el as unknown as Element)
): boolean {
	const vertical = Math.abs(dy) >= Math.abs(dx);
	const d = vertical ? dy : dx;
	if (d === 0) return true;
	for (let el = start; el && el !== stop; el = el.parentElement) {
		if (!scrolls(el, style, vertical)) continue;
		const pos = vertical ? el.scrollTop : el.scrollLeft;
		const max = vertical ? el.scrollHeight - el.clientHeight : el.scrollWidth - el.clientWidth;
		// A finger going down shows what is above: possible while not at the top.
		if (d > 0 ? pos > 0 : pos < max - 1) return true;
	}
	return false;
}

// Controls that follow the finger themselves (sliders, text being selected).
const OWN_DRAG = 'input, textarea, select, [contenteditable="true"], [data-slot="slider"]';

/** Whether a modal layer has locked the page's scrolling. */
function locked(): boolean {
	return document.body.style.overflow === 'hidden';
}

/** Installs the guard on the document; returns what removes it. */
export function lockTouchScroll(): () => void {
	let x = 0;
	let y = 0;
	const start = (e: TouchEvent) => {
		if (e.touches.length !== 1) return;
		x = e.touches[0].clientX;
		y = e.touches[0].clientY;
	};
	const move = (e: TouchEvent) => {
		if (e.touches.length !== 1 || !e.cancelable || !locked()) return;
		const target = e.target as HTMLElement | null;
		if (target?.closest?.(OWN_DRAG)) return;
		const t = e.touches[0];
		const dx = t.clientX - x;
		const dy = t.clientY - y;
		x = t.clientX;
		y = t.clientY;
		// Allowed only where something under the finger can still scroll that
		// way; anything else would move the page behind the dialog.
		if (canScroll(target, null, dx, dy)) return;
		e.preventDefault();
	};
	document.addEventListener('touchstart', start, { passive: true });
	document.addEventListener('touchmove', move, { passive: false });
	return () => {
		document.removeEventListener('touchstart', start);
		document.removeEventListener('touchmove', move);
	};
}
