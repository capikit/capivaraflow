import type { ParamSpec } from '#lib/types.js';

/** Splits the settings a step shows now into the ones everyone sees and the
 *  ones kept under "Advanced", and counts the advanced ones someone changed,
 *  so a closed section never hides a choice in silence. */
export function splitAdvanced(shown: ParamSpec[], values: Record<string, unknown>) {
	const main = shown.filter((p) => !p.advanced);
	const advanced = shown.filter((p) => p.advanced);
	return { main, advanced, changed: advanced.filter((p) => isChanged(p, values[p.name])).length };
}

function isChanged(p: ParamSpec, v: unknown): boolean {
	if (v === undefined || v === null || v === '') return false;
	if (Array.isArray(v) && !v.length) return false;
	if (v === false && p.default === undefined) return false;
	return JSON.stringify(v) !== JSON.stringify(p.default);
}
