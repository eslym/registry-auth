<script lang="ts">
	import type { IconSvgElement } from '../create-hugeicon-singleton.svelte';
	import { hugeicon } from '../create-hugeicon-singleton.svelte';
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
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	width={size}
	height={size}
	viewBox="0 0 24 24"
	fill="none"
	{...restProps}
>
	{@render hugeicon(icon, size, strokeWidth, absoluteStrokeWidth)}
</svg>
