import tailwindcss from '@tailwindcss/vite';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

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
			version: { pollInterval: 60_000 }
		})
	],
	server: {
		proxy: {
			'/api': { target: 'http://127.0.0.1:7731', changeOrigin: false },
			'/webhook': 'http://127.0.0.1:7731',
			'/webhook-test': 'http://127.0.0.1:7731'
		}
	}
});
