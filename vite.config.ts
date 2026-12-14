import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import laravel from 'laravel-vite-plugin';
import { defineConfig } from 'vite';
import { fileURLToPath, URL } from 'node:url';

export default defineConfig(({ isSsrBuild }) => ({
	plugins: [
		laravel({
			input: ['resources/css/app.css', 'resources/js/app.ts'],
			refresh: false,
			detectTls: false
		}),
		inertia(),
		svelte(),
		tailwindcss()
	],
	resolve: {
		alias: {
			$images: fileURLToPath(new URL('./resources/images', import.meta.url)),
			$lib: fileURLToPath(new URL('./resources/js', import.meta.url)),
			'@hugeicons/svelte': fileURLToPath(new URL('./resources/js/hugeicons', import.meta.url)),
			'@inertiajs/core/server': fileURLToPath(new URL('./resources/js/ssr', import.meta.url)),
			'mode-watcher': fileURLToPath(new URL('./resources/js/mode-watcher', import.meta.url))
		}
	},
	server: {
		host: 'localhost',
		watch: { ignored: ['**/storage/**'] }
	},
	ssr: {
		noExternal: true
	},
	build: {
		minify: true,
		rolldownOptions: {
			output: {
				codeSplitting: !isSsrBuild
			}
		}
	}
}));
