// Undo and redo for the app editor: snapshots of the app as text. Changes
// made in quick succession (typing, dragging a colour) are one step.
export class History {
	private past: string[] = [];
	private future: string[] = [];
	private last = '';
	private at = 0;
	canUndo = $state(false);
	canRedo = $state(false);

	/** Starts from a state, forgetting what came before. */
	reset(state: unknown) {
		this.past = [];
		this.future = [];
		this.last = JSON.stringify(state);
		this.flags();
	}

	/** Records the state after a change. */
	push(state: unknown) {
		const now = JSON.stringify(state);
		if (now === this.last) return;
		if (Date.now() - this.at > 700 || !this.past.length) this.past = [...this.past.slice(-79), this.last];
		this.at = Date.now();
		this.last = now;
		this.future = [];
		this.flags();
	}

	undo<T>(): T | null {
		const prev = this.past.pop();
		if (prev === undefined) return null;
		this.future.push(this.last);
		return this.settle(prev);
	}

	redo<T>(): T | null {
		const next = this.future.pop();
		if (next === undefined) return null;
		this.past.push(this.last);
		return this.settle(next);
	}

	private settle<T>(s: string): T {
		this.last = s;
		this.at = 0;
		this.flags();
		return JSON.parse(s) as T;
	}

	private flags() {
		this.canUndo = this.past.length > 0;
		this.canRedo = this.future.length > 0;
	}
}
