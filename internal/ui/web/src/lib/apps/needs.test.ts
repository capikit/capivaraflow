// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { needs } from './needs';

const of = (type: string, props: Record<string, unknown> = {}, ready?: boolean) => needs({ type, props, ready });
const table = 'Choose a table in the block settings';
const column = 'Choose the column in the block settings';
const across = 'Choose the column of the horizontal axis in the block settings';
const value = 'Choose the value column in the block settings';
const title = 'Choose the main text column in the block settings';
const film = 'Choose the volume and the video file';

describe('what a block still needs', () => {
	test('blocks of words need nothing', () => {
		for (const type of ['heading', 'text', 'button', 'form', 'divider']) expect(of(type)).toBe('');
	});
	test('a data block needs its table first', () => {
		for (const type of ['stat', 'gauge', 'chart', 'table', 'list']) expect(of(type)).toBe(table);
	});
	test('a table is enough for a table and for counting', () => {
		expect(of('table', { table: 'orders' })).toBe('');
		expect(of('stat', { table: 'orders', op: 'count' })).toBe('');
		expect(of('gauge', { table: 'orders' })).toBe('');
	});
	test('any other number needs its column', () => {
		for (const op of ['sum', 'avg', 'min', 'max', 'latest']) {
			expect(of('stat', { table: 'orders', op })).toBe(column);
			expect(of('stat', { table: 'orders', op, column: 'amount' })).toBe('');
		}
	});
	test('a chart needs its axes', () => {
		expect(of('chart', { table: 'orders' })).toBe(across);
		expect(of('chart', { table: 'orders', x: 'day' })).toBe(value);
		expect(of('chart', { table: 'orders', x: 'day', op: 'sum' })).toBe(value);
		expect(of('chart', { table: 'orders', x: 'day', y: 'amount' })).toBe('');
		expect(of('chart', { table: 'orders', x: 'day', op: 'count' })).toBe('');
		expect(of('chart', { table: 'orders', x: 'day', series: 'shop' })).toBe('');
		expect(of('chart', { table: 'orders', x: 'day', series: 'shop', op: 'avg' })).toBe(value);
		expect(of('chart', { table: 'orders', x: 'day', series: 'shop', kind: 'pie' })).toBe(value);
		expect(of('chart', { table: 'orders', x: 'day', by: 'month', kind: 'pie' })).toBe('');
		expect(of('chart', { table: 'orders', x: 'day', by: 'month', op: 'avg' })).toBe(value);
	});
	test('a list needs one of its columns', () => {
		expect(of('list', { table: 'orders' })).toBe(title);
		expect(of('list', { table: 'orders', titleColumn: 'item' })).toBe('');
		expect(of('list', { table: 'orders', meta: 'amount' })).toBe('');
	});
	test('a video needs its volume and what to play', () => {
		expect(of('video', { volume: 'films' })).toBe(film);
		expect(of('video', { volume: 'films', file: 'a.mp4' })).toBe('');
		expect(of('video', { volume: 'films', table: 'films' })).toBe(column);
		expect(of('video', { volume: 'films', table: 'films', column: 'file' })).toBe('');
	});
	test('a picture needs its address', () => {
		expect(of('image')).toBe('Set the image address');
		expect(of('image', { url: '/a.png' })).toBe('');
	});
	test('who only opens the app is not told what to choose', () => {
		expect(of('table', {}, true)).toBe('');
		expect(of('table', {}, false)).toBe('block.unfinished');
		expect(of('image', {}, false)).toBe('block.unfinished');
	});
});
