// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { groupOf, titleIn, toolsOf } from './tools.js';

const step = (type, category, more = {}) => ({
	type,
	category,
	kind: 'action',
	displayName: type,
	...more
});
const types = [
	step('core.if', 'logic'),
	step('core.code', 'data'),
	step('core.set', 'data'),
	step('table.query', 'data', { layer: 'data' }),
	step('email.send', 'communication'),
	step('trigger.email', 'trigger', { kind: 'trigger' }),
	step('trigger.manual', 'trigger', { kind: 'trigger' }),
	step('ssh.file', 'infra'),
	step('slack.webhook', 'communication', { product: 'Slack' }),
	step('slack-app.postMessage', 'communication', { product: 'Slack' }),
	step('trigger.telegram', 'trigger', { kind: 'trigger', product: 'Telegram' }),
	step('telegram.sendMessage', 'communication', { product: 'Telegram' }),
	step('postgres.query', 'data', { layer: 'data', product: 'PostgreSQL' })
];

describe('the step picker', () => {
	it('puts everything of one tool together, built in or from a module', () => {
		const { outside } = toolsOf(types);
		expect(outside.map((t) => t.name)).toEqual(['PostgreSQL', 'Slack', 'Telegram']);
		expect(outside[1].steps.map((n) => n.type)).toEqual(['slack.webhook', 'slack-app.postMessage']);
		expect(outside[2].starts.map((n) => n.type)).toEqual(['trigger.telegram']);
	});
	it('groups its own steps and leaves no group empty', () => {
		const { own } = toolsOf(types);
		expect(own.map((t) => t.id)).toEqual([
			'trigger',
			'logic',
			'data',
			'code',
			'tables',
			'email',
			'ssh'
		]);
		expect(own[0].starts.map((n) => n.type)).toEqual([
			'trigger.email',
			'trigger.manual',
			'trigger.telegram'
		]);
	});
	it('never loses a step, whatever its category', () => {
		expect(groupOf(step('new.kind', 'something'))).toBe('data');
	});
	it('can offer only what starts a workflow', () => {
		const { own, outside } = toolsOf(types, true);
		expect(own.map((t) => t.id)).toEqual(['trigger', 'email']);
		expect(outside.map((t) => t.name)).toEqual(['Telegram']);
	});
	it('drops the tool from the title inside the tool', () => {
		const slack = toolsOf(types).outside[1];
		expect(titleIn(slack, 'Slack: post message')).toBe('Post message');
		expect(titleIn(slack, 'Upload a file')).toBe('Upload a file');
	});
	it('offers the official modules that are not installed', () => {
		const mod = (module, product, more = {}) => ({
			module,
			name: product,
			product,
			included: true,
			installed: false,
			triggers: [],
			...more
		});
		const modules = [
			mod('notion', 'Notion'),
			mod('slack-app', 'Slack', { triggers: ['slack-app.event'] }),
			mod('trello', 'Trello', { installed: true }),
			mod('shop', 'Shop', { included: false })
		];
		const lists = toolsOf(types, false, modules);
		expect(lists.more.map((t) => t.name)).toEqual(['Notion']);
		// A tool that already has steps keeps its place and says there is more.
		expect(lists.outside.find((t) => t.name === 'Slack').offers).toHaveLength(1);
		// Looking for what starts a workflow offers only modules that can.
		expect(toolsOf(types, true, modules).more.map((t) => t.name)).toEqual(['Slack']);
	});
});
