/** What tells a block from the others in the outline of a page: the start of
 *  its words, without the marks of Markdown, or the name of its table as it is. */
export function blockTitle(b: { props: Record<string, any> }): string {
	const { text, title, label, table } = b.props;
	const words = [text, title, label].find((s) => typeof s === 'string' && s.trim());
	if (!words) return typeof table === 'string' ? table : '';
	return words
		.replace(/^[\s#>]+/, '')
		.split('\n')[0]
		.replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1') // a link is its words
		.replace(/(\*\*|__|`)/g, '')
		.replace(/(^|[^\p{L}\p{N}])[*_](?=\S)|(?<=\S)[*_](?![\p{L}\p{N}])/gu, '$1')
		.trim()
		.slice(0, 40);
}
