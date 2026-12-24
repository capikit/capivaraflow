/** The panel behaves like an app on a phone: two fingers do not enlarge it.
 *  A published app's page is content someone may need larger, so it lets
 *  them while it is open. */
let allowed = false;

export const zoomAllowed = () => allowed;

/** Lets the open page be enlarged; the returned function takes it back. */
export function allowZoom(): () => void {
	const meta = document.querySelector<HTMLMetaElement>('meta[name="viewport"]');
	const before = meta?.content ?? '';
	if (meta) meta.content = before.replace(/,\s*maximum-scale=[\d.]+/, '');
	allowed = true;
	return () => {
		if (meta) meta.content = before;
		allowed = false;
	};
}
