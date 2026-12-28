import type { ContainerLog } from '#lib/types.js';

// What programs write, as the logs window shows it: the copies of a
// container, one container, or a run of a job.

/** One run of a job, as its action `runs` answers. */
export interface JobRun {
	id: string;
	status: string; // running, success, error
	startedAt: string;
}

/** The lines of an answer with one JSON object on each; one that was cut or
 * is not JSON (an error of the server) stays as text. */
export function readLines(body: string): ContainerLog[] {
	return body
		.split('\n')
		.filter((l) => l !== '')
		.map((l) => {
			try {
				const v = JSON.parse(l);
				if (v && typeof v === 'object' && 'text' in v) return v as ContainerLog;
			} catch {
				/* text */
			}
			return { text: l };
		});
}

/** Whether the lines come from more than one copy: only then each needs the
 * name of its own. */
export function severalCopies(lines: ContainerLog[] | null): boolean {
	const first = lines?.find((l) => l.copy)?.copy;
	return !!first && lines!.some((l) => l.copy && l.copy !== first);
}
