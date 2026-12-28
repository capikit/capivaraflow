import { readFile } from 'node:fs/promises';
import { test, expect, createWorkflow, noSidewaysScroll, shot, theme, workspace } from './fixtures';
import type { Page } from '@playwright/test';

const H = { 'X-Requested-With': 'capivaraflow' };

test.use({ timezoneId: 'America/Sao_Paulo' });

/** A table of customers, with a workflow that uses it. */
async function customers(page: Page, name: string) {
	const base = `/api/v1/workspaces/${await workspace(page)}/tables`;
	const made = await page.request.post(base, {
		headers: H,
		data: {
			name,
			columns: [
				{ name: 'name', type: 'text' },
				{ name: 'city', type: 'text' },
				{ name: 'orders', type: 'number' },
				{ name: 'subscribed', type: 'boolean' },
				{ name: 'since', type: 'date' }
			]
		}
	});
	expect(made.ok(), await made.text()).toBeTruthy();
	const rows = await page.request.post(`${base}/${name}/rows`, {
		headers: H,
		data: [
			{ name: 'João Álvares', city: 'Belém', orders: 12, subscribed: true, since: '2026-03-01' },
			{ name: 'Ana Lima', city: 'São Paulo', orders: 7.5, subscribed: false, since: '2026-12-20' },
			{ name: 'Bruno Reis', city: 'Lisboa', orders: 140 }
		]
	});
	expect(rows.ok(), await rows.text()).toBeTruthy();
	await createWorkflow(page, `Welcome ${name}`, [
		{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
		{ id: 'b', type: 'table.insert', name: 'Save the person', params: { table: name, values: { city: 'Belém' } }, position: { x: 200, y: 0 } },
		{ id: 'c', type: 'table.query', name: 'Count them', params: { table: name }, position: { x: 400, y: 0 } }
	]);
}

for (const mode of ['light', 'dark'] as const) {
	test(`rows are found, filtered and put in order (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const table = `customers_${mode}_${Date.now()}`;
		await customers(page, table);
		await page.goto(`/data?table=${table}`);
		const seen = (text: string) => page.getByText(text, { exact: true }).filter({ visible: true });
		await expect(seen('Ana Lima')).toHaveCount(1);
		// A no is not an empty value.
		await expect(seen('Yes')).toHaveCount(1);
		await expect(seen('No')).toHaveCount(1);
		await noSidewaysScroll(page);
		await shot(page, 'data-rows');

		const search = page.getByRole('searchbox', { name: 'Find in the rows' });
		await search.fill('joao belem');
		await expect(seen('João Álvares')).toHaveCount(1);
		await expect(seen('Ana Lima')).toHaveCount(0);
		await search.fill('nobody');
		await expect(page.getByText('No row has what you are looking for.')).toBeVisible();
		await page.getByRole('button', { name: 'Show all rows' }).click();
		await expect(search).toHaveValue('');
		await expect(seen('Ana Lima')).toHaveCount(1);

		const filter = page.getByRole('button', { name: 'Filter', exact: true });
		if (isMobile) for (const b of [filter, page.getByRole('button', { name: 'Sort', exact: true })]) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await filter.click();
		const form = page.getByRole('form', { name: 'Only rows where' });
		await form.getByRole('combobox', { name: 'Column' }).click();
		await page.getByRole('option', { name: 'orders' }).click();
		await form.getByRole('combobox', { name: 'Condition' }).click();
		await page.getByRole('option', { name: 'is more than' }).click();
		await form.getByLabel('Value').fill('7,6');
		await shot(page, 'data-filter');
		await form.getByRole('button', { name: 'Add filter' }).click();
		await expect(seen('Ana Lima')).toHaveCount(0);
		await expect(seen('Bruno Reis')).toHaveCount(1);
		await filter.click();
		await form.getByRole('combobox', { name: 'Column' }).click();
		await page.getByRole('option', { name: 'subscribed' }).click();
		await expect(form.getByLabel('Value')).toHaveCount(0);
		await form.getByRole('button', { name: 'Add filter' }).click();
		await expect(seen('Bruno Reis')).toHaveCount(0);
		await expect(seen('João Álvares')).toHaveCount(1);
		await noSidewaysScroll(page);
		await shot(page, 'data-filtered');
		await page.getByRole('button', { name: 'Remove the filter: orders is more than 7,6' }).click();
		await page.getByRole('button', { name: 'Remove the filter: subscribed is Yes' }).click();
		await expect(seen('Bruno Reis')).toHaveCount(1);

		// On a phone everything of a computer: the order, and what is done with a row.
		if (isMobile) {
			await page.getByRole('button', { name: 'Sort', exact: true }).click();
			await page.getByRole('menuitemradio', { name: 'orders' }).click();
			const names = page.getByRole('definition').filter({ hasText: /João|Ana|Bruno/ });
			await expect(names).toHaveText(['Ana Lima', 'João Álvares', 'Bruno Reis']);
			await page.getByRole('button', { name: 'Actions for row 2' }).click();
			await expect(page.getByRole('menuitem', { name: 'Copy as JSON' })).toBeVisible();
			await shot(page, 'data-row-menu');
			await page.getByRole('menuitem', { name: 'Duplicate' }).click();
			await expect(seen('Ana Lima')).toHaveCount(2);
			await page.getByRole('button', { name: 'Actions for row 4' }).click();
			await page.getByRole('menuitem', { name: 'Delete row' }).click();
			await page.getByRole('alertdialog').getByRole('button', { name: 'Delete row' }).click();
			await expect(seen('Ana Lima')).toHaveCount(1);
		}
	});

	test(`columns are renamed and deleted knowing what uses them (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const table = `people_${mode}_${Date.now()}`;
		await customers(page, table);
		await page.goto(`/data?table=${table}`);
		await expect(page.getByRole('searchbox', { name: 'Find in the rows' })).toBeVisible(); // the table is open
		await page.getByRole('button', { name: 'More', exact: true }).first().click();
		await page.getByRole('menuitem', { name: 'Rename or delete columns' }).click();
		const list = page.getByRole('dialog', { name: 'Columns' });
		const rename = list.getByRole('button', { name: 'Rename city' });
		// The dialog grows to its size as it opens.
		if (isMobile) await expect.poll(async () => (await rename.boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await shot(page, 'data-columns');
		await rename.click();
		const ask = page.getByRole('dialog', { name: 'Rename column' });
		await expect(ask).toContainText('These name this column, and are not changed by themselves:');
		await expect(ask).toContainText(`workflow Welcome ${table} (steps: Save the person)`);
		await shot(page, 'data-rename-column');
		await ask.getByLabel('Name').fill('Town');
		await ask.getByRole('button', { name: 'Rename' }).click();
		await expect(list.getByText('town', { exact: true })).toBeVisible();

		await list.getByRole('button', { name: 'Delete since' }).click();
		const sure = page.getByRole('alertdialog');
		await expect(sure).toContainText('No workflow or app names this column.');
		await expect(sure).toContainText('These use the table without naming the column. Look at them too:');
		await sure.getByRole('button', { name: 'Delete column' }).click();
		await expect(list.getByText('town', { exact: true })).toBeVisible(); // the list is back
		await expect(list.getByText('since', { exact: true })).toHaveCount(0);
		await page.keyboard.press('Escape');
		await expect(list).toHaveCount(0);

		await page.getByRole('button', { name: 'More', exact: true }).first().click();
		await page.getByRole('menuitem', { name: 'Delete table' }).click();
		await expect(sure).toContainText('These use it, and stop working until you change them:');
		await expect(sure).toContainText(`workflow Welcome ${table} (steps: Save the person, Count them)`);
		await noSidewaysScroll(page);
		await shot(page, 'data-delete-table');
		await sure.getByRole('button', { name: 'Delete table' }).click();
		await expect(page.getByText(table, { exact: true })).toHaveCount(0);
	});

	test(`a spreadsheet becomes a table and goes out as one (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.goto('/data');
		await page.getByRole('button', { name: 'Table', exact: true }).first().click();
		const form = page.getByRole('dialog', { name: 'New table' });
		const name = `Visits ${mode} ${Date.now()}`;
		const table = name.toLowerCase().replaceAll(' ', '_');
		await form.locator('input[type="file"]').setInputFiles({
			name: `${name}.csv`,
			mimeType: 'text/csv',
			buffer: Buffer.from('Cidade;Valor;Pago\nBelém;1.250,50;Sim\nSão Paulo;80;Não\n')
		});
		await expect(form.getByLabel('Name')).toHaveValue(table);
		await expect(form.getByText('Its first line names the columns, and its rows come too.')).toBeVisible();
		await shot(page, 'data-new-file');
		await form.getByRole('button', { name: 'Create table' }).click();
		await expect(page.getByText('2 rows imported')).toBeVisible();
		await expect(page).toHaveURL(new RegExp(`table=${table}`));
		await expect(page.getByText('Yes', { exact: true }).filter({ visible: true })).toHaveCount(1);
		const made = await (await page.request.get(`/api/v1/workspaces/${await workspace(page)}/tables/${table}`, { headers: H })).json();
		expect(made.columns).toEqual([
			{ name: 'cidade', type: 'text' },
			{ name: 'valor', type: 'number' },
			{ name: 'pago', type: 'boolean' }
		]);

		await page.getByRole('button', { name: 'More', exact: true }).first().click();
		await page.getByRole('menuitem', { name: 'Export CSV' }).click();
		const out = page.getByRole('dialog', { name: 'Export CSV' });
		await expect(out.getByRole('combobox', { name: 'Between the values' })).toContainText('Comma');
		await out.getByRole('combobox', { name: 'Between the values' }).click();
		await page.getByRole('option', { name: 'Semicolon' }).click();
		await noSidewaysScroll(page);
		await shot(page, 'data-export');
		const [file] = await Promise.all([page.waitForEvent('download'), out.getByRole('button', { name: 'Download' }).click()]);
		expect(file.suggestedFilename()).toBe(`${table}.csv`);
		const text = await readFile(await file.path(), 'utf8');
		expect(text.startsWith('\ufeffid;cidade;valor;pago;')).toBe(true);
		expect(text).toContain('1;Belém;1250,5;true;');
	});
}
