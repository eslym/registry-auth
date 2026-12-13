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

export const camelToKebab = (str: string) => {
	return str.replace(/([a-z0-9])([A-Z])/g, '$1-$2').toLowerCase();
};

export function calculateStrokeWidthProps(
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
	return width ? { 'stroke-width': width, stroke: 'currentColor' } : {};
}
