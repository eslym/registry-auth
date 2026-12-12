import '../css/app.css';
import { createInertiaApp } from '@inertiajs/svelte';
import { mount, hydrate, type Component } from 'svelte';
import { render } from 'svelte/server';

void createInertiaApp({
    resolve: (name) => {
        const pages = import.meta.glob<{ default: Component }>('./pages/**/*.svelte', { eager: true });
        return pages[`./pages/${name}.svelte`];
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
        color: '#F53003',
    },
});
