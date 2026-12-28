import { parse } from 'yaml';

/**
 * The kind of resource a step declares (infra.container: container), or empty:
 * infra.action and infra.apply act on resources without declaring any.
 */
export function declaredKind(type: string | undefined): string {
	if (!type?.startsWith('infra.') || type === 'infra.action' || type === 'infra.apply') return '';
	return type.slice('infra.'.length);
}

const plain = (target: unknown) => String(target).replace(/^(container|service)\//, '');

/**
 * What an infrastructure step declares, in up to two short lines for its card:
 * the resource's name, then what matters most about it. Empty while the YAML
 * does not say yet (or cannot be read).
 */
export function declared(yaml: unknown): string[] {
	let r: any;
	try {
		r = parse(String(yaml ?? ''));
	} catch {
		return [];
	}
	if (!r || typeof r !== 'object' || !r.name) return [];
	let about = '';
	if (r.to && typeof r.to === 'object' && !Array.isArray(r.to))
		about = Object.entries(r.to).map(([path, to]) => (typeof to === 'string' ? `${path} → ${plain(to)}` : path)).join(', ');
	else if (typeof r.to === 'string') about = `→ ${plain(r.to)}`;
	else if (r.schedule) about = String(r.schedule);
	else if (r.image || r.template) about = String(r.image || r.template) + (Number(r.copies) > 1 ? ` × ${r.copies}` : '');
	return [String(r.name), about].filter(Boolean);
}
