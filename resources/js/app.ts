import '../css/app.css';
import GlobalLayout from './layouts/GlobalLayout.svelte';
import { createInertiaApp } from '@inertiajs/svelte';
import { mount, hydrate, type Component } from 'svelte';
import { render } from 'svelte/server';

type PageModule = { default: Component; layout?: Component | Component[] };

const pages = import.meta.glob<PageModule>('./pages/**/*.svelte');

const cached = new Map<string, Promise<PageModule>>();

export default createInertiaApp({
	resolve: (name) => {
		const path = `./pages/${name}.svelte`;
		if (cached.has(path)) {
			return cached.get(path)!;
		}
		const module = pages[`./pages/${name}.svelte`];
		if (!module) {
			throw new Error(`Page module not found: ${path}`);
		}
		const resolved = (typeof module === 'function' ? module() : Promise.resolve(module)).then(
			({ default: page, layout }) =>
				<PageModule>{
					default: page,
					layout: layout
						? Array.isArray(layout)
							? [GlobalLayout, ...layout]
							: [GlobalLayout, layout]
						: [GlobalLayout]
				}
		);
		cached.set(path, resolved);
		return resolved;
	},
	setup({ el, App, props }) {
		if (import.meta.env.SSR) {
			return render(App, { props });
		} else if (el!.attributes.getNamedItem('data-server-rendered')) {
			hydrate(App, { target: el!, props });
		} else {
			mount(App, { target: el!, props });
		}
	},
	progress: {
		color: '#F53003'
	}
});
