// A conversation that follows its newest line, as chat applications do: it
// opens at the bottom, stays there while text arrives and blocks grow (code,
// pictures, late rendering), lets the person scroll up to read without being
// pulled down, and offers a button back to the bottom meanwhile.
//
//	const chat = new StickToBottom();
//	<div {@attach chat.attach} class="overflow-y-auto">…</div>
//	<ScrollToBottom {chat} />

/** How close to the bottom, in pixels, a person coming down has to get for
 *  the conversation to follow again. Going up lets go at once, however little:
 *  a distance would never be reached while text arrives many times a second. */
const NEAR = 80;

export class StickToBottom {
	/** Whether the newest line is in view (the button hides then). */
	atBottom = $state(true);
	#el: HTMLElement | undefined;
	#stick = true;
	// Set while a smooth scroll the page asked for is on its way down, so the
	// scroll events it causes do not read as the person scrolling up.
	#auto = false;
	// A finger is on the list: placing it now would win over the finger.
	#held = false;
	// Where the list was, to tell a move up from a move down.
	#last = 0;

	attach = (el: HTMLElement) => {
		this.#el = el;
		const left = () => el.scrollHeight - el.scrollTop - el.clientHeight;
		// Whether the person moved the list up since it was last placed. Text that
		// got shorter also moves it up, but leaves it at its end.
		const movedUp = () => el.scrollTop < this.#last - 1 && left() > 2;
		const letGo = () => {
			this.#stick = false;
			this.atBottom = false;
		};
		const follow = () => {
			if (!this.#stick || this.#held) return;
			// Text often arrives between a move and its scroll event: placing the
			// list now would undo the move unseen.
			if (!this.#auto && movedUp()) return letGo();
			el.scrollTop = el.scrollHeight;
			this.#last = el.scrollTop;
		};
		const onScroll = () => {
			const up = movedUp();
			const down = el.scrollTop >= this.#last;
			this.#last = el.scrollTop;
			if (this.#auto) {
				if (left() < NEAR) this.#auto = false;
				return;
			}
			if (up) letGo();
			else if (down && left() < NEAR) this.#stick = this.atBottom = true;
		};
		// The person takes over: a wheel, a touch or a key stops a smooth scroll.
		const takeOver = () => (this.#auto = false);
		// The end of a touch goes to the element touched, even after new text
		// replaced it, when it no longer reaches the list.
		const hold = (e: TouchEvent) => {
			takeOver();
			this.#held = true;
			const on = e.target;
			const release = (end: Event) => {
				if ((end as TouchEvent).touches.length) return;
				on?.removeEventListener('touchend', release);
				on?.removeEventListener('touchcancel', release);
				this.#held = false;
				follow();
			};
			on?.addEventListener('touchend', release);
			on?.addEventListener('touchcancel', release);
		};
		el.addEventListener('scroll', onScroll, { passive: true });
		el.addEventListener('wheel', takeOver, { passive: true });
		el.addEventListener('touchstart', hold, { passive: true });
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
			el.removeEventListener('touchstart', hold);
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
