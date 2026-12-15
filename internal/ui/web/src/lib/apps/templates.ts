import { LayoutTemplate, Megaphone, Columns3, Gauge, ChartLine, ClipboardList, Image, Square } from '@lucide/svelte';
import type { AppBlock, AppSection, AppStyle } from '#lib/types.js';

// Ready-made sections: a starting arrangement of blocks the person then
// fills in. Labels are i18n keys; the sample texts are placeholders in the
// editor's language, written when the section is added.

export interface SectionTemplate {
	id: string;
	label: string;
	description: string;
	icon: any;
	build: (say: (key: string) => string) => { name: string; style?: AppStyle; blocks: Omit<AppBlock, 'id'>[] };
}

const b = (type: string, x: number, y: number, w: number, h: number, props: Record<string, any> = {}, style?: AppStyle): Omit<AppBlock, 'id'> => ({
	type,
	x,
	y,
	w,
	h,
	props,
	...(style ? { style } : {})
});

export const TEMPLATES: SectionTemplate[] = [
	{ id: 'blank', label: 'Empty section', description: 'tpl.blank', icon: Square, build: () => ({ name: '', blocks: [] }) },
	{
		id: 'hero',
		label: 'Opening',
		description: 'tpl.hero',
		icon: Megaphone,
		build: (say) => ({
			name: say('Opening'),
			style: { background: '#0f1a30', color: '#f4f7fb', padding: 72, width: 'narrow', align: 'center' },
			blocks: [
				b('heading', 0, 0, 12, 3, { text: say('tpl.hero.title'), subtitle: say('tpl.hero.subtitle') }, { size: 'xl', align: 'center' }),
				b('button', 0, 3, 12, 2, { label: say('tpl.hero.button'), link: '#', big: true, variant: 'secondary' }, { align: 'center' })
			]
		})
	},
	{
		id: 'features',
		label: 'Three columns',
		description: 'tpl.features',
		icon: Columns3,
		build: (say) => ({
			name: say('Three columns'),
			style: { padding: 40 },
			blocks: [0, 1, 2].map((i) => b('card', i * 4, 0, 4, 5, { title: `${say('Title')} ${i + 1}`, text: say('tpl.features.text') }))
		})
	},
	{
		id: 'kpis',
		label: 'Row of numbers',
		description: 'tpl.kpis',
		icon: Gauge,
		build: (say) => ({
			name: say('Row of numbers'),
			blocks: [0, 1, 2, 3].map((i) => b('stat', i * 3, 0, 3, 3, { label: `${say('Number')} ${i + 1}`, op: 'count' }))
		})
	},
	{
		id: 'chart-table',
		label: 'Chart and table',
		description: 'tpl.chartTable',
		icon: ChartLine,
		build: (say) => ({
			name: say('Chart and table'),
			blocks: [b('chart', 0, 0, 7, 8, { title: say('Chart'), kind: 'area' }), b('list', 7, 0, 5, 8, { title: say('Latest') })]
		})
	},
	{
		id: 'media',
		label: 'Picture and text',
		description: 'tpl.media',
		icon: Image,
		build: (say) => ({
			name: say('Picture and text'),
			style: { padding: 48 },
			blocks: [
				b('image', 0, 0, 6, 8, { url: '', fit: 'cover' }, { radius: 12 }),
				b('heading', 6, 1, 6, 2, { text: say('Title') }),
				b('text', 6, 3, 6, 4, { text: say('tpl.media.text') })
			]
		})
	},
	{
		id: 'contact',
		label: 'Contact form',
		description: 'tpl.contact',
		icon: ClipboardList,
		build: (say) => ({
			name: say('Contact form'),
			style: { padding: 48, width: 'narrow' },
			blocks: [
				b('heading', 0, 0, 12, 2, { text: say('tpl.contact.title') }, { align: 'center' }),
				b('form', 0, 2, 12, 9, {
					table: 'contacts',
					submit: say('Send'),
					fields: [
						{ label: say('Name'), column: 'name', type: 'text', required: true },
						{ label: 'E-mail', column: 'email', type: 'email', required: true },
						{ label: say('Message'), column: 'message', type: 'long' }
					]
				})
			]
		})
	}
];

export const TEMPLATE_ICON = LayoutTemplate;

const rid = () => Math.random().toString(36).slice(2, 10);

/** A new section from a template, with fresh ids. */
export function fromTemplate(tpl: SectionTemplate, say: (key: string) => string): AppSection {
	const made = tpl.build(say);
	return { id: 's' + rid(), name: made.name, style: made.style ?? {}, blocks: made.blocks.map((x) => ({ ...x, id: rid() })) };
}
