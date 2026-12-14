<script lang="ts">
	import type { IconSvgElement } from '../create-hugeicon-singleton';
	import { calculateStrokeWidthProps, camelToKebab } from '../create-hugeicon-singleton';
	import type { SVGAttributes } from 'svelte/elements';

	interface Props extends SVGAttributes<SVGSVGElement> {
		icon: IconSvgElement;
		size?: string | number;
		strokeWidth?: number;
		absoluteStrokeWidth?: boolean;
		color?: string;
		showAlt?: boolean;
		class?: string;
		/**
		 * @deprecated Use `class` prop instead. This prop will be removed in a future version.
		 */
		className?: string;
	}

	let { icon, size = 24, strokeWidth, absoluteStrokeWidth = false, ...restProps }: Props = $props();

	let attrOverrides = $derived(calculateStrokeWidthProps(strokeWidth, absoluteStrokeWidth, size));

	let html = $derived(
		icon
			.map(
				([tag, { key, ...attrs }]) =>
					`<${tag} ${Object.entries({ ...attrs, ...attrOverrides })
						.map(([k, v]) => `${camelToKebab(k)}="${v}"`)
						.join(' ')}/>`
			)
			.join('')
	);
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	width={size}
	height={size}
	viewBox="0 0 24 24"
	fill="none"
	{...restProps}
>
	{@html html}
</svg>
