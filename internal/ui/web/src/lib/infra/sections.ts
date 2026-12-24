import type { Component } from 'svelte';
import {
	Activity,
	Box,
	CalendarClock,
	FileSliders,
	Globe,
	Hammer,
	HardDrive,
	KeyRound,
	ListChecks,
	Network,
	Package,
	Shapes,
	ShieldCheck,
	Waypoints
} from '@lucide/svelte';

// The Infrastructure page's menu: what is used every day first, then what
// few people need, each with its icon. "containers" is no kind: it is what
// runs now, whatever made it (capi infra running). A kind the server adds later lands in
// "other" until it gets a place here.
export type Section = { key: string; label: string; items: string[] };

export const sections: Section[] = [
	{ key: 'day', label: 'infra.group.day', items: ['container', 'domain', 'job', 'volume', 'secret'] },
	{ key: 'reach', label: 'infra.group.reach', items: ['firewall', 'addresses', 'network', 'service'] },
	{ key: 'images', label: 'infra.group.images', items: ['image', 'build', 'config'] },
	{ key: 'server', label: 'infra.group.server', items: ['containers'] }
];

export const kindIcons: Record<string, Component> = {
	container: Box,
	job: CalendarClock,
	containers: Activity,
	service: Waypoints,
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
