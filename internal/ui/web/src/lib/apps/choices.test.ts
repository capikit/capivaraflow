// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { choicesOf } from './choices';

test('the answers of a choice come from a list or from text', () => {
	expect(choicesOf(['Site', 'Loja, com estoque'])).toEqual(['Site', 'Loja, com estoque']);
	expect(choicesOf('Site\n Loja, com estoque \n\n')).toEqual(['Site', 'Loja, com estoque']);
	expect(choicesOf('Site, Loja')).toEqual(['Site', 'Loja']);
	expect(choicesOf('Site\\nLoja, com estoque')).toEqual(['Site', 'Loja, com estoque']);
	expect(choicesOf(undefined)).toEqual([]);
});
