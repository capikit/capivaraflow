// @ts-nocheck: run with `bun test`, whose types are not in this project.
import { expect, test } from 'bun:test';
import { conditionsOf, slug, takesValue, toQuery } from './conditions';

test('a filter is asked as the server takes it', () => {
	expect(toQuery({ column: 'name', op: 'contains', value: 'Ana' }, 'text')).toEqual({ column: 'name', op: 'contains', value: 'Ana' });
	expect(toQuery({ column: 'total', op: 'more', value: '10,5' }, 'number')).toEqual({ column: 'total', op: 'gt', value: 10.5 });
	expect(toQuery({ column: 'paid', op: 'no', value: 'left over' }, 'boolean')).toEqual({ column: 'paid', op: 'eq', value: false });
	expect(toQuery({ column: 'day', op: 'since', value: '2026-12-01' }, 'date')).toEqual({ column: 'day', op: 'gte', value: '2026-12-01T00:00:00Z' });
	expect(toQuery({ column: 'created_at', op: 'since', value: '2026-12-01' }, 'date').value).toBe(new Date(2026, 11, 1).toISOString());
	expect(toQuery({ column: 'day', op: 'empty', value: '2026-12-01' }, 'date')).toEqual({ column: 'day', op: 'empty' });
	expect(toQuery({ column: 'note', op: 'filled', value: '' }, 'text')).toEqual({ column: 'note', op: 'notEmpty' });
});

test('each type has its conditions, and only some take a value', () => {
	for (const type of ['text', 'number', 'boolean', 'date', 'json'] as const) expect(conditionsOf(type).length).toBeGreaterThan(2);
	expect(takesValue('contains')).toBe(true);
	expect(takesValue('yes')).toBe(false);
	expect(takesValue('filled')).toBe(false);
});

test('a name is adapted as the server does', () => {
	expect(slug('Cotações 2026 (São Paulo).csv')).toBe('cotacoes_2026_sao_paulo_csv');
	expect(slug('  __ ')).toBe('');
});
