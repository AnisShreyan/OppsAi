<script lang="ts">
	import { onDestroy, tick, untrack } from 'svelte';
	import { ArrowUp, Copy, ExternalLink, RefreshCw, Sparkles, Square, X } from '@lucide/svelte';
	import { api, errorMessage, request, type AIStatus } from '../api';
	import { readTurn } from '../assistant-stream';
	import Button from './ui/button.svelte';
	import State from './state.svelte';
	import CodexUsage from './codex-usage.svelte';

	let { open, draft = $bindable(), status, aiError, checkingAI, refresh, onconnected, onclose }: {
		open: boolean;
		draft: string;
		status?: AIStatus;
		aiError: string;
		checkingAI: boolean;
		refresh: () => Promise<AIStatus | undefined>;
		onconnected: () => void;
		onclose: () => void;
	} = $props();
	type Message = { id: number; role: 'user' | 'assistant'; text: string };
	let apiKey = $state('');
	let messages = $state<Message[]>([]);
	let events = $state<string[]>([]);
	let threadId: string | undefined;
	let nextMessage = 1;
	let busy = $state(false);
	let stopping = $state(false);
	let connecting = $state(false);
	let personalAction = $state<'start' | 'cancel'>();
	let showUsage = $state(false);
	let announcedConnection = false;
	let failed = $state('');
	let notice = $state('');
	let conversation = $state<HTMLDivElement>();
	let followOutput = true;
	let controller: AbortController | undefined;
	const promptTooLong = $derived(new TextEncoder().encode(draft.trim()).byteLength > 16000);

	onDestroy(() => controller?.abort());

	$effect(() => {
		if (status?.connected === false) {
			controller?.abort();
			threadId = undefined;
			messages = [];
			events = [];
		}
	});

	$effect(() => {
		if (!status?.pendingLogin) return;
		const timer = setInterval(() => {
			if (!checkingAI && !personalAction && !connecting) void refresh();
		}, 2000);
		return () => clearInterval(timer);
	});

	$effect(() => {
		if (status?.connected === false) announcedConnection = false;
		if (status?.connected && !announcedConnection) {
			announcedConnection = true;
			untrack(onconnected);
		}
	});

	async function personal(action: 'start' | 'cancel') {
		if (personalAction || connecting) return;
		personalAction = action;
		failed = '';
		notice = '';
		try {
			await api('/ai/personal/' + action, 'POST');
			await refresh();
		} catch (cause) {
			failed = errorMessage(cause);
			await refresh();
		} finally {
			personalAction = undefined;
		}
	}

	async function copyCode() {
		const code = status?.pendingLogin?.userCode;
		if (!code) return;
		try {
			await navigator.clipboard.writeText(code);
			notice = 'Device code copied.';
		} catch {
			notice = 'Select the device code and copy it manually.';
		}
	}

	async function connect() {
		if (connecting || personalAction || !status?.available) return;
		const key = apiKey.trim();
		failed = '';
		if (!key.startsWith('sk-') || /\s/.test(key)) {
			failed = 'Enter an OpenAI API key.';
			return;
		}
		connecting = true;
		try {
			apiKey = '';
			await api('/ai/connect', 'POST', { apiKey: key });
			const result = await refresh();
			if (result && !result.connected) failed = 'The server did not confirm the AI connection.';
		} catch (cause) {
			failed = errorMessage(cause);
		} finally {
			connecting = false;
		}
	}

	async function stop() {
		const active = controller;
		if (!active || stopping) return;
		stopping = true;
		try {
			await api('/ai/cancel', 'POST');
			if (controller === active) {
				active.abort();
				notice = 'Cancellation requested.';
			}
		} catch (cause) {
			failed = errorMessage(cause);
		} finally {
			stopping = false;
		}
	}

	function clear() {
		threadId = undefined;
		messages = [];
		events = [];
		failed = '';
		notice = '';
	}

	async function scrollToLatest() {
		if (!followOutput) return;
		await tick();
		if (conversation && followOutput) conversation.scrollTop = conversation.scrollHeight;
	}

	async function send() {
		const prompt = draft.trim();
		if (!prompt || promptTooLong || busy || stopping || checkingAI || !status?.connected) return;
		busy = true;
		failed = '';
		notice = '';
		events = [];
		draft = '';
		const id = nextMessage + 1;
		messages = [...messages, { id: nextMessage, role: 'user', text: prompt }, { id, role: 'assistant', text: '' }];
		nextMessage += 2;
		const active = new AbortController();
		controller = active;
		followOutput = true;
		void scrollToLatest();
		try {
			const response = await request('/ai/turn', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', Accept: 'application/x-ndjson' },
				body: JSON.stringify({ prompt, threadId }),
				signal: active.signal
			});
			const output = messages.find((message) => message.id === id);
			await readTurn(response, (event) => {
				if (event.type === 'thread') threadId = event.threadId;
				if (event.type === 'delta' && output) output.text += event.text;
				if (event.type === 'tool') events = [...events.slice(-19), event.name + ' · ' + (event.status ?? 'updated')];
				void scrollToLatest();
			});
			if (!output?.text) failed = 'The provider returned no response.';
			if (status?.inferenceVerified === false) void refresh();
		} catch (cause) {
			if (!active.signal.aborted) {
				failed = errorMessage(cause);
				if (status?.connected) await refresh();
			}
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
			{#if status?.connected && status.accountType}
				<span class="assistant-account">{status.accountType === 'chatgpt' ? 'ChatGPT' : 'API key'}</span>
			{/if}
			<Button class="push icon-button" variant="ghost" aria-label="Close assistant" onclick={onclose}><X size={18} /></Button>
		</div>

		{#if status?.connected && status.accountType === 'chatgpt'}
			<details class="assistant-usage" bind:open={showUsage}>
				<summary>Codex usage limits</summary>
				{#if showUsage}<CodexUsage accountType={status.accountType} compact />{/if}
			</details>
		{/if}
		{#if (checkingAI && !status) || aiError}
			<div class="assistant-body"><State loading={checkingAI} error={aiError} retry={refresh} /></div>
		{:else if !status?.connected}
			<div class="assistant-body">
				<h3>Connect OpenAI</h3>
				{#if status?.pendingLogin}
					<div class="assistant-device-login">
						<p>Open ChatGPT and enter this device code to authorize Codex.</p>
						<div class="assistant-device-code">
							<code>{status.pendingLogin.userCode}</code>
							<Button onclick={copyCode}><Copy size={14} /> Copy code</Button>
						</div>
						<a class="assistant-verification-link" href={status.pendingLogin.verificationUrl} target="_blank" rel="noopener noreferrer">Open ChatGPT <ExternalLink size={14} /></a>
						<div class="actions">
							<Button onclick={refresh} disabled={checkingAI || !!personalAction}>Check now</Button>
							<Button onclick={() => personal('cancel')} disabled={!!personalAction || connecting}>{personalAction === 'cancel' ? 'Cancelling…' : 'Cancel'}</Button>
						</div>
					</div>
				{:else if status?.personalAccountAvailable}
					<Button variant="primary" onclick={() => personal('start')} disabled={!!personalAction || connecting}>
						{personalAction === 'start' ? 'Starting sign-in…' : 'Sign in with ChatGPT'}
					</Button>
				{/if}
				{#if status?.available}
					<form class="form" onsubmit={(event) => { event.preventDefault(); void connect(); }}>
						<label>OpenAI API key <input bind:value={apiKey} type="password" autocomplete="off" required minlength="20" maxlength="512" /></label>
						<Button type="submit" disabled={connecting || !!personalAction}>{connecting ? 'Connecting…' : 'Connect API key'}</Button>
					</form>
				{:else}
					<p class="muted">{status?.reason || 'Codex App Server is unavailable.'}</p>
					<Button onclick={refresh}><RefreshCw size={15} /> Check connection</Button>
				{/if}
			</div>
		{:else}
			<div class="assistant-body assistant-conversation" bind:this={conversation} onscroll={() => {
				if (conversation) followOutput = conversation.scrollHeight - conversation.scrollTop - conversation.clientHeight < 40;
			}} aria-live="polite" aria-relevant="additions">
				{#if messages.length}
					<Button class="new-chat" variant="ghost" onclick={clear} disabled={busy || stopping}>New conversation</Button>
					{#each messages as message (message.id)}
						{#if message.text}<div class:from-user={message.role === 'user'} class="message"><span class="sr-only">{message.role}</span>{message.text}</div>{/if}
					{/each}
				{:else}
					<h3>How can I help?</h3>
					<p class="muted">Ask about your projects, services, or incidents.</p>
				{#if status?.inferenceVerified === false}<p class="muted">Send a message to verify model access.</p>{/if}
				{/if}
				{#if events.length}<ul class="assistant-events">{#each events as activity}<li>{activity}</li>{/each}</ul>{/if}
				{#if busy}<p class="muted" role="status">Response in progress…</p>{/if}
			</div>
			<form class="assistant-composer" onsubmit={(event) => { event.preventDefault(); void send(); }}>
				<textarea aria-label="Message to assistant" placeholder="Message the assistant" bind:value={draft} maxlength="12000" rows="3"></textarea>
				{#if promptTooLong}<p class="inline-error" role="alert">Messages must be at most 16,000 bytes.</p>{/if}
				<div class="actions">
					{#if busy}
						<Button onclick={stop} disabled={stopping}><Square size={14} /> {stopping ? 'Stopping…' : 'Stop'}</Button>
					{:else}
						<Button variant="primary" type="submit" disabled={!draft.trim() || promptTooLong || stopping || checkingAI}><ArrowUp size={16} /> Send</Button>
					{/if}
				</div>
			</form>
		{/if}
		{#if failed}<p class="inline-error assistant-error" role="alert">{failed}</p>{/if}
		{#if status?.loginError}<p class="inline-error assistant-error" role="alert">{status.loginError}</p>{/if}
		{#if notice}<p class="inline-notice assistant-error" role="status">{notice}</p>{/if}
	</aside>
{/if}
