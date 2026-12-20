import type { BuildUsage } from './api';

export type TurnEvent =
	| { type: 'thread'; threadId: string }
	| { type: 'delta'; text: string }
	| { type: 'tool'; name: string; status?: string }
	| { type: 'usage'; usage: BuildUsage }
	| { type: 'done' };

const maxEventLength = 1024 * 1024;

function parseEvent(line: string): TurnEvent {
	let event: Record<string, unknown> | null;
	try {
		event = JSON.parse(line);
	} catch {
		throw new Error('The provider returned an invalid event.');
	}
	switch (event?.type) {
		case 'thread':
			if (typeof event.threadId === 'string' && event.threadId) return { type: 'thread', threadId: event.threadId };
			break;
		case 'delta':
			if (typeof event.text === 'string') return { type: 'delta', text: event.text };
			break;
		case 'tool':
			if (typeof event.name === 'string') {
				return { type: 'tool', name: event.name, status: typeof event.status === 'string' ? event.status : undefined };
			}
			break;
		case 'usage':
			if (event.usage && typeof event.usage === 'object') {
				return { type: 'usage', usage: event.usage as BuildUsage };
			}
			break;
		case 'done':
			return { type: 'done' };
		case 'error':
			throw new Error(typeof event.message === 'string' ? event.message : 'The provider encountered an error.');
	}
	throw new Error('The provider returned an invalid event.');
}

export async function readTurn(response: Response, onEvent: (event: TurnEvent) => void) {
	const contentType = response.headers.get('Content-Type')?.split(';', 1)[0].trim().toLowerCase();
	if (!response.body || contentType !== 'application/x-ndjson') throw new Error('The provider returned no event stream.');
	const reader = response.body.pipeThrough(new TextDecoderStream('utf-8', { fatal: true })).getReader();
	let buffer = '';
	let completed = false;

	function receive(line: string) {
		if (line.length > maxEventLength) throw new Error('The provider returned an oversized event.');
		if (!line.trim()) return;
		if (completed) throw new Error('The provider sent an event after completion.');
		const event = parseEvent(line);
		completed = event.type === 'done';
		onEvent(event);
	}

	try {
		while (true) {
			const { done, value } = await reader.read();
			if (done) break;
			const lines = (buffer + value).split('\n');
			buffer = lines.pop() ?? '';
			for (const line of lines) receive(line);
			if (buffer.length > maxEventLength) throw new Error('The provider returned an oversized event.');
		}
		receive(buffer);
		if (!completed) throw new Error('The connection ended before the provider completed the response.');
	} finally {
		await reader.cancel().catch(() => {});
		reader.releaseLock();
	}
}
