/// <reference types="bun-types" />

import type { InertiaAppResponse, Page } from '@inertiajs/core';
import { parsePage } from '@inertiajs/core/json';
import cluster from 'node:cluster';
import { availableParallelism } from 'node:os';

type AppCallback = (page: Page) => InertiaAppResponse;
type ServerOptions = {
	port?: number;
	host?: string;
	cluster?: boolean;
};
type Port = number;

export default function main(render: AppCallback, options?: Port | ServerOptions): AppCallback {
	const {
		port = 13714,
		host = '0.0.0.0',
		cluster: useCluster = false
	}: ServerOptions = (typeof options === 'number' ? { port: options } : options) ?? {};

	const log = (message: string) => {
		console.log(
			useCluster && !cluster.isPrimary
				? `[${cluster.worker?.id ?? 'N/A'} / ${cluster.worker?.process?.pid ?? 'N/A'}] ${message}`
				: message
		);
	};

	if (useCluster && cluster.isPrimary) {
		log('Primary Inertia SSR server process started...');

		for (let i = 0; i < availableParallelism(); i++) {
			cluster.fork();
		}

		cluster.on('message', (_worker, message) => {
			if (message === 'shutdown') {
				for (const id in cluster.workers) {
					cluster.workers[id]?.kill();
				}
				process.exit();
			}
		});
	} else {
		const headers = new Headers({
			Server: 'Inertia.js SSR'
		});

		const server = Bun.serve({
			hostname: host,
			port,
			reusePort: useCluster,
			routes: {
				['/health']() {
					return Response.json({
						status: 'OK',
						timestamp: Date.now()
					});
				},
				['/shutdown']() {
					if (cluster.isWorker) {
						process.send?.('shutdown');
					}
					process.exit();
				},
				async ['/render'](request) {
					let page: any;
					try {
						page = parsePage(await request.text());
					} catch (error) {
						const inspect = Bun.inspect(error);
						log(inspect);
						return Response.json(
							{ error: `Invalid page object: ${(<Error>error).message}`, timestamp: Date.now() },
							{ status: 400, headers }
						);
					}
					try {
						const result = await render(page);
						return Response.json(result, { headers });
					} catch (error) {
						const inspect = Bun.inspect(error);
						log(inspect);
						if (Error.isError(error)) {
							return Response.json(
								{ error: error.message, stack: error.stack, timestamp: Date.now() },
								{ status: 500, headers }
							);
						} else {
							return Response.json(
								{ error: String(error), timestamp: Date.now() },
								{ status: 500, headers }
							);
						}
					}
				}
			},
			fetch() {
				return Response.json(
					{ status: 'NOT_FOUND', timestamp: Date.now() },
					{ status: 404, headers }
				);
			}
		});
		log(`Serving at ${server.url}`);
	}

	return render;
}
