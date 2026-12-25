/**
 * Puts a message where it belongs by when it was written, not by when it
 * arrived: the first words of an answer may come over the live stream before
 * the reply to the request that sent the question.
 */
export function inOrder<T extends { id: string; createdAt: string }>(list: T[], m: T): T[] {
	const at = Date.parse(m.createdAt);
	const later = (x: T) => {
		const t = Date.parse(x.createdAt);
		// Ids made in the same millisecond still go up.
		return t > at || (t === at && x.id > m.id);
	};
	let i = list.length;
	while (i > 0 && later(list[i - 1])) i--;
	return [...list.slice(0, i), m, ...list.slice(i)];
}
