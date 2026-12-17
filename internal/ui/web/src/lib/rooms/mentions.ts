// @mentions of a room, read the way the server reads them
// (domain.ParseMentions): an agent by its name, a person by their name
// without spaces or their first name, and @all / @todos for every agent.

export const ALL_WORDS = ['all', 'todos', 'todas'];

const token = /(^|[^\p{L}\p{N}_@])@([\p{L}\p{N}][\p{L}\p{N}_.-]*)/gu;

/** The words a person can be mentioned by. */
export function personHandles(name: string): string[] {
	const parts = name.trim().split(/\s+/).filter(Boolean);
	if (!parts.length) return [];
	return [parts.join(''), parts[0]];
}

/** Splits text into plain parts and mentions of known names (or @all). */
export function mentionParts(text: string, names: string[]): { text: string; mention: boolean }[] {
	const known = new Set([...names.map((n) => n.toLowerCase()), ...ALL_WORDS]);
	const out: { text: string; mention: boolean }[] = [];
	let last = 0;
	for (const m of text.matchAll(token)) {
		const word = m[2].replace(/[.\-_]+$/, '');
		if (!known.has(word.toLowerCase())) continue;
		const at = (m.index ?? 0) + m[1].length;
		if (at > last) out.push({ text: text.slice(last, at), mention: false });
		out.push({ text: '@' + word, mention: true });
		last = at + 1 + word.length;
	}
	if (last < text.length) out.push({ text: text.slice(last), mention: false });
	return out;
}

/** The @word being typed just before the caret, if any. */
export function typingMention(
	text: string,
	caret: number
): { start: number; query: string } | null {
	const before = text.slice(0, caret);
	const m = /(^|[^\p{L}\p{N}_@])@([\p{L}\p{N}_.-]*)$/u.exec(before);
	if (!m) return null;
	return { start: caret - m[2].length - 1, query: m[2] };
}
