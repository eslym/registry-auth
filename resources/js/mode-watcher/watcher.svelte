<script lang="ts" module>
	import { PersistedState } from 'runed';
	import { untrack } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';

	const user_theme_key = 'theme';
	const theme_color_light = '#ffffff';
	const theme_color_dark = '#161b1d';

	const light_dark = new Set(['light', 'dark']);

	let system: 'light' | 'dark' | undefined = $state(undefined);
	let user = new PersistedState<'light' | 'dark' | 'auto'>(user_theme_key, 'auto', {
		serializer: {
			serialize: (value) => (light_dark.has(value!) ? value! : 'auto'),
			deserialize: (value) => (light_dark.has(value) ? (value as 'light' | 'dark') : 'auto')
		}
	});
	let current = $derived(user.current === 'auto' ? (system ?? 'light') : user.current);

	export const mode = {
		get current() {
			return current;
		},
		get system() {
			return system;
		},
		get user() {
			return user.current;
		},
		set user(value) {
			user.current = value;
		}
	};

	if (!import.meta.env.SSR) {
		const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');

		const updateSystemTheme = () => {
			system = mediaQuery.matches ? 'dark' : 'light';
		};

		mediaQuery.addEventListener('change', updateSystemTheme);
		updateSystemTheme();
	}

	const init_script = `(()=>{let C=document,u;try{u=localStorage.getItem('${user_theme_key}')}catch{}let c=u==='dark'||(u!=='light'&&matchMedia('(prefers-color-scheme: dark)').matches);C.documentElement.classList.toggle('dark',c);C.currentScript.previousElementSibling?.setAttribute('content',c?'${theme_color_dark}':'${theme_color_light}');})();`;
	const script_html = import.meta.env.SSR ? `<script>${init_script}\x3C/script>` : '';
</script>

<script lang="ts">
	const system_theme = new MediaQuery('(prefers-color-scheme: dark)');

	$effect.pre(() => {
		system = system_theme.current ? 'dark' : 'light';
	});

	$effect(() => {
		[system, user.current];
		untrack(() => {
			document.documentElement.classList[current === 'dark' ? 'add' : 'remove']('dark');
		});
	});
</script>

<svelte:head>
	<meta name="theme-color" content={current === 'dark' ? theme_color_dark : theme_color_light} />
	{#if import.meta.env.SSR}
		{@html script_html}
	{/if}
</svelte:head>
