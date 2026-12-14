import type { ImageBuild } from '#lib/types.js';

/** buildState is how an image build is shown: a tone and an i18n key. */
export function buildState(b: ImageBuild): { tone: 'ok' | 'busy' | 'bad' | 'off'; label: string } {
	switch (b.status) {
		case 'building':
			return { tone: 'busy', label: 'Building' };
		case 'ready':
			return { tone: 'ok', label: 'Ready' };
		case 'failed':
			return { tone: 'bad', label: 'Build failed' };
	}
	return { tone: 'off', label: 'Not built yet' };
}
