<script lang="ts">
	import { onDestroy } from 'svelte';
	import { ArrowUp, RefreshCw, Sparkles, Square, X } from '@lucide/svelte';
	import { api, errorMessage, request, type AIStatus } from '../api';
	import Button from './ui/button.svelte';

	let { open, draft = $bindable(), status, refresh, onclose, onconnected }: {
		open: boolean;
		draft: string;
		status?: AIStatus;
		refresh: () => Promise<void>;
		onclose: () => void;
		onconnected: () => void;
	} = $props();
	type Message = { id: number; role: 'user' | 'assistant'; text: string };
	type TurnEvent = { type: string; text?: string; message?: string; threadId?: string; name?: string; status?: string };
	let apiKey = $state('');
	let messages = $state<Message[]>([]);
	let events = $state<string[]>([]);
	let threadId: string | undefined;
	let nextMessage = 1;
	let busy = $state(false);
	let stopping = $state(false);
	let connecting = $state(false);
	let failed = $state('');
	let controller: AbortController | undefined;

	onDestroy(() => controller?.abort());

	async function connect() {
		failed = '';
		connecting = true;
		try {
			const key = apiKey.trim();
			apiKey = '';
			await api('/ai/connect', 'POST', { apiKey: key });
			await refresh();
			onconnected();
		} catch (cause) {
			failed = errorMessage(cause);
		} finally {
			connecting = false;
		}
	}

	async function stop() {
		stopping = true;
		try {
			await api('/ai/cancel', 'POST');
		} catch (cause) {
			failed = errorMessage(cause);
		} finally {
			controller?.abort();
			stopping = false;
		}
	}

	function clear() {
		threadId = undefined;
		messages = [];
		events = [];
		failed = '';
	}

	function event(line: string, id: number) {
		if (!line.trim()) return;
		const item = JSON.parse(line) as TurnEvent;
		if (item.threadId) threadId = item.threadId;
		if (item.type === 'error') throw new Error(item.message ?? 'The provider encountered an error.');
		const output = messages.find((message) => message.id === id);
		if (!output) return;
		if (item.type === 'delta' && item.text) output.text += item.text;
		if (item.type === 'tool' && item.name) events = [...events.slice(-19), item.name + ' · ' + (item.status ?? 'updated')];
	}

	async function send() {
		const prompt = draft.trim();
		if (!prompt || busy || !status?.connected) return;
		busy = true;
		failed = '';
		events = [];
		draft = '';
		const id = nextMessage + 1;
		messages = [...messages, { id: nextMessage, role: 'user', text: prompt }, { id, role: 'assistant', text: '' }];
		nextMessage += 2;
		controller = new AbortController();
		try {
			const response = await request('/ai/turn', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', Accept: 'application/x-ndjson' },
				body: JSON.stringify({ prompt, threadId }),
				signal: controller.signal
			});
			const reader = response.body?.pipeThrough(new TextDecoderStream()).getReader();
			if (!reader) throw new Error('The provider returned no event stream.');
			let buffer = '';
			try {
				while (true) {
					const { done, value } = await reader.read();
					if (done) break;
					buffer += value;
					const lines = buffer.split('\n');
					buffer = lines.pop() ?? '';
					for (const line of lines) event(line, id);
					if (buffer.length > 1024 * 1024) throw new Error('The provider returned an oversized event.');
				}
				event(buffer, id);
			} finally {
				await reader.cancel().catch(() => {});
			}
			if (!messages.find((message) => message.id === id)?.text) failed = 'The provider returned no response.';
		} catch (cause) {
			if (!controller.signal.aborted) failed = errorMessage(cause);
			if (status?.connected) await refresh();
		} finally {
			busy = false;
			controller = undefined;
		}
	}
</script>

{#if open}
	<aside class="assistant-panel" aria-label="AI assistant">
		<div class="assistant-header">
			<span class="assistant-icon"><Sparkles size={17} /></span>
			<h2>AI assistant</h2>
			<Button class="push icon-button" variant="ghost" aria-label="Close assistant" onclick={onclose}><X size={18} /></Button>
		</div>

		{#if !status?.connected}
			<div class="assistant-body">
				<h3>Connect OpenAI</h3>
				<p class="muted">{status?.available ? 'Connect your OpenAI API key to use the assistant.' : status?.reason || 'Checking whether Codex App Server is available.'}</p>
				{#if status?.available}
					<form class="form" onsubmit={(event) => { event.preventDefault(); void connect(); }}>
						<label>OpenAI API key <input bind:value={apiKey} type="password" autocomplete="off" required minlength="20" maxlength="512" /></label>
						<Button type="submit" variant="primary" disabled={connecting}>{connecting ? 'Connecting…' : 'Connect API key'}</Button>
					</form>
				{:else}
					<Button onclick={refresh}><RefreshCw size={15} /> Check connection</Button>
				{/if}
			</div>
		{:else}
			<div class="assistant-body assistant-conversation" aria-live="polite" aria-relevant="additions">
				{#if messages.length}
					<Button class="new-chat" variant="ghost" onclick={clear} disabled={busy}>New conversation</Button>
					{#each messages as message (message.id)}
						{#if message.text}<div class:from-user={message.role === 'user'} class="message"><span class="sr-only">{message.role}</span>{message.text}</div>{/if}
					{/each}
				{:else}
					<h3>How can I help?</h3>
					<p class="muted">Ask about your projects, services, or incidents.</p>
				{/if}
				{#if events.length}<ul class="assistant-events">{#each events as activity}<li>{activity}</li>{/each}</ul>{/if}
				{#if busy}<p class="muted" role="status">Response in progress…</p>{/if}
			</div>
			<form class="assistant-composer" onsubmit={(event) => { event.preventDefault(); void send(); }}>
				<textarea aria-label="Message to assistant" placeholder="Message the assistant" bind:value={draft} maxlength="12000" rows="3"></textarea>
				<div class="actions">
					{#if busy}
						<Button onclick={stop} disabled={stopping}><Square size={14} /> Stop</Button>
					{:else}
						<Button variant="primary" type="submit" disabled={!draft.trim()}><ArrowUp size={16} /> Send</Button>
					{/if}
				</div>
			</form>
		{/if}
		{#if failed}<p class="inline-error assistant-error" role="alert">{failed}</p>{/if}
	</aside>
{/if}
