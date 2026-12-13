import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import laravel from 'laravel-vite-plugin';
import { defineConfig } from 'vite';

export default defineConfig({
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
	server: {
		host: 'localhost',
		watch: { ignored: ['**/storage/**'] }
	}
});
