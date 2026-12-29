/** A text to compare: small letters, without accents or hyphens ("E-mail" is "email"). */
const plain = (s: string) => s.normalize('NFD').replace(/\p{M}|-/gu, '').toLowerCase();
const wordsOf = (s: string) => plain(s).split(/[^\p{L}\p{N}]+/u).filter(Boolean);

/** How well an option of a list answers what is typed, from 1 to 0 (not at
 *  all): by the start of its name, by words of its name, by a piece of it,
 *  then by the other words it is known by. */
export function score(name: string, typed: string, also: string[] = []): number {
	const want = wordsOf(typed);
	if (!want.length) return 1;
	const own = wordsOf(name);
	if (own.join(' ').startsWith(want.join(' '))) return 1;
	const startsIn = (words: string[]) => want.every((w) => words.some((x) => x.startsWith(w)));
	if (startsIn(own)) return 0.8;
	if (want.every((w) => own.join(' ').includes(w))) return 0.6;
	return startsIn([...own, ...also.flatMap(wordsOf)]) ? 0.4 : 0;
}
