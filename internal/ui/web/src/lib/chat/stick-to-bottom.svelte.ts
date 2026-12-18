// A conversation that follows its newest line, as chat applications do: it
// opens at the bottom, stays there while text arrives and blocks grow (code,
// pictures, late rendering), lets the person scroll up to read without being
// pulled down, and offers a button back to the bottom meanwhile.
//
//	const chat = new StickToBottom();
//	<div {@attach chat.attach} class="overflow-y-auto">…</div>
//	<ScrollToBottom {chat} />

/** How close to the bottom, in pixels, still counts as at the bottom. */
const NEAR = 80;

export class StickToBottom {
	/** Whether the newest line is in view (the button hides then). */
	atBottom = $state(true);
	#el: HTMLElement | undefined;
	#stick = true;
	// Set while a smooth scroll the page asked for is on its way down, so the
	// scroll events it causes do not read as the person scrolling up.
	#auto = false;

	attach = (el: HTMLElement) => {
		this.#el = el;
		const near = () => el.scrollHeight - el.scrollTop - el.clientHeight < NEAR;
		const follow = () => {
			if (this.#stick) el.scrollTop = el.scrollHeight;
		};
		const onScroll = () => {
			if (this.#auto) {
				if (near()) this.#auto = false;
				return;
			}
			this.#stick = near();
			this.atBottom = this.#stick;
		};
		// The person takes over: a wheel, a touch or a key stops a smooth scroll.
		const takeOver = () => (this.#auto = false);
		el.addEventListener('scroll', onScroll, { passive: true });
		el.addEventListener('wheel', takeOver, { passive: true });
		el.addEventListener('touchstart', takeOver, { passive: true });
		el.addEventListener('keydown', takeOver);

		// Size changes of the box (a panel opening, the keyboard on a phone) and
		// of what it holds (text arriving, a block rendering late).
		const resize = new ResizeObserver(follow);
		resize.observe(el);
		const watchChildren = () => {
			for (const c of el.children) resize.observe(c);
		};
		watchChildren();
		const mutate = new MutationObserver(() => {
			watchChildren();
			follow();
		});
		mutate.observe(el, { childList: true, subtree: true, characterData: true });
		follow();

		return () => {
			el.removeEventListener('scroll', onScroll);
			el.removeEventListener('wheel', takeOver);
			el.removeEventListener('touchstart', takeOver);
			el.removeEventListener('keydown', takeOver);
			resize.disconnect();
			mutate.disconnect();
			if (this.#el === el) this.#el = undefined;
		};
	};

	/** Goes to the newest line and follows it again (the button, sending). */
	toBottom(smooth = true) {
		this.#stick = true;
		this.atBottom = true;
		const el = this.#el;
		if (!el) return;
		this.#auto = smooth;
		el.scrollTo({ top: el.scrollHeight, behavior: smooth ? 'smooth' : 'auto' });
	}
}
