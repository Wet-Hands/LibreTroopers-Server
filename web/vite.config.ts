import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

// The server that `vite dev` forwards API calls to (run `make run`).
const server = process.env.LIBRETROOPERS_DEV_SERVER ?? 'http://localhost:8080';

export default defineConfig({
	plugins: [
		sveltekit({
			// A single-page app: the Go server serves build/ from inside its
			// binary and answers any unknown path with index.html, so the
			// client-side router handles /admin and friends. Nothing is
			// prerendered, so the fallback can't clash with a prerendered page.
			adapter: adapter({ fallback: 'index.html' })
		})
	],
	server: {
		proxy: {
			'/api': { target: server, ws: true },
			'/.well-known': server,
			'/ruleset': server,
			'/site': server,
			'/healthz': server,
			'/mcp': server,
			'/oauth/token': server,
			'/oauth/register': server
		}
	}
});
