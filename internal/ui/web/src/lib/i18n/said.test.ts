// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { said } from './said';

describe('messages of the server', () => {
	test('are shown in the language of the person', () => {
		expect(said('wrong e-mail or password', '', 'pt-BR')).toBe('E-mail ou senha incorretos');
		expect(said('wrong e-mail or password', '', 'es')).toBe('Correo o contraseña incorrectos');
		expect(said('email: another account has this e-mail', 'email', 'en')).toBe('Another account has this e-mail');
	});
	test('lose the name of the field in front, and say which one is empty', () => {
		expect(said('email: another account has this e-mail', 'email', 'pt-BR')).toBe('Já existe uma conta com este e-mail');
		expect(said('name: required', 'name', 'pt-BR')).toBe('Preencha o campo Nome');
		expect(said('name: required', 'name', 'en')).toBe('Fill in the field Name');
	});
	test('keep what the server wrote in them', () => {
		expect(said('table "orders" already exists', undefined, 'pt-BR')).toBe('Já existe uma tabela chamada orders');
		expect(said('line 3: column price: "ten" is not a number', undefined, 'pt-BR')).toBe('Linha 3: Coluna price: ten não é um número');
		expect(said('table "orders": column "total" already exists', undefined, 'es')).toBe('Ya existe una columna llamada total');
	});
	test('stay in English when nobody translated them', () => {
		expect(said('the moon is full', undefined, 'pt-BR')).toBe('the moon is full');
		expect(said('signal: say which signal: SIGHUP, HUP or 1', 'signal', 'pt-BR')).toBe('signal: say which signal: SIGHUP, HUP or 1');
	});
});
