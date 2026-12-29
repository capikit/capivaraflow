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
	test('say why in the same language', () => {
		const used = 'Shop is used by 2 workflow(s) or connection(s); take it out of them first';
		expect(said('module: ' + used, 'module', 'pt-BR')).toBe('Shop está em uso. Fluxos ou conexões que usam este módulo: 2. Tire o módulo deles antes');
		const gone = 'its folder was deleted, but it is still running until the server restarts: ';
		expect(said(gone + used, '', 'pt-BR')).toBe('A pasta dele foi apagada, mas ele continua funcionando até o servidor reiniciar: Shop está em uso. Fluxos ou conexões que usam este módulo: 2. Tire o módulo deles antes');
		expect(said(gone + 'module shop: 1 active workflow(s) start with its triggers (shop.sold); deactivate them first', '', 'es')).toBe(
			'Su carpeta se borró, pero sigue funcionando hasta que el servidor se reinicie: El módulo shop está en uso. Flujos activos que empiezan con sus disparadores (shop.sold): 1. Desactiva esos flujos antes'
		);
		expect(said(gone + 'the disk is full', '', 'pt-BR')).toEndWith('reiniciar: the disk is full');
	});
	test('stay in English when nobody translated them', () => {
		expect(said('the moon is full', undefined, 'pt-BR')).toBe('the moon is full');
		expect(said('signal: say which signal: SIGHUP, HUP or 1', 'signal', 'pt-BR')).toBe('signal: say which signal: SIGHUP, HUP or 1');
	});
});
