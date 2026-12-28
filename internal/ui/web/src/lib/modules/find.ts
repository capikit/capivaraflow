import { score } from '../components/match.js';

/** How well a module answers a search, from 1 to 0 (not at all): by its
 *  name, by the one its steps go by in the editor (its product), then by its
 *  description. */
export function fit(m: { name: string; product?: string }, description: string, typed: string): number {
	const product = m.product ?? '';
	return (
		Math.max(score(m.name, typed, [product, description]), product ? score(product, typed) : 0) ||
		(description.toLowerCase().includes(typed.trim().toLowerCase()) ? 0.1 : 0)
	);
}
