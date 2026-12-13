import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readTurn } from '../src/lib/assistant-stream.ts';

const headers = { 'Content-Type': 'application/x-ndjson' };

test('decodes fragmented NDJSON and UTF-8 until the provider confirms completion', async () => {
	const raw = new TextEncoder().encode('{"type":"thread","threadId":"1"}\n{"type":"delta","text":"✓"}\n{"type":"done"}');
	const body = new ReadableStream({
		start(controller) {
			for (const byte of raw) controller.enqueue(Uint8Array.of(byte));
			controller.close();
		}
	});
	const events = [];
	await readTurn(new Response(body, { headers }), (event) => events.push(event));
	assert.deepEqual(events, [{ type: 'thread', threadId: '1' }, { type: 'delta', text: '✓' }, { type: 'done' }]);
});

test('reports provider errors and rejects incomplete, oversized, and non-NDJSON responses', async () => {
	const ignore = () => {};
	await assert.rejects(readTurn(new Response('{"type":"delta","text":"partial"}', { headers }), ignore), /ended before/);
	await assert.rejects(readTurn(new Response('{"type":"error","message":"Provider disconnected"}', { headers }), ignore), /Provider disconnected/);
	await assert.rejects(readTurn(new Response(' '.repeat(1024 * 1024 + 1) + '\n', { headers }), ignore), /oversized/);
	await assert.rejects(readTurn(new Response('<html></html>'), ignore), /no event stream/);
});
