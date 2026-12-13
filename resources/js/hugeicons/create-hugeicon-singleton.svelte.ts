import { createRawSnippet } from 'svelte';

export type IconSvgElement = readonly (readonly [
	string,
	{ readonly [key: string]: string | number }
])[];

export interface HugeiconsProps extends Record<string, any> {
	size?: string | number;
	strokeWidth?: number;
	absoluteStrokeWidth?: boolean;
	color?: string;
	class?: string;
	altIcon?: IconSvgElement;
	showAlt?: boolean;
}

const camelToKebab = (str: string) => {
	return str.replace(/([a-z0-9])([A-Z])/g, '$1-$2').toLowerCase();
};

function calculateStrokeWidthProps(
	strokeWidth: number | undefined,
	absoluteStrokeWidth: boolean | undefined,
	size: string | number | undefined
) {
	const width =
		strokeWidth !== undefined
			? absoluteStrokeWidth
				? strokeWidth * (24 / Number(size ?? 24))
				: strokeWidth
			: undefined;
	return width ? { strokeWidth: width, stroke: 'currentColor' } : {};
}

export const hugeicon = createRawSnippet(
	(
		svgElements: () => IconSvgElement,
		size: () => string | number | undefined,
		strokeWidth: () => number | undefined,
		absoluteStrokeWidth: () => boolean | undefined
	) => {
		function renderContent() {
			const mergeAttr = calculateStrokeWidthProps(strokeWidth(), absoluteStrokeWidth(), size());
			const elements = svgElements().map(
				([tag, attrs]) =>
					`<${tag} ${Object.entries({
						...attrs,
						...mergeAttr
					})
						.map(([key, value]) => `${camelToKebab(key)}="${value}"`)
						.join(' ')}></${tag}>`
			);
			return elements.join('');
		}
		return {
			render: () => `<g>${renderContent()}</g>`,
			setup(element) {
				$effect(() => {
					element.innerHTML = renderContent();
				});
			}
		};
	}
);
