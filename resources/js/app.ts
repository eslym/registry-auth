import '../css/app.css';
import { createInertiaApp } from '@inertiajs/svelte';
import { mount, type Component } from 'svelte';

void createInertiaApp({
    resolve: (name) => {
        const pages = import.meta.glob<{ default: Component }>('./pages/**/*.svelte', { eager: true });
        return pages[`./pages/${name}.svelte`];
    },
    setup({ el, App, props }) {
        mount(App, { target: el!, props });
    },
    progress: {
        color: '#F53003',
    },
});
