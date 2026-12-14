declare module '@inertiajs/core' {
	export interface PageProps {
		appName: string;
		route: string;
	}
	export interface PageFlashData {
		toast?: {
			type?: 'success' | 'error' | 'info' | 'warning';
			title: string;
			description?: string;
		};
		alert?: {
			title: string;
			description: string;
			close?: string;
		};
		[key: string]: unknown;
	}
}

export {};
