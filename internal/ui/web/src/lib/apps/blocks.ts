import {
	Heading,
	Text,
	Hash,
	Table2,
	ChartLine,
	List,
	ListTree,
	ClipboardList,
	MousePointerClick,
	Image,
	Clapperboard,
	Minus,
	Gauge,
	PanelTop,
	MoveVertical
} from '@lucide/svelte';
import type { ParamSpec } from '#lib/types.js';

// The blocks a page is built from. Settings are ParamSpecs, so the block
// panel draws them with the same fields as a workflow step. Labels are i18n
// keys. Sizes are in grid units: 12 columns, rows of 40 px.

export interface BlockKind {
	type: string;
	label: string;
	description: string;
	icon: any;
	/** Where it shows in the add menu. */
	group: 'basic' | 'data' | 'input';
	size: { w: number; h: number };
	props: Record<string, unknown>;
	settings: ParamSpec[];
}

const table: ParamSpec = { name: 'table', label: 'Table', type: 'table', required: true };
const sortBy: ParamSpec[] = [
	{ name: 'sort', label: 'Sort by column', type: 'column', placeholder: 'id' },
	{ name: 'desc', label: 'Newest or largest first', type: 'boolean', default: true }
];
const limit = (d: number): ParamSpec => ({
	name: 'limit',
	label: 'Rows to show',
	type: 'number',
	default: d
});
const where: ParamSpec = {
	name: 'where',
	label: 'Only rows where',
	type: 'collection',
	fields: [
		{ name: 'column', label: 'Column', type: 'column' },
		{
			name: 'op',
			label: 'Condition',
			type: 'options',
			default: 'eq',
			options: [
				{ value: 'eq', label: '=' },
				{ value: 'ne', label: '≠' },
				{ value: 'gt', label: '>' },
				{ value: 'gte', label: '≥' },
				{ value: 'lt', label: '<' },
				{ value: 'lte', label: '≤' },
				{ value: 'contains', label: 'contains' },
				{ value: 'notEmpty', label: 'is filled' }
			]
		},
		{ name: 'value', label: 'Value', type: 'string' }
	]
};
const thresholds: ParamSpec = {
	name: 'thresholds',
	label: 'Colour by value',
	type: 'collection',
	description: 'block.thresholds.help',
	fields: [
		{ name: 'from', label: 'From', type: 'number' },
		{
			name: 'color',
			label: 'Colour',
			type: 'options',
			default: 'good',
			options: [
				{ value: 'good', label: 'Good' },
				{ value: 'warn', label: 'Attention' },
				{ value: 'bad', label: 'Bad' },
				{ value: 'accent', label: 'Accent' }
			]
		}
	]
};
const ops = [
	{ value: 'count', label: 'Count rows' },
	{ value: 'sum', label: 'Sum' },
	{ value: 'avg', label: 'Average' },
	{ value: 'min', label: 'Smallest' },
	{ value: 'max', label: 'Largest' }
];

export const BLOCKS: BlockKind[] = [
	{
		type: 'heading',
		label: 'Heading',
		description: 'block.heading',
		icon: Heading,
		group: 'basic',
		size: { w: 12, h: 2 },
		props: { text: 'Title' },
		settings: [
			{ name: 'text', label: 'Text', type: 'string', required: true },
			{ name: 'subtitle', label: 'Subtitle', type: 'string' }
		]
	},
	{
		type: 'text',
		label: 'Text',
		description: 'block.text',
		icon: Text,
		group: 'basic',
		size: { w: 6, h: 3 },
		props: { text: '' },
		settings: [
			{
				name: 'text',
				label: 'Text',
				type: 'string',
				multiline: true,
				description: 'block.text.help'
			}
		]
	},
	{
		type: 'pages',
		label: 'Index of pages',
		description: 'block.pages',
		icon: ListTree,
		group: 'basic',
		size: { w: 12, h: 4 },
		props: {},
		settings: [
			{
				name: 'groups',
				label: 'Groups',
				type: 'collection',
				description: 'block.pages.groups',
				fields: [
					{ name: 'name', label: 'Group', type: 'string' },
					{ name: 'text', label: 'Text', type: 'string' }
				]
			}
		]
	},
	{
		type: 'stat',
		label: 'Number',
		description: 'block.stat',
		icon: Hash,
		group: 'data',
		size: { w: 3, h: 3 },
		props: { label: 'Total', op: 'count' },
		settings: [
			{ name: 'label', label: 'Label', type: 'string' },
			table,
			{
				name: 'op',
				label: 'Show',
				type: 'options',
				default: 'count',
				options: [{ value: 'latest', label: 'Latest value' }, ...ops]
			},
			{
				name: 'column',
				label: 'Column',
				type: 'column',
				showIf: { op: ['latest', 'sum', 'avg', 'min', 'max'] }
			},
			{ name: 'prefix', label: 'Before the number', type: 'string', placeholder: 'R$ ' },
			{ name: 'suffix', label: 'After the number', type: 'string', placeholder: ' %' },
			{ name: 'decimals', label: 'Decimal places', type: 'number', default: 2 },
			{ name: 'spark', label: 'Small line with the latest values', type: 'boolean', showIf: { op: ['latest', 'sum', 'avg', 'min', 'max'] } },
			thresholds,
			where
		]
	},
	{
		type: 'gauge',
		label: 'Gauge',
		description: 'block.gauge',
		icon: Gauge,
		group: 'data',
		size: { w: 4, h: 5 },
		props: { label: 'Progress', op: 'count', min: 0, max: 100 },
		settings: [
			{ name: 'label', label: 'Label', type: 'string' },
			table,
			{
				name: 'op',
				label: 'Show',
				type: 'options',
				default: 'count',
				options: [{ value: 'latest', label: 'Latest value' }, ...ops]
			},
			{
				name: 'column',
				label: 'Column',
				type: 'column',
				showIf: { op: ['latest', 'sum', 'avg', 'min', 'max'] }
			},
			{ name: 'min', label: 'Start of the scale', type: 'number', default: 0 },
			{ name: 'max', label: 'End of the scale', type: 'number', default: 100 },
			{ name: 'prefix', label: 'Before the number', type: 'string' },
			{ name: 'suffix', label: 'After the number', type: 'string', placeholder: ' %' },
			{ name: 'decimals', label: 'Decimal places', type: 'number', default: 0 },
			thresholds,
			where
		]
	},
	{
		type: 'chart',
		label: 'Chart',
		description: 'block.chart',
		icon: ChartLine,
		group: 'data',
		size: { w: 6, h: 7 },
		props: { kind: 'line' },
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			table,
			{
				name: 'kind',
				label: 'Chart',
				type: 'options',
				default: 'line',
				options: [
					{ value: 'line', label: 'Line' },
					{ value: 'area', label: 'Area' },
					{ value: 'bar', label: 'Bars' },
					{ value: 'pie', label: 'Pie' }
				]
			},
			{
				name: 'x',
				label: 'Horizontal axis (or slices)',
				type: 'column',
				required: true,
				placeholder: 'created_at'
			},
			{
				name: 'op',
				label: 'Combine rows',
				type: 'options',
				default: '',
				options: [{ value: '', label: 'Each row is a point' }, ...ops]
			},
			{
				name: 'by',
				label: 'Group the dates by',
				type: 'options',
				default: '',
				description: 'block.by.help',
				options: [
					{ value: '', label: 'Automatic' },
					{ value: 'day', label: 'Day' },
					{ value: 'week', label: 'Week' },
					{ value: 'month', label: 'Month' },
					{ value: 'year', label: 'Year' }
				],
				showIf: { op: ops.map((o) => o.value) }
			},
			{ name: 'y', label: 'Value column', type: 'column', placeholder: 'price' },
			{
				name: 'series',
				label: 'One colour per value of',
				type: 'column',
				placeholder: 'category',
				description: 'block.series.help',
				showIf: { kind: ['line', 'area', 'bar'] }
			},
			{ name: 'stacked', label: 'Stack the series', type: 'boolean', showIf: { kind: ['area', 'bar'] } },
			limit(100),
			where
		]
	},
	{
		type: 'table',
		label: 'Table',
		description: 'block.table',
		icon: Table2,
		group: 'data',
		size: { w: 12, h: 8 },
		props: {},
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			table,
			{
				name: 'columns',
				label: 'Columns',
				type: 'collection',
				description: 'block.columns.help',
				fields: [
					{ name: 'column', label: 'Column', type: 'column' },
					{ name: 'label', label: 'Title', type: 'string' }
				]
			},
			...sortBy,
			limit(50),
			where,
			{ name: 'edit', label: 'People can change the values', type: 'boolean', description: 'block.table.edit.help' },
			{ name: 'add', label: 'People can add rows', type: 'boolean' },
			{ name: 'remove', label: 'People can delete rows', type: 'boolean' }
		]
	},
	{
		type: 'list',
		label: 'List',
		description: 'block.list',
		icon: List,
		group: 'data',
		size: { w: 6, h: 8 },
		props: {},
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			table,
			{ name: 'titleColumn', label: 'Main text column', type: 'column', required: true },
			{ name: 'subtitle', label: 'Second line column', type: 'column' },
			{ name: 'meta', label: 'Side column', type: 'column' },
			...sortBy,
			limit(20),
			where
		]
	},
	{
		type: 'form',
		label: 'Form',
		description: 'block.form',
		icon: ClipboardList,
		group: 'input',
		size: { w: 6, h: 8 },
		props: {
			fields: [{ column: 'name', label: 'Name', type: 'text', required: true }],
			submit: 'Send'
		},
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			{
				name: 'fields',
				label: 'Fields',
				type: 'collection',
				fields: [
					{ name: 'label', label: 'Label', type: 'string' },
					{ name: 'column', label: 'Column', type: 'column' },
					{
						name: 'type',
						label: 'Kind',
						type: 'options',
						default: 'text',
						options: [
							{ value: 'text', label: 'Short text' },
							{ value: 'long', label: 'Long text' },
							{ value: 'email', label: 'Email' },
							{ value: 'number', label: 'Number' },
							{ value: 'date', label: 'Date' },
							{ value: 'boolean', label: 'Yes or no' },
							{ value: 'select', label: 'Choice' }
						]
					},
					{ name: 'options', label: 'Choices (one per line)', type: 'string', multiline: true, showIf: { type: ['select'] } },
					{ name: 'required', label: 'Required', type: 'boolean' }
				]
			},
			{ ...table, required: false, description: 'block.form.table' },
			{
				name: 'workflow',
				label: 'Workflow to run',
				type: 'workflow',
				description: 'block.form.workflow'
			},
			{ name: 'submit', label: 'Button text', type: 'string' },
			{ name: 'success', label: 'Message after sending', type: 'string' }
		]
	},
	{
		type: 'button',
		label: 'Button',
		description: 'block.button',
		icon: MousePointerClick,
		group: 'basic',
		size: { w: 3, h: 2 },
		props: { label: 'Run' },
		settings: [
			{ name: 'label', label: 'Text', type: 'string', required: true },
			{
				name: 'link',
				label: 'Opens the address',
				type: 'string',
				placeholder: 'https://… or /page',
				description: 'block.button.link.help'
			},
			{ name: 'workflow', label: 'Workflow to run', type: 'workflow' },
			{
				name: 'variant',
				label: 'Look',
				type: 'options',
				default: 'default',
				options: [
					{ value: 'default', label: 'Filled' },
					{ value: 'outline', label: 'Outlined' },
					{ value: 'secondary', label: 'Soft' },
					{ value: 'ghost', label: 'Text only' }
				]
			},
			{ name: 'big', label: 'Large', type: 'boolean' },
			{
				name: 'confirm',
				label: 'Ask before running',
				type: 'string',
				placeholder: 'Send the report now?'
			},
			{ name: 'success', label: 'Message after running', type: 'string' }
		]
	},
	{
		type: 'image',
		label: 'Image',
		description: 'block.image',
		icon: Image,
		group: 'basic',
		size: { w: 4, h: 5 },
		props: {},
		settings: [
			{
				name: 'url',
				label: 'Image address',
				type: 'image',
				required: true,
				placeholder: 'https://…'
			},
			{ name: 'alt', label: 'Description', type: 'string' },
			{
				name: 'fit',
				label: 'Fit',
				type: 'options',
				default: 'cover',
				options: [
					{ value: 'cover', label: 'Fill' },
					{ value: 'contain', label: 'Whole image' }
				]
			}
		]
	},
	{
		type: 'video',
		label: 'Video',
		description: 'block.video',
		icon: Clapperboard,
		group: 'basic',
		size: { w: 4, h: 10 },
		props: {},
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			{
				name: 'volume',
				label: 'Volume',
				type: 'string',
				required: true,
				description: 'block.video.volume'
			},
			{
				name: 'file',
				label: 'File',
				type: 'string',
				placeholder: 'out/video.mp4',
				description: 'block.video.file'
			},
			{ ...table, required: false, description: 'block.video.table' },
			{ name: 'column', label: 'Column with the file', type: 'column' },
			{ name: 'titleColumn', label: 'Caption column', type: 'column' },
			where,
			{ name: 'list', label: 'Videos to pick from', type: 'number', default: 0, description: 'block.video.list' },
			{ name: 'download', label: 'Download button', type: 'boolean' }
		]
	},
	{
		type: 'divider',
		label: 'Divider',
		description: 'block.divider',
		icon: Minus,
		group: 'basic',
		size: { w: 12, h: 1 },
		props: {},
		settings: []
	},
	{
		type: 'card',
		label: 'Card',
		description: 'block.card',
		icon: PanelTop,
		group: 'basic',
		size: { w: 4, h: 6 },
		props: { title: 'Title', text: '' },
		settings: [
			{ name: 'eyebrow', label: 'Small text above', type: 'string' },
			{ name: 'title', label: 'Title', type: 'string', required: true },
			{ name: 'text', label: 'Text', type: 'string', multiline: true, description: 'block.text.help' },
			{ name: 'image', label: 'Picture address', type: 'image', placeholder: 'https://…' },
			{ name: 'link', label: 'Opens the address', type: 'string', placeholder: 'https://… or /page' },
			{ name: 'linkLabel', label: 'Link text', type: 'string' }
		]
	},
	{
		type: 'spacer',
		label: 'Space',
		description: 'block.spacer',
		icon: MoveVertical,
		group: 'basic',
		size: { w: 12, h: 1 },
		props: {},
		settings: []
	}
];

export const BLOCK_GROUPS: { id: BlockKind['group']; label: string }[] = [
	{ id: 'basic', label: 'Content' },
	{ id: 'data', label: 'Data' },
	{ id: 'input', label: 'Input' }
];

export const blockKind = (type: string) => BLOCKS.find((b) => b.type === type);

/** The columns a table block shows as the list its settings edit: they may be
 *  written "item, amount", or as names and {column, label}. */
export function columnList(columns: unknown): { column: string; label?: string }[] {
	const list = typeof columns === 'string' ? columns.split(',') : Array.isArray(columns) ? columns : [];
	return list
		.map((c) => (typeof c === 'string' ? { column: c.trim() } : (c as { column: string; label?: string })))
		.filter((c) => c && typeof c === 'object' && (typeof columns !== 'string' || c.column));
}
