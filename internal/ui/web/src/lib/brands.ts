/**
 * Brand logos of the products capivaraflow's own steps talk to, from
 * simple-icons (CC0); a module brings its own logo (NodeType.logo). A step type names its logo by slug (NodeType.brand, or brandBy for
 * one picked by a setting); a slug missing here falls back to the type's
 * Lucide icon. Icons are imported one by one so the bundle carries only
 * these. A Go test (internal/nodes/brand_test.go) checks that every brand a
 * built-in step declares has an entry here.
 */
import {
	siDocker,
	siGit,
	siGitea,
	siGithub,
	siGitlab,
	siMariadb,
	siMongodb,
	siMysql,
	siPostgresql,
	siRedis,
	siWordpress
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

// One entry per line, keyed by slug (the Go test reads these lines).
const brands: Record<string, Brand> = {
	docker: siDocker,
	git: siGit,
	gitea: siGitea,
	github: siGithub,
	gitlab: siGitlab,
	mariadb: siMariadb,
	mongodb: siMongodb,
	mysql: siMysql,
	postgresql: siPostgresql,
	redis: siRedis,
	wordpress: siWordpress,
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
