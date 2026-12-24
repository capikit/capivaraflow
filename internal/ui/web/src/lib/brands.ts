/**
 * Brand logos of the products capivaraflow's own steps talk to, from
 * simple-icons (CC0); a module brings its own logo (NodeType.logo). A step type names its logo by slug (NodeType.brand, or brandBy for
 * one picked by a setting); a slug missing here falls back to the type's
 * Lucide icon. Icons are imported one by one so the bundle carries only
 * these. A Go test (internal/nodes/brand_test.go) checks that every brand a
 * built-in step declares has an entry here.
 */
import {
	siAnsible,
	siDiscord,
	siDocker,
	siGit,
	siGitea,
	siGithub,
	siGitlab,
	siJenkins,
	siMongodb,
	siMysql,
	siPostgresql,
	siRedis,
	siTelegram
} from 'simple-icons';
import type { NodeType } from './types';

/** A logo: its name, its path and the size of the square it is drawn on (24 unless box says). */
export interface Brand {
	title: string;
	path: string;
	/** how the path fills its holes ('evenodd' for logos drawn that way) */
	rule?: 'evenodd' | 'nonzero';
	box?: number;
	/** the product's own colour, without the # */
	hex?: string;
}

// simple-icons does not carry Slack's; it comes from Ionicons
// (https://github.com/ionic-team/ionicons, MIT License, (c) Ionic).
const siSlack: Brand = {
	title: 'Slack',
	hex: '4A154B',
	box: 512,
	path: 'M126.12 315.1A47.06 47.06 0 1 1 79.06 268h47.06ZM149.84 315.1a47.06 47.06 0 0 1 94.12 0v117.84a47.06 47.06 0 1 1-94.12 0ZM196.9 126.12A47.06 47.06 0 1 1 244 79.06v47.06ZM196.9 149.84a47.06 47.06 0 0 1 0 94.12H79.06a47.06 47.06 0 0 1 0-94.12ZM385.88 196.9a47.06 47.06 0 1 1 47.06 47.1h-47.06ZM362.16 196.9a47.06 47.06 0 0 1-94.12 0V79.06a47.06 47.06 0 1 1 94.12 0ZM315.1 385.88a47.06 47.06 0 1 1-47.1 47.06v-47.06ZM315.1 362.16a47.06 47.06 0 0 1 0-94.12h117.84a47.06 47.06 0 1 1 0 94.12Z'
};

// One entry per line, keyed by slug (the Go test reads these lines).
const brands: Record<string, Brand> = {
	ansible: siAnsible,
	discord: siDiscord,
	docker: siDocker,
	git: siGit,
	gitea: siGitea,
	github: siGithub,
	gitlab: siGitlab,
	jenkins: siJenkins,
	mongodb: siMongodb,
	mysql: siMysql,
	postgresql: siPostgresql,
	redis: siRedis,
	slack: siSlack,
	telegram: siTelegram,
};

/** The slug of a step's logo: the one its setting picks (brandBy), else the type's. */
export function brandSlug(
	t: NodeType | undefined,
	n?: { params?: Record<string, unknown> }
): string | undefined {
	if (!t) return undefined;
	if (t.brandBy) {
		const p = t.brandBy.param;
		const v = n?.params?.[p] ?? t.params?.find((s) => s.name === p)?.default;
		const picked = typeof v === 'string' ? t.brandBy.values[v] : undefined;
		if (picked) return picked;
	}
	return t.brand || undefined;
}

/** The logo to draw for a step, or undefined to use its icon. */
export function brandFor(
	t: NodeType | undefined,
	n?: { params?: Record<string, unknown> }
): Brand | undefined {
	const slug = brandSlug(t, n);
	return slug ? brands[slug] : undefined;
}
