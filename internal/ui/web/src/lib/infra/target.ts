// Where a domain leads, as a form shows it: one line for each path. What a
// form cannot say (traffic shared by weight, a path taken off) stays as it
// is in the file and is changed there.

export interface PathRow {
	path: string;
	to: string;
}

/** The lines of a domain's "to"; null when only a file says it. */
export function rowsOf(to: unknown): PathRow[] | null {
	if (to === undefined || to === null || to === '') return [{ path: '/', to: '' }];
	if (typeof to === 'string') return [{ path: '/', to }];
	if (typeof to !== 'object' || Array.isArray(to)) return null;
	const entries = Object.entries(to as Record<string, unknown>);
	if (!entries.length) return [{ path: '/', to: '' }];
	if (!entries.every(([path, v]) => path.startsWith('/') && typeof v === 'string')) return null;
	return entries.map(([path, v]) => ({ path, to: v as string }));
}

/** The "to" the lines make: a name when everything goes to one place. */
export function toOf(rows: PathRow[]): string | Record<string, string> | undefined {
	const full = rows.filter((r) => r.to && r.path.trim());
	if (!full.length) return undefined;
	const path = (p: string) => (p.trim().startsWith('/') ? p.trim() : '/' + p.trim());
	if (full.length === 1 && path(full[0].path) === '/') return full[0].to;
	return Object.fromEntries(full.map((r) => [path(r.path), r.to]));
}

/** What a domain can lead to: by its name alone, or with its kind when a
 * container and an app have the same one. */
export function targetsOf(containers: string[], apps: string[]): { value: string; kind: 'container' | 'app'; name: string }[] {
	const both = new Set(containers.filter((c) => apps.includes(c)));
	const one = (kind: 'container' | 'app') => (name: string) => ({ value: both.has(name) ? `${kind}/${name}` : name, kind, name });
	return [...containers.map(one('container')), ...apps.map(one('app'))];
}

/** The option a stored target is: container/site is shown as site when
 * only one thing has that name. */
export function matching(to: string, options: { value: string; kind: string; name: string }[]): string {
	const exact = options.find((o) => o.value === to || `${o.kind}/${o.name}` === to);
	return exact?.value ?? to;
}
