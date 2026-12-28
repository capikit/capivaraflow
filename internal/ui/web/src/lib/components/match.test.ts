// @ts-nocheck: run with `bun test`, whose types are not in this project.
import { expect, test } from 'bun:test';
import { score } from './match';

const types = [
	{ name: 'Basic auth', also: ['httpBasic', 'User', 'Password', 'HTTP request'] },
	{ name: 'Container registry', also: ['dockerRegistry', 'Registry', 'Password or token'] },
	{ name: 'Mailbox (IMAP)', also: ['imap', 'Password', 'New e-mail'] },
	{ name: 'Redis', also: ['redis', 'Host', 'Password'] },
	{ name: 'SMTP', also: ['smtp', 'Password', 'Send email'] },
	{ name: 'SSH', also: ['ssh', 'Password', 'Private key (PEM)', 'Run a command over SSH'] }
];
/** What a list shows for the words typed, the best answer first. */
const found = (typed) =>
	types
		.map((x) => [x.name, score(x.name, typed, x.also)])
		.filter(([, n]) => n > 0)
		.sort((a, b) => b[1] - a[1])
		.map(([name]) => name);

test('the name typed comes first, and what only looks like it does not come', () => {
	expect(found('SSH')).toEqual(['SSH']);
	expect(found('redis')).toEqual(['Redis']);
	expect(found('regis')).toEqual(['Container registry']);
	expect(found('nothing')).toEqual([]);
	expect(found('  ')).toHaveLength(types.length);
});

test('it is also found by what it asks for and by the steps that use it', () => {
	expect(found('e-mail')).toEqual(['Mailbox (IMAP)', 'SMTP']);
	expect(found('email')).toEqual(['Mailbox (IMAP)', 'SMTP']);
	expect(found('password')).toHaveLength(types.length);
	expect(found('private key')).toEqual(['SSH']);
	expect(score('Banco de dados PostgreSQL', 'postgres')).toBeGreaterThan(score('Outro', 'postgres', ['postgres']));
	expect(score('Usuário e senha (Basic auth)', 'USUARIO')).toBe(1);
});
