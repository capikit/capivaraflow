// Indentation guides: a thin vertical line at each level of indentation, so
// nested blocks (YAML above all) can be followed down the page.
import { Decoration, ViewPlugin, type DecorationSet, type EditorView, type ViewUpdate } from '@codemirror/view';
import { RangeSetBuilder, type Extension } from '@codemirror/state';
import { getIndentUnit, indentUnit as getIndentUnitFacet } from '@codemirror/language';

function build(view: EditorView): DecorationSet {
	const b = new RangeSetBuilder<Decoration>();
	const tab = view.state.tabSize;
	const unit = Math.max(1, getIndentUnit(view.state));
	let carried = 0;
	for (const { from, to } of view.visibleRanges) {
		for (let pos = from; pos <= to; ) {
			const line = view.state.doc.lineAt(pos);
			let cols = 0;
			let i = 0;
			for (; i < line.length; i++) {
				const ch = line.text.charCodeAt(i);
				if (ch === 32) cols++;
				else if (ch === 9) cols += tab - (cols % tab);
				else break;
			}
			// A blank line keeps the guides of the block it sits in.
			const levels = i === line.length ? carried : Math.floor(cols / unit);
			if (i < line.length) carried = levels;
			if (levels > 0)
				b.add(line.from, line.from, Decoration.line({ attributes: { class: 'cm-guides', style: `--guides:${levels};--guide-unit:${unit}ch` } }));
			pos = line.to + 1;
		}
	}
	return b.finish();
}

export const indentGuides: Extension = ViewPlugin.fromClass(
	class {
		decorations: DecorationSet;
		constructor(view: EditorView) {
			this.decorations = build(view);
		}
		update(u: ViewUpdate) {
			if (u.docChanged || u.viewportChanged || u.startState.facet(getIndentUnitFacet) !== u.state.facet(getIndentUnitFacet)) this.decorations = build(u.view);
		}
	},
	{ decorations: (v) => v.decorations }
);

