// The names on the screen that the user guide (docs/guide) writes in bold,
// with their translations: docs/guide/names.json. The assistant reads it to
// write about a button in the reader's language with the words the button has.
//
//   bun scripts/guide-names.ts          writes names.json
//   bun scripts/guide-names.ts --check  fails when a bold text is no name on
//                                       the screen, or names.json is not current
//   bun scripts/guide-names.ts --check first-steps.md   only that page's names
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { names, scan, type Names } from '../src/lib/i18n/guideNames';

const dir = path.resolve(import.meta.dir, '../../../../docs/guide');
const file = path.join(dir, 'names.json');
const args = process.argv.slice(2);
const check = args.includes('--check');
const only = args.filter((a) => !a.startsWith('--')).map((a) => path.basename(a));

let kept: Names = {};
try {
	kept = JSON.parse(readFileSync(file, 'utf8'));
} catch {
	// the first time
}
const pages = readdirSync(dir)
	.filter((f) => f.endsWith('.md') && (!only.length || only.includes(f)))
	.sort();
const said = new Map<string, string[]>();
for (const p of pages)
	for (const n of scan(readFileSync(path.join(dir, p), 'utf8'))) said.set(n, [...(said.get(n) ?? []), p]);

const { found, problems } = names([...said.keys()], kept);
for (const p of problems) console.error(`${said.get(p.name)?.join(', ')}: **${p.name}**: ${p.why}`);
const text = JSON.stringify(found, null, '\t') + '\n';
if (!check) writeFileSync(file, text);
else if (!only.length && !problems.length && text !== readFileSync(file, 'utf8')) {
	console.error('docs/guide/names.json is not current: run bun scripts/guide-names.ts in internal/ui/web');
	process.exit(1);
}
if (problems.length) process.exit(1);
console.log(`${said.size} names on the screen, all found`);
