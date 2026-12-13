import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

export default defineConfig(({ command }) => ({
	plugins: [
		tailwindcss(),
		sveltekit({
			adapter: adapter({ pages: 'dist', assets: 'dist', fallback: '200.html' }),
			...(command === 'build' ? { csp: {
				mode: 'hash',
				directives: {
					'default-src': ['none'],
					'script-src': ['self'],
					'style-src': ['self', 'unsafe-inline'],
					'connect-src': ['self'],
					'img-src': ['self', 'data:'],
					'base-uri': ['none'],
					'form-action': ['self']
				}
			} } : {})
		})
	],
	server: {
		proxy: { '/api': { target: 'http://127.0.0.1:8088', ws: true } }
	}
}));
