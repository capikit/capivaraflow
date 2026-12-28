// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { around, contents, excerpt, fold, groupsOf, indexOf, opened, piecesOf } from './reading.js';
import { searcher } from './search.js';
import type { AppBlock, AppPage } from '#lib/types.js';

const block = (id: string, type: string, props: Record<string, unknown>, y = 0): AppBlock => ({ id, type, x: 0, y, w: 12, h: 1, props });
const page = (id: string, title: string, path: string, blocks: AppBlock[], more: Partial<AppPage> = {}): AppPage => ({
	id,
	title,
	path,
	sections: [{ id: 's', blocks }],
	...more
});
const text = (s: string) => [block('b1', 'text', { text: s })];

const PAGES: AppPage[] = [
	page('home', 'Home', '', [block('h', 'heading', { text: 'Harbor Coffee handbook', subtitle: 'How the shop works.' }), block('p', 'pages', {}, 1)]),
	page('open', 'Opening the shop', 'opening', text('# Opening the shop\n\nWhat to do before the first customer.\n\n## Turn on the machine\n\nIt takes **ten minutes** to warm up.\n\n### If it does not start\n\nCheck the plug.\n\n## Count the till\n\n1. Open it\n2. Count the coins'), { group: 'Every day', summary: 'From the door to the first coffee.' }),
	page('beans', 'Buying beans', 'beans', text('## Suppliers\n\n| Name | Days |\n|---|---|\n| Açaí Farm | Monday |\n\n```yaml\ntable: orders\n```'), { group: 'Purchases', summary: 'Who sells and when they deliver.' }),
	page('close', 'Closing', 'closing', text('Turn off the machine and lock the door.'), { group: 'Every day' })
];

describe('the menu', () => {
	test('pages go under their groups, the home page first', () => {
		expect(groupsOf(PAGES).map((g) => [g.title, g.pages.map((p) => p.id)])).toEqual([
			['', ['home']],
			['Every day', ['open', 'close']],
			['Purchases', ['beans']]
		]);
	});
	test('a page without a group is listed before the groups', () => {
		const loose = page('x', 'Loose', 'loose', []);
		expect(groupsOf([...PAGES, loose])[0].pages.map((p) => p.id)).toEqual(['home', 'x']);
	});
	test('the page before and after follow the menu, not the order the pages were made in', () => {
		expect(around(PAGES, 'open')).toMatchObject({ before: { id: 'home' }, after: { id: 'close' } });
		expect(around(PAGES, 'beans').after).toBeUndefined();
		expect(around(PAGES, 'nobody')).toEqual({});
	});
});

describe('the index', () => {
	test('lists every page but the home one', () => {
		expect(indexOf(PAGES, undefined).map((g) => g.title)).toEqual(['Every day', 'Purchases']);
	});
	test('or the groups it names, in its order and with what it says of them', () => {
		expect(indexOf(PAGES, [{ name: 'purchases', text: 'Who sells to us.' }, 'Every day', { name: 'Nothing' }, { name: ' ' }])).toMatchObject([
			{ title: 'Purchases', text: 'Who sells to us.' },
			{ title: 'Every day', text: undefined }
		]);
	});
});

describe('the title of a page', () => {
	test('is written once, whether a heading or the text repeats it', () => {
		const a = opened(PAGES[1]);
		expect(a.title).toBe('Opening the shop');
		expect(a.page.sections[0].blocks[0].props.text).toStartWith('What to do');
		expect(PAGES[1].sections[0].blocks[0].props.text).toStartWith('# Opening');
		const b = opened(page('p', 'Buying beans', 'x', [block('h', 'heading', { text: 'Buying Beans', subtitle: 'From whom' }), block('t', 'text', { text: 'Hi' }, 1)]));
		expect(b).toMatchObject({ title: 'Buying Beans', lead: 'From whom' });
		expect(b.page.sections[0].blocks.map((x) => x.id)).toEqual(['t']);
	});
	test('a first heading that says something else stays', () => {
		const p = page('p', 'Beans', 'beans', text('# Where we buy\n\nText'));
		expect(opened(p)).toEqual({ title: 'Beans', lead: '', page: p });
	});
	test('the home page is called what its first heading says', () => {
		expect(opened(PAGES[0])).toMatchObject({ title: 'Harbor Coffee handbook', lead: 'How the shop works.' });
		expect(opened(page('h', 'Home', '', text('# Welcome `here`\nText'))).title).toBe('Welcome here');
	});
});

test('the headings of a page, without its title', () => {
	expect(contents(PAGES[1])).toEqual([
		{ depth: 2, text: 'Turn on the machine', id: 'h-turn-on-the-machine' },
		{ depth: 3, text: 'If it does not start', id: 'h-if-it-does-not-start' },
		{ depth: 2, text: 'Count the till', id: 'h-count-the-till' }
	]);
	const blocks = [block('a', 'heading', { text: 'First' }), block('b', 'card', { title: 'No' }, 1), block('c', 'text', { text: '# Second' }, 2)];
	expect(contents(page('p', 'P', 'p', blocks)).map((x) => x.text)).toEqual(['First', 'Second']);
});

describe('the search', () => {
	const pieces = piecesOf(PAGES);
	const find = searcher(PAGES);
	const where = (asked: string) => find(asked).map((f) => f.page + (f.anchor ? '#' + f.anchor : ''));

	test('has a piece for each heading, with the words under it', () => {
		expect(pieces.filter((p) => p.page === 'open').map((p) => [p.heading, p.text])).toEqual([
			['', 'From the door to the first coffee. What to do before the first customer.'],
			['Turn on the machine', 'It takes ten minutes to warm up.'],
			['If it does not start', 'Check the plug.'],
			['Count the till', 'Open it Count the coins']
		]);
	});
	test('a card and a code block are searched too', () => {
		const p = piecesOf([page('p', 'P', 'p', [block('c', 'card', { eyebrow: 'New', title: 'Rooms', text: 'People **and** agents' })])]);
		expect(p[0].text).toBe('New Rooms People and agents');
		expect(where('orders')).toEqual(['beans#h-suppliers']);
	});
	test('leads to the heading that says it', () => {
		expect(where('warm')[0]).toBe('open#h-turn-on-the-machine');
		expect(where('buying beans')[0]).toBe('beans');
	});
	test('accents, capitals, the end of a word and one wrong letter do not matter', () => {
		expect(where('acai')).toEqual(['beans#h-suppliers']);
		expect(where('SUPPLI')).toEqual(['beans#h-suppliers']);
		expect(where('machne')).toContain('close');
	});
	test('every word has to be there, unless no part has them all', () => {
		expect(where('machine door')).toEqual(['close']);
		expect(where('plug monday').sort()).toEqual(['beans#h-suppliers', 'open#h-if-it-does-not-start']);
		expect(where('zebra')).toEqual([]);
	});
	test('one page does not fill the list', () => {
		const long = page('l', 'Long', 'long', text(Array.from({ length: 9 }, (_, i) => `## Part ${i}\n\nbeans`).join('\n\n')));
		expect(searcher([long, ...PAGES])('beans').filter((f) => f.page === 'l')).toHaveLength(3);
	});
});

describe('the words around what was found', () => {
	test('come with the match apart, as it was written', () => {
		expect(excerpt('We buy from Açaí Farm on Mondays', ['acai'])).toEqual(['We buy from ', 'Açaí', ' Farm on Mondays']);
		expect(excerpt('Nothing here', [])).toEqual(['Nothing here']);
	});
	test('are cut at whole words on both sides', () => {
		const long = 'one two three four five six seven '.repeat(20) + 'needle ' + 'eight nine ten '.repeat(20);
		const out = excerpt(long, ['needle'], 80).join('');
		expect(out).toStartWith('…');
		expect(out).toEndWith('…');
		expect(out).toContain('needle');
		expect(out.length).toBeLessThan(90);
	});
	test('fold', () => expect(fold('Ação ÚNICA')).toBe('acao unica'));
});
