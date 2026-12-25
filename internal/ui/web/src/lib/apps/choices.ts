/** The answers a form field offers, as the server reads them: a list, or text
 *  with one per line (a single line may separate them with commas). */
export function choicesOf(v: unknown): string[] {
	const parts = Array.isArray(v) ? v.map(String) : String(v ?? '').split(/\n/.test(String(v ?? '').trim()) ? '\n' : ',');
	return parts.map((o) => o.trim()).filter(Boolean);
}
