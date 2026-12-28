// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { subjectOf } from './toolline';

const id = '01a2adbc-e8af-7619-89a9-4cc0b1735858';

describe('what a call was about', () => {
	const cases: [string, string, Record<string, any>, string, string?][] = [
		['a new workflow', 'create_workflow', { name: 'Weekly news' }, 'Weekly news'],
		['a workflow opened by its name', 'open_workflow', { workflow: 'news' }, 'news'],
		['one opened by its id', 'open_workflow', { workflow: id }, 'Weekly news', '{"name":"Weekly news"}'],
		['one that was not found', 'open_workflow', { workflow: id }, '', 'no single workflow is called…'],
		['the runs of a workflow', 'list_executions', { workflow: id }, ''],
		['a table', 'query_table', { name: 'orders', limit: 5 }, 'orders'],
		['an app', 'save_app', { app: { name: 'Shop', slug: 'shop' } }, 'Shop'],
		['an app that keeps its name', 'save_app', { app: { slug: 'shop' } }, 'shop'],
		['an app read by its id', 'get_app', { app: id }, ''],
		['a page', 'save_app_page', { app: 'shop', page: { title: 'Prices', path: 'prices' } }, 'Prices'],
		['a site', 'write_site', { name: 'Handbook', language: 'es' }, 'Handbook'],
		['a site in an app', 'write_site', { app: 'docs', language: 'es' }, 'docs'],
		['a resource', 'edit_infra', { kind: 'container', name: 'shop', changes: 'copies: 2' }, 'shop'],
		['the resources of a file', 'apply_infra', { yaml: 'kind: container\nname: shop\nenv:\n  name: x\n---\nkind: volume\nname: "shop-data" # kept\n' }, 'shop, shop-data'],
		['many resources', 'diff_infra', { yaml: 'name: a\n---\nname: b\n---\nname: c\n---\nname: d' }, 'a, b, c…'],
		['an action', 'infra_action', { kind: 'container', name: 'shop', action: 'restart' }, 'shop, restart'],
		['an action of a whole kind', 'infra_action', { kind: 'image', action: 'prune' }, 'prune'],
		['a running copy by its id', 'container_action', { container: id, action: 'stop' }, 'stop'],
		['its logs', 'container_logs', { container: 'shop-1' }, 'shop-1'],
		['step types', 'get_node_type', { types: ['core.set', 'http.request'] }, 'core.set, http.request'],
		['one step type', 'get_node_type', { type: 'core.set' }, 'core.set'],
		['a search', 'search_node_types', { query: 'send mail' }, '“send mail”'],
		['a page of the web', 'fetch_url', { url: 'https://example.com' }, 'https://example.com'],
		['a page of the documentation', 'product_docs', { page: 'cli' }, 'cli'],
		['a list', 'list_tables', {}, ''],
		['nothing to go by', 'open_workflow', {}, ''],
		['an input of another shape', 'save_app', { app: 'text' }, '']
	];
	for (const [what, tool, input, want, result] of cases)
		test(what, () => expect(subjectOf(tool, input, result)).toBe(want));
	test('no input at all', () => expect(subjectOf('list_apps')).toBe(''));
});
