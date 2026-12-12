import type { Folder } from '#lib/types.js';

/** Folders from the root down to (and including) id. */
export function folderPath(folders: Folder[], id: string): Folder[] {
	const byId = new Map(folders.map((f) => [f.id, f]));
	const out: Folder[] = [];
	for (let f = byId.get(id); f && out.length < 64; f = byId.get(f.parentId)) out.unshift(f);
	return out;
}

/** Direct children of a folder ("" is the project root), sorted by name. */
export function childrenOf(folders: Folder[], parentId: string): Folder[] {
	return folders.filter((f) => f.parentId === parentId).sort((a, b) => a.name.localeCompare(b.name));
}

/** Indented list of every folder for pickers. */
export function flatTree(folders: Folder[], parentId = '', depth = 0): { folder: Folder; depth: number }[] {
	return childrenOf(folders, parentId).flatMap((f) => [{ folder: f, depth }, ...flatTree(folders, f.id, depth + 1)]);
}
