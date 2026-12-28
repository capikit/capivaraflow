import { wsPath } from '#lib/session.svelte.js';

/** A picture of the workspace's library. */
export type Media = { id: string; name: string; type: string; size: number; url: string; createdAt: string };

/** Sends a picture to the library. */
export async function uploadPicture(file: File): Promise<Media> {
	const body = new FormData();
	body.append('file', file);
	const res = await fetch('/api/v1' + wsPath('/media'), {
		method: 'POST',
		credentials: 'same-origin',
		headers: { 'X-Requested-With': 'capivaraflow' },
		body
	});
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new Error(data?.error?.message ?? res.statusText);
	return data as Media;
}

const SIDE = 512;

/** Phones only take a square PNG or WebP as the icon of an app. For a picture
 *  of the library that is not one, this makes it, whole and centred on white,
 *  puts it in the library too and returns its address; '' when there is
 *  nothing to do (a picture of another site cannot be read from here). */
export async function squareIcon(address: string): Promise<string> {
	if (!address.startsWith('/')) return '';
	const picture = await (await fetch(address)).blob();
	const img = await createImageBitmap(picture);
	const square = img.width === img.height;
	if (square && img.width >= 192 && ['image/png', 'image/webp'].includes(picture.type)) return '';
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = SIDE;
	const draw = canvas.getContext('2d')!;
	if (!square) {
		draw.fillStyle = '#ffffff';
		draw.fillRect(0, 0, SIDE, SIDE);
	}
	const by = SIDE / Math.max(img.width, img.height);
	draw.imageSmoothingQuality = 'high';
	draw.drawImage(img, (SIDE - img.width * by) / 2, (SIDE - img.height * by) / 2, img.width * by, img.height * by);
	const png = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/png'));
	return png ? (await uploadPicture(new File([png], 'icon.png', { type: 'image/png' }))).url : '';
}
