import { dict } from './dict';
import nodeTexts from './nodes.json';
import infraTexts from './infra.json';
import saidTexts from './said.json';
import { sentence } from './said';

// In the user guide (docs/guide) a text in bold is a name on the screen: a
// button, a menu, a field, a step. This finds each one among the texts of the
// interface, so the guide never sends somebody to a button that is not there,
// and gives its translations (scripts/guide-names.ts keeps them in a file).

/** English name → what Portuguese and Spanish screens show. */
export type Names = Record<string, { 'pt-BR': string; es: string }>;

// Steps whose name is the same in every language, so they have no translation.
const same = ['CSV', 'Markdown', 'XML'];

/** The texts in bold of a page, outside code. */
export function scan(page: string): string[] {
	const prose = page.replace(/^(```|~~~)[\s\S]*?^\1.*$/gm, '').replace(/`[^`\n]*`/g, '');
	return [...new Set([...prose.matchAll(/\*\*(.+?)\*\*/g)].map((m) => m[1].trim()))];
}

function translations(): Map<string, Map<string, { 'pt-BR': string; es: string }>> {
	const all = new Map<string, Map<string, { 'pt-BR': string; es: string }>>();
	const add = (en: string, pt: string, es: string) => {
		const of = all.get(en) ?? new Map();
		of.set(pt + '\u0000' + es, { 'pt-BR': pt, es });
		all.set(en, of);
	};
	for (const name of same) add(name, name, name);
	for (const [en, pt, es] of Object.values(dict)) add(en, pt, es);
	// One text, "New {kind}", is the button of every kind of infrastructure.
	const [en, pt, es] = dict['infra.new'];
	for (const [key, kind] of Object.entries(dict))
		if (/^kind\.[a-z]+$/.test(key))
			add(en.replace('{kind}', kind[0]), pt.replace('{kind}', kind[1]), es.replace('{kind}', kind[2]));
	for (const texts of [nodeTexts, infraTexts] as unknown as Record<string, [string, string]>[])
		for (const [en, [pt, es]] of Object.entries(texts)) add(en, pt, es);
	// What the server answers, as the screen shows it.
	for (const [en, [pt, es]] of Object.entries(saidTexts as unknown as Record<string, [string, string]>)) add(sentence(en), pt, es);
	return all;
}

/** The names asked for, translated. When two buttons share an English name
 *  and not their translation, kept (the file as it is) says which one. */
export function names(asked: string[], kept: Names = {}): { found: Names; problems: { name: string; why: string }[] } {
	const all = translations();
	const found: Names = {};
	const problems: { name: string; why: string }[] = [];
	for (const name of [...asked].sort()) {
		const of = all.get(name);
		if (!of) {
			problems.push({ name, why: 'no text on the screen is called that (bold is only for names on the screen)' });
			continue;
		}
		const choices = [...of.values()];
		const chosen = choices.find((c) => c['pt-BR'] === kept[name]?.['pt-BR'] && c.es === kept[name]?.es);
		if (choices.length > 1 && !chosen) {
			problems.push({ name, why: `choose its translation in docs/guide/names.json: ${choices.map((c) => JSON.stringify(c)).join(' or ')}` });
			continue;
		}
		found[name] = chosen ?? choices[0];
	}
	return { found, problems };
}
