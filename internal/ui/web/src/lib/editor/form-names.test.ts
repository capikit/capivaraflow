// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { nameAnswers } from './form-names';

describe('the names of the answers of a form', () => {
	test('follow the question while it is written, without its accents', () => {
		let form = [{ label: '' }];
		for (const label of ['E', 'Ende', 'Endereço', 'Endereço de entrega', 'Qual é?']) form = nameAnswers(form, [{ ...form[0], label }]);
		expect(form).toEqual([{ label: 'Qual é?', name: 'qual_e' }]);
	});
	test('stay when somebody chose them', () => {
		expect(nameAnswers([{ label: 'Endereço', name: 'address' }], [{ label: 'Endereço completo', name: 'address' }])[0].name).toBe('address');
		expect(nameAnswers([{ label: 'Endereço', name: 'endereco' }], [{ label: 'Endereço', name: 'address' }])[0].name).toBe('address');
	});
	test('stay as they were in a form made before', () => {
		const before = [{ label: 'Nome' }, { label: 'Endereço' }];
		expect(nameAnswers(before, [...before, { label: '', type: 'text' }]).map((q) => q.name)).toEqual([undefined, undefined, undefined]);
		expect(nameAnswers(before, [{ label: 'Endereço' }])).toEqual([{ label: 'Endereço' }]);
		expect(nameAnswers(before, [before[0], { label: 'Endereço', required: true }])[1].name).toBeUndefined();
	});
});
