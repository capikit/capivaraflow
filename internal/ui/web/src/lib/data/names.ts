/** The name of a table or a column as a title people read: "due_date" is
 *  "Due date" (domain.PlainName says the same on the server). */
export function plainName(name: unknown): string {
	const words = String(name ?? '')
		.replace(/_/g, ' ')
		.trim()
		.replace(/\s+/g, ' ');
	return words.charAt(0).toLocaleUpperCase() + words.slice(1);
}
