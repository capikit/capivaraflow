// Minimal, safe Markdown for assistant messages: escapes HTML first, then
// handles code blocks, inline code, bold/italic, links, headings and lists.
function esc(s: string) {
	return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}
function inline(s: string) {
	return s
		.replace(/`([^`]+)`/g, '<code>$1</code>')
		.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
		.replace(/(^|[\s(])\*([^*\n]+)\*/g, '$1<em>$2</em>')
		.replace(/\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)/g, '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
}
export function markdown(src: string): string {
	const out: string[] = [];
	const blocks = esc(src).split(/```/);
	blocks.forEach((b, i) => {
		if (i % 2 === 1) {
			const nl = b.indexOf('\n');
			out.push(`<pre><code>${nl >= 0 ? b.slice(nl + 1) : b}</code></pre>`);
			return;
		}
		let list: 'ul' | 'ol' | null = null;
		const close = () => {
			if (list) out.push(`</${list}>`);
			list = null;
		};
		let table: string[][] = [];
		const flushTable = () => {
			if (!table.length) return;
			const rows = table.filter((r) => !r.every((c) => /^:?-{2,}:?$/.test(c.trim())));
			const [head, ...body] = rows;
			out.push('<table><thead><tr>' + head.map((c) => `<th>${inline(c.trim())}</th>`).join('') + '</tr></thead><tbody>' +
				body.map((r) => '<tr>' + r.map((c) => `<td>${inline(c.trim())}</td>`).join('') + '</tr>').join('') + '</tbody></table>');
			table = [];
		};
		for (const raw of b.split('\n')) {
			const line = raw.trimEnd();
			if (/^\s*\|.*\|\s*$/.test(line)) {
				close();
				table.push(line.trim().slice(1, -1).split('|'));
				continue;
			}
			flushTable();
			const ul = /^\s*[-*]\s+(.*)/.exec(line);
			const ol = /^\s*\d+[.)]\s+(.*)/.exec(line);
			const h = /^(#{1,4})\s+(.*)/.exec(line);
			if (ul || ol) {
				const want = ul ? 'ul' : 'ol';
				if (list !== want) {
					close();
					out.push(`<${want}>`);
					list = want;
				}
				out.push(`<li>${inline((ul ?? ol)![1])}</li>`);
			} else if (h) {
				close();
				out.push(`<h4>${inline(h[2])}</h4>`);
			} else if (!line.trim()) {
				close();
			} else {
				close();
				out.push(`<p>${inline(line)}</p>`);
			}
		}
		flushTable();
		close();
	});
	return out.join('');
}
