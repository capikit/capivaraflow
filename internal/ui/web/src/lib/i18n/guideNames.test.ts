// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { names, scan } from './guideNames';

const guide = path.resolve(import.meta.dir, '../../../../../../docs/guide');

describe('names on the screen in the guide', () => {
	test('the texts in bold are read outside code', () => {
		const page = 'Choose **Settings** → **Members**, not `**this**`.\n\n```bash\necho **nor this**\n```\n\n**Settings** again.';
		expect(scan(page)).toEqual(['Settings', 'Members']);
	});

	test('a name comes with its translations, and one that is nowhere is a problem', () => {
		const { found, problems } = names(['Settings', 'Settingz']);
		expect(found).toEqual({ Settings: { 'pt-BR': 'Configurações', es: 'Configuración' } });
		expect(problems.map((p) => p.name)).toEqual(['Settingz']);
	});

	test('the button that makes a new thing agrees with the name of its kind', () => {
		expect(names(['New container', 'New network'])).toEqual({
			found: {
				'New container': { 'pt-BR': 'Novo contêiner', es: 'Nuevo contenedor' },
				'New network': { 'pt-BR': 'Nova rede', es: 'Nueva red' }
			},
			problems: []
		});
	});

	test('two buttons with one English name: the file says which one', () => {
		expect(names(['Add']).problems[0].why).toContain('choose its translation');
		const kept = { Add: { 'pt-BR': 'Somar', es: 'Sumar' } };
		expect(names(['Add'], kept)).toEqual({ found: kept, problems: [] });
	});

	test('every name the guide writes in bold is on the screen, and names.json is current', () => {
		const kept = JSON.parse(readFileSync(path.join(guide, 'names.json'), 'utf8'));
		const said = readdirSync(guide)
			.filter((f) => f.endsWith('.md'))
			.flatMap((f) => scan(readFileSync(path.join(guide, f), 'utf8')));
		const { found, problems } = names([...new Set(said)], kept);
		expect(problems).toEqual([]);
		expect(kept).toEqual(found); // or run bun scripts/guide-names.ts in internal/ui/web
	});
});
