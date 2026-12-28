/** The question of a form as its settings keep it. */
export type Question = { label?: string; name?: string; [k: string]: unknown };

/** The name of an answer in the data, made from its question: "Endereço de
 *  entrega" gives endereco_de_entrega. */
export const answerName = (label: string) =>
	label
		.normalize('NFD')
		.replace(/\p{Mn}/gu, '')
		.toLowerCase()
		.replace(/[^a-z0-9_]+/g, '_')
		.replace(/^_+|_+$/g, '');

/** Names the answers while the questions are written. A question that stays as
 *  it was keeps its name, also one without any (steps may read it by the name
 *  the server gives it), and so does a name somebody chose. */
export function nameAnswers(before: Question[], after: Question[]): Question[] {
	return after.map((q, i) => {
		const label = q.label ?? '';
		const name = q.name ?? '';
		if (!label || before.some((o) => (o.label ?? '') === label && (o.name ?? '') === name)) return q;
		if (name && name !== answerName(before[i]?.label ?? '')) return q;
		return { ...q, name: answerName(label) };
	});
}
