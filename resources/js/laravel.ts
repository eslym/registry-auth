import Cookies from 'js-cookie';

export class HttpError extends Error {
	readonly response: Response;
	readonly request: Request;

	constructor(response: Response, request: Request) {
		super(`HTTP Error: ${response.status} ${response.statusText}`);
		this.response = response;
		this.request = request;
	}
}
HttpError.prototype.name = 'HttpError';

export class TimeoutError extends Error {
	readonly timeout: number;
	readonly request: Request;
	constructor(timeout: number, request: Request) {
		super('Request timed out');
		this.timeout = timeout;
		this.request = request;
	}
}
TimeoutError.prototype.name = 'TimeoutError';

const hasBody = new Set(['POST', 'PUT', 'PATCH']);

class HttpClient {
	#headers: Headers = new Headers();
	#bodyType: 'raw' | 'json' | 'form' = 'raw';
	#body: any;
	#baseUrl: URL | undefined;
	#query: URLSearchParams = new URLSearchParams();
	#throwOnError: boolean | ((response: Response) => boolean) = true;
	#transformer: ((request: Request) => Request) | undefined;
	#timeout: number = 30000;

	withHeader(key: string, value: string): HttpClient {
		return this.#clone((client) => client.#headers.set(key, value));
	}

	withXSRFToken(token: string): HttpClient {
		return this.#clone((client) => client.#headers.set('X-XSRF-TOKEN', token));
	}

	withJson(data?: any): HttpClient {
		return this.#clone((client) => {
			client.#bodyType = 'json';
			if (data === undefined) {
				return;
			}
			client.#body = JSON.stringify(data);
		});
	}

	withBaseUrl(url: string | URL): HttpClient {
		return this.#clone((client) => {
			client.#baseUrl = new URL(url, location.origin);
		});
	}

	wantsJson(): HttpClient {
		return this.#clone((client) => client.#headers.set('Accept', 'application/json'));
	}

	withFormData(data?: any) {
		return this.#clone((client) => {
			client.#bodyType = 'form';
			if (data instanceof FormData || data instanceof URLSearchParams) {
				client.#body = data;
				return;
			}
			const body = new FormData();
			putData(body, data);
			client.#body = body;
		});
	}

	withToken(token: string, type: string = 'Bearer'): HttpClient {
		return this.#clone((client) => client.#headers.set('Authorization', `${type} ${token}`));
	}

	withBasicAuth(username: string, password: string): HttpClient {
		return this.#clone((client) => {
			const credentials = btoa(`${username}:${password}`);
			client.#headers.set('Authorization', `Basic ${credentials}`);
		});
	}

	withQuery(query: Record<string, string | number | boolean | undefined>): HttpClient {
		return this.#clone((client) => {
			putData(client.#query, query);
		});
	}

	transform(transformer: (request: Request) => Request): HttpClient {
		return this.#clone((client) => {
			client.#transformer = transformer;
		});
	}

	async request(
		method: 'HEAD' | 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE',
		url?: string | URL,
		body?: any
	): Promise<Response> {
		const requestUrl = url
			? new URL(url, this.#baseUrl ?? location.origin)
			: new URL(this.#baseUrl ?? location.origin);
		if (this.#query.toString()) {
			requestUrl.search = this.#query.toString();
		}
		const headers = new Headers(this.#headers);
		if (
			(method === 'POST' || method === 'PUT' || method === 'PATCH') &&
			requestUrl.origin === location.origin &&
			!headers.has('X-XSRF-TOKEN')
		) {
			const token = Cookies.get('XSRF-TOKEN');
			if (token) {
				headers.set('X-XSRF-TOKEN', token);
			}
		}
		if (body === undefined) {
			body = this.#body;
		}
		if (hasBody.has(method) && body !== undefined) {
			switch (this.#bodyType) {
				case 'form':
					headers.delete('Content-Type');
					body = ensureFormData(body);
					break;
				case 'json':
					headers.set('Content-Type', 'application/json');
					body = JSON.stringify(body);
					break;
			}
		} else {
			body = undefined;
		}
		const controller = new AbortController();
		const request = new Request(requestUrl.toString(), {
			method,
			headers,
			body,
			signal: controller.signal
		});
		let timeoutId: ReturnType<typeof setTimeout> | undefined;
		if (Number.isFinite(this.#timeout)) {
			timeoutId = setTimeout(
				() => controller.abort(new TimeoutError(this.#timeout, request)),
				this.#timeout
			);
		}
		const response = await fetch(request).finally(() => clearTimeout(timeoutId));
		if (!response.ok && this.#throwOnError) {
			const shouldThrow =
				typeof this.#throwOnError === 'function' ? this.#throwOnError(response) : !response.ok;
			if (shouldThrow) {
				throw new HttpError(response, request);
			}
		}
		return response;
	}

	throwOnError(throwOnError: boolean | ((response: Response) => boolean)): HttpClient {
		return this.#clone((client) => {
			client.#throwOnError = throwOnError;
		});
	}

	get(url?: string | URL): Promise<Response> {
		return this.request('GET', url);
	}

	post(url?: string | URL, body?: any): Promise<Response> {
		return this.request('POST', url, body);
	}

	put(url?: string | URL, body?: any): Promise<Response> {
		return this.request('PUT', url, body);
	}

	patch(url?: string | URL, body?: any): Promise<Response> {
		return this.request('PATCH', url, body);
	}

	delete(url?: string | URL): Promise<Response> {
		return this.request('DELETE', url);
	}

	#clone(callback: (cloned: HttpClient) => void): HttpClient {
		const cloned = new HttpClient();
		cloned.#headers = new Headers(this.#headers);
		cloned.#bodyType = this.#bodyType;
		cloned.#body = this.#body;
		cloned.#query = new URLSearchParams(this.#query);
		cloned.#throwOnError = this.#throwOnError;
		cloned.#transformer = this.#transformer;
		cloned.#timeout = this.#timeout;
		callback(cloned);
		return cloned;
	}
}

export const Http = (() => {
	if (import.meta.env.SSR) return null!;
	let defaults = new HttpClient();
	function updateDefault(updater: (client: HttpClient, previous: HttpClient) => HttpClient) {
		defaults = updater(new HttpClient(), defaults);
	}
	return Object.assign(
		{
			defaults: updateDefault
		},
		Object.fromEntries(
			Object.getOwnPropertyNames(HttpClient.prototype)
				.filter((key) => key !== 'constructor')
				.map((key) => [
					key,
					function (...args: unknown[]) {
						return (<any>defaults)[key](...args);
					}
				])
		) as any as HttpClient
	);
})();

function serializePath(path: (string | number)[]): string {
	return path.map((segment, index) => (index ? `[${segment}]` : segment)).join('');
}

function ensureFormData(body: any) {
	if (body instanceof FormData) {
		return body;
	}
	const form = new FormData();
	if (body instanceof URLSearchParams) {
		for (const [key, value] of body.entries()) {
			form.append(key, value);
		}
		return form;
	}
	putData(form, body);
	return form;
}

function putData(form: FormData | URLSearchParams, data: any, path: (string | number)[] = []) {
	if (typeof data === 'symbol') {
		return;
	}
	if (data === null || data === undefined) {
		return form.append(serializePath(path), '');
	}
	if (
		typeof data === 'string' ||
		typeof data === 'number' ||
		typeof data === 'bigint' ||
		typeof data === 'boolean'
	) {
		return form.append(serializePath(path), String(data));
	}
	if (data instanceof Blob && form instanceof FormData) {
		return form.append(serializePath(path), data);
	}
	if (data instanceof Date) {
		return form.append(serializePath(path), data.toISOString());
	}
	const proto = Object.getPrototypeOf(data);
	if (Array.isArray(data) || proto === Object.prototype || proto === null) {
		for (const [key, value] of Object.entries(data)) {
			putData(form, value, [...path, key]);
		}
	}
	throw new Error(`Unsupported data type: ${typeof data}`);
}
