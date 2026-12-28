import type { Resource } from './kinds.js';

// What a form of containers and domains offers to pick from: the ready
// structures (templates) this server has, the workspace's containers and
// its apps.

export interface Ask {
	help: string;
	login: string[];
}
export interface Template {
	template: string;
	title: string;
	help: string;
	brand?: string;
	versions?: string[];
	with?: Record<string, Ask>;
	container: Record<string, unknown>;
}
export interface Choices {
	templates: Template[];
	containers: Resource[];
	apps: { name: string; slug: string }[];
	/** Whether a domain here may lead to capivaraflow's own pages. */
	panel: boolean;
}

/** The image of a template at another of its versions: postgres:17 → postgres:16. */
export function imageAt(t: Template, version: string): string {
	const image = String(t.container.image ?? '');
	const colon = image.lastIndexOf(':');
	const base = colon > image.lastIndexOf('/') ? image.slice(0, colon) : image;
	return `${base}:${version}`;
}

/** The containers that can be what a template asks for. */
export const answers = (ask: Ask, containers: Resource[]): string[] =>
	containers.filter((c) => ask.login.includes((c.login as { type?: string } | undefined)?.type ?? '')).map((c) => c.name);
