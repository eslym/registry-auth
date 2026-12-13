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

	function init(
		LIGHT: string,
		DARK: string,
		document: Document,
		theme_key: string,
		color_light: string,
		color_dark: string
	) {
		const user = localStorage.getItem(theme_key);
		const valid_user = user === DARK || user === LIGHT;
		const use_dark = valid_user
			? user === DARK
			: window.matchMedia('(prefers-color-scheme: dark)').matches;
		document.documentElement.classList[use_dark ? 'add' : 'remove']('dark');
		(document.currentScript!.previousElementSibling as HTMLMetaElement).setAttribute(
			'content',
			use_dark ? color_dark : color_light
		);
	}

	function build_init_script() {
		const script = init.toString();
		const arg_start = script.indexOf('(');
		const arg_end = script.indexOf(')', arg_start);
		const body_start = script.indexOf('{', arg_end);
		const body_end = script.lastIndexOf('}');
		const args = script.substring(arg_start, arg_end + 1);
		const body = script.substring(body_start, body_end + 1);
		return `${args}=>${body}`;
	}

	const init_script = `(${build_init_script()})('light', 'dark', document, '${user_theme_key}', '${theme_color_light}', '${theme_color_dark}');`;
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
