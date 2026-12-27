/** The answers a form field offers, as the server reads them: a list, or text
 *  with one per line (a single line may separate them with commas). \n written
 *  as two characters is a line break too: no answer has one. */
export function choicesOf(v: unknown): string[] {
	const text = (Array.isArray(v) ? v.join('\n') : String(v ?? '')).replaceAll('\\n', '\n').trim();
	const parts = text.split(Array.isArray(v) || text.includes('\n') ? '\n' : ',');
	return parts.map((o) => o.trim()).filter(Boolean);
}
