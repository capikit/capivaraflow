// safeNext turns the ?next= of the sign-in page into a path of this same
// site, or '/' when it is anything else. Only a path that starts with one
// '/' is taken ('//host' and '/\host' are other sites to a browser), and the
// browser's own parsing must agree that it stays on this origin (it drops
// tabs and newlines, so '/\t/host' would become '//host').
export function safeNext(next: string | null | undefined, origin = location.origin): string {
	if (!next || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/\\')) return '/';
	if (/[\u0000-\u001f\\]/.test(next)) return '/';
	let url: URL;
	try {
		url = new URL(next, origin);
	} catch {
		return '/';
	}
	if (url.origin !== origin) return '/';
	return url.pathname + url.search + url.hash;
}
