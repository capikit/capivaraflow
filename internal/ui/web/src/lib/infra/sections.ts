import type { Component } from 'svelte';
import {
	Box,
	CalendarClock,
	Container,
	FileSliders,
	Globe,
	Hammer,
	HardDrive,
	KeyRound,
	Layers,
	ListChecks,
	Network,
	Package,
	Route,
	Shapes,
	ShieldCheck,
	Waypoints
} from '@lucide/svelte';

// The Infrastructure page's menu: every kind of the catalog, grouped by
// what it is for, each with its icon. A kind the server adds later lands in
// "other" until it gets a place here.
export type Section = { key: string; label: string; items: string[] };

export const sections: Section[] = [
	{ key: 'run', label: 'infra.group.run', items: ['deployment', 'pod', 'job', 'containers'] },
	{ key: 'reach', label: 'infra.group.reach', items: ['service', 'route', 'domain', 'firewall', 'addresses', 'network'] },
	{ key: 'data', label: 'infra.group.data', items: ['volume', 'secret', 'config'] },
	{ key: 'images', label: 'infra.group.images', items: ['image', 'build'] }
];

export const kindIcons: Record<string, Component> = {
	deployment: Layers,
	pod: Box,
	job: CalendarClock,
	containers: Container,
	service: Waypoints,
	route: Route,
	domain: Globe,
	firewall: ShieldCheck,
	addresses: ListChecks,
	network: Network,
	volume: HardDrive,
	secret: KeyRound,
	config: FileSliders,
	image: Package,
	build: Hammer
};

export const iconOf = (name: string): Component => kindIcons[name] ?? Shapes;

// The groups with the kinds this server has (containers is always there),
// in the menu's order; kinds no group names come last.
export function grouped(kinds: string[]): Section[] {
	const have = new Set([...kinds, 'containers']);
	const placed = new Set(sections.flatMap((s) => s.items));
	const out = sections
		.map((s) => ({ ...s, items: s.items.filter((k) => have.has(k)) }))
		.filter((s) => s.items.length > 0);
	const rest = kinds.filter((k) => !placed.has(k));
	if (rest.length) out.push({ key: 'other', label: 'infra.group.other', items: rest });
	return out;
}

// The page's first view (at /infra): a summary of every kind.
export const OVERVIEW = 'overview';
