import {
	Heading,
	Text,
	Hash,
	Table2,
	ChartLine,
	List,
	ClipboardList,
	MousePointerClick,
	Image,
	Clapperboard,
	Minus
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
	size: { w: number; h: number };
	props: Record<string, unknown>;
	settings: ParamSpec[];
}

const table: ParamSpec = { name: 'table', label: 'Table', type: 'table', required: true };
const sortBy: ParamSpec[] = [
	{ name: 'sort', label: 'Sort by column', type: 'string', placeholder: 'id' },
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
		{ name: 'column', label: 'Column', type: 'string' },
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
		type: 'stat',
		label: 'Number',
		description: 'block.stat',
		icon: Hash,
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
				type: 'string',
				showIf: { op: ['latest', 'sum', 'avg', 'min', 'max'] }
			},
			{ name: 'prefix', label: 'Before the number', type: 'string', placeholder: 'R$ ' },
			{ name: 'suffix', label: 'After the number', type: 'string', placeholder: ' %' },
			{ name: 'decimals', label: 'Decimal places', type: 'number', default: 2 },
			where
		]
	},
	{
		type: 'chart',
		label: 'Chart',
		description: 'block.chart',
		icon: ChartLine,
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
				type: 'string',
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
			{ name: 'y', label: 'Value column', type: 'string', placeholder: 'price' },
			limit(100),
			where
		]
	},
	{
		type: 'table',
		label: 'Table',
		description: 'block.table',
		icon: Table2,
		size: { w: 12, h: 8 },
		props: {},
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			table,
			{
				name: 'columns',
				label: 'Columns',
				type: 'string',
				placeholder: 'name, price',
				description: 'block.columns.help'
			},
			...sortBy,
			limit(50),
			where
		]
	},
	{
		type: 'list',
		label: 'List',
		description: 'block.list',
		icon: List,
		size: { w: 6, h: 8 },
		props: {},
		settings: [
			{ name: 'title', label: 'Title', type: 'string' },
			table,
			{ name: 'titleColumn', label: 'Main text column', type: 'string', required: true },
			{ name: 'subtitle', label: 'Second line column', type: 'string' },
			{ name: 'meta', label: 'Side column', type: 'string' },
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
					{ name: 'column', label: 'Column', type: 'string' },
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
							{ value: 'boolean', label: 'Yes or no' }
						]
					},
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
		size: { w: 3, h: 2 },
		props: { label: 'Run' },
		settings: [
			{ name: 'label', label: 'Text', type: 'string', required: true },
			{ name: 'workflow', label: 'Workflow to run', type: 'workflow', required: true },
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
		size: { w: 4, h: 5 },
		props: {},
		settings: [
			{
				name: 'url',
				label: 'Image address',
				type: 'string',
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
			{ name: 'column', label: 'Column with the file', type: 'string' },
			{ name: 'titleColumn', label: 'Caption column', type: 'string' },
			where
		]
	},
	{
		type: 'divider',
		label: 'Divider',
		description: 'block.divider',
		icon: Minus,
		size: { w: 12, h: 1 },
		props: {},
		settings: []
	}
];

export const blockKind = (type: string) => BLOCKS.find((b) => b.type === type);
