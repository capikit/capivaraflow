import tailwindcss from '@tailwindcss/vite';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';
import { execFileSync } from 'node:child_process';

// The API server the dev server forwards to (CAPIVARAFLOW_API to point at another one).
const api = process.env.CAPIVARAFLOW_API ?? 'http://127.0.0.1:7731';

// The build's name: the git id of this folder's files, so the same source gives
// the same build on any machine (releases are built twice and compared before
// they are signed). Changed files, or no git: the time, as SvelteKit does.
function buildName() {
	const git = (...args: string[]) =>
		execFileSync('git', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
	try {
		if (git('status', '--porcelain', '--', '.') === '') return git('rev-parse', 'HEAD:./');
	} catch {
		// not a git checkout
	}
	return Date.now().toString();
}

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			adapter: adapter({ fallback: 'index.html' }),
			// Notice a new build while a page is open; the next link click then
			// loads the page fully instead of asking for chunks that no longer exist.
			version: { name: buildName(), pollInterval: 60_000 }
		})
	],
	server: {
		proxy: {
			'/api': { target: api, changeOrigin: false },
			'/webhook': api,
			'/webhook-test': api
		}
	}
});
