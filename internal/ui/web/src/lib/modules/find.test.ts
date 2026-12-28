// @ts-nocheck: run with `bun test`, whose types this project does not install.
import { describe, expect, test } from 'bun:test';
import { fit } from './find';

const excel = { name: 'Excel', product: 'Microsoft Excel' };
const rows = 'Read, add and change rows of Excel workbooks kept in OneDrive or SharePoint.';

describe('the search of the modules', () => {
	test('finds a module by the name its steps have in the editor', () => {
		expect(fit(excel, rows, 'Microsoft Excel')).toBe(1);
		expect(fit(excel, rows, 'excel')).toBe(1);
		expect(fit({ name: 'Exchange rates', product: 'Frankfurter' }, 'Reference exchange rates.', 'frankf')).toBe(1);
	});
	test('finds it by its description, after the ones named so', () => {
		expect(fit(excel, rows, 'sharepoint rows')).toBeGreaterThan(0);
		expect(fit(excel, rows, 'point')).toBeGreaterThan(0);
		expect(fit(excel, rows, 'point')).toBeLessThan(fit(excel, rows, 'sharepoint'));
	});
	test('leaves out what has nothing to do with it, and nothing when nothing is typed', () => {
		expect(fit(excel, rows, 'calendar')).toBe(0);
		expect(fit({ name: 'Notion' }, '', '')).toBe(1);
	});
});
