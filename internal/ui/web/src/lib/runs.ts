// The list of runs is read again while runs go on (the History page). These
// are the rules of what happens to the rows already on the screen.
import type { ExecutionSummary } from './types';

/** Something may still happen to this run: it waits its turn, works or is paused. */
export const goesOn = (e: Pick<ExecutionSummary, 'status'>) => ['queued', 'running', 'waiting'].includes(e.status);

/** The rows on the screen that come after the ones just read (newest first):
 *  the older pages somebody asked for. One that is newer and was not read
 *  again no longer fits what the list shows. */
export function after(read: ExecutionSummary[], shown: ExecutionSummary[]): ExecutionSummary[] {
	const last = read.at(-1);
	if (!last) return [];
	const ids = new Set(read.map((e) => e.id));
	const from = Date.parse(last.createdAt);
	return shown.filter((e) => !ids.has(e.id) && Date.parse(e.createdAt) <= from);
}

/** Runs fn a moment after it is asked for, once for all that is asked until
 *  then, and never twice at the same time. */
export function soon(fn: () => Promise<unknown>, wait = 400) {
	let timer: ReturnType<typeof setTimeout> | undefined;
	let busy = false;
	let missed = false;
	const ask = () => {
		if (busy) missed = true;
		else
			timer ??= setTimeout(async () => {
				timer = undefined;
				busy = true;
				await fn().catch(() => {}); // the next one may work
				busy = false;
				if (missed) {
					missed = false;
					ask();
				}
			}, wait);
	};
	const stop = () => {
		clearTimeout(timer);
		timer = undefined;
		missed = false;
	};
	return { ask, stop };
}
