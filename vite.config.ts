import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import laravel from 'laravel-vite-plugin';
import { defineConfig } from 'vite';

export default defineConfig(({ isSsrBuild }) => ({
	plugins: [
		laravel({
			input: ['resources/css/app.css', 'resources/js/app.ts'],
			refresh: false,
			detectTls: false
		}),
		inertia({
			frameworks: {
				package: '@inertiajs/svelte',
				extensions: ['.svelte']
			}
		}),
		svelte(),
		tailwindcss()
	],
	server: {
		host: 'localhost',
		watch: { ignored: ['**/storage/**'] }
	},
	ssr: {
		noExternal: true
	},
	build: {
		rolldownOptions: {
			output: {
				codeSplitting: !isSsrBuild
			}
		}
	}
}));
