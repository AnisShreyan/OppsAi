<script lang="ts">
	import { onDestroy, tick, untrack, type Snippet } from 'svelte';
	import {
		ArrowUp,
		Copy,
		ExternalLink,
		RefreshCw,
		Plus,
		Activity,
		Square,
		SquareTerminal,
		Plug,
		Server
	} from '@lucide/svelte';
	import { api, errorMessage, request, type AIStatus } from '../api';
	import { readTurn } from '../assistant-stream';
	import Button from './ui/button.svelte';
	import State from './state.svelte';
	import Dialog from './ui/dialog.svelte';
	import CodexUsage from './codex-usage.svelte';

	let {
		children,
		view,
		host,
		onnew,
		open,
		draft = $bindable(),
		status,
		aiError,
		checkingAI,
		refresh,
		onconnected,
		onclose
	}: {
		children: Snippet;
		view: string;
		host: string;
		onnew: (text?: string) => void;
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
	let confirming = $state(false);
	$effect(() => {
		if (!open && view !== 'codex') apiKey = '';
	});
	let usageVersion = $state(0);
	async function disconnect() {
		connecting = true;
		failed = '';
		try {
			await api('/ai/disconnect', 'POST');
			const result = await refresh();
			if (result?.connected) failed = 'The server did not confirm disconnection.';
			else draft = '';
		} catch (cause) {
			failed = errorMessage(cause);
		} finally {
			connecting = false;
			confirming = false;
		}
	}
	function build() {
		const text = draft;
		draft = '';

		onnew(text);
	}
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
		if (!prompt) {
			document.getElementById('question')?.focus();
			return;
		}
		if (promptTooLong || busy || stopping || checkingAI || !status?.connected) return;
		if (
			!open &&
			/^(?:please\s+)?(?:build|create|scaffold|generate|make)\b.*\b(?:app|application|website|site|project|api|stack|dashboard)\b/i.test(
				prompt
			)
		) {
			build();
			return;
		}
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
			usageVersion++;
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

{#snippet account()}
	{#if (checkingAI && !status) || aiError}
		<State loading={checkingAI} error={aiError} retry={refresh} />
	{:else if status?.connected}
		<p>
			{status.accountType === 'chatgpt'
				? 'A ChatGPT account is connected.'
				: status.accountType === 'apiKey'
					? 'An OpenAI API key is connected.'
					: 'Codex connected.'}
		</p>
		{#if status.inferenceVerified === false}<small>Send a message to verify model access.</small>{/if}
		<Button onclick={() => (confirming = true)} disabled={busy || connecting || checkingAI}>Disconnect</Button>
	{:else}
		{#if status?.pendingLogin}
			<div class="assistant-device-login">
				<p>Open ChatGPT and enter this device code to authorize Codex.</p>
				<div class="assistant-device-code">
					<code>{status.pendingLogin.userCode}</code>
					<Button onclick={copyCode}><Copy size={14} /> Copy code</Button>
				</div>
				<a
					class="assistant-verification-link"
					href={status.pendingLogin.verificationUrl}
					target="_blank"
					rel="noopener noreferrer"
				>
					Open ChatGPT <ExternalLink size={14} />
				</a>
				<div class="actions">
					<Button onclick={refresh} disabled={checkingAI || !!personalAction}>Check now</Button>
					<Button onclick={() => personal('cancel')} disabled={!!personalAction || connecting}>
						{personalAction === 'cancel' ? 'Cancelling…' : 'Cancel'}
					</Button>
				</div>
			</div>
		{:else if status?.personalAccountAvailable}
			<Button variant="primary" onclick={() => personal('start')} disabled={!!personalAction || connecting}>
				{personalAction === 'start' ? 'Starting sign-in…' : 'Sign in with ChatGPT'}
			</Button>
		{/if}
		{#if status?.available}
			<form
				class="form"
				onsubmit={(event) => {
					event.preventDefault();
					void connect();
				}}
			>
				<label>
					OpenAI API key <input
						bind:value={apiKey}
						type="password"
						autocomplete="off"
						required
						minlength="20"
						maxlength="512"
					/>
				</label>
				<Button type="submit" disabled={connecting || !!personalAction}>
					{connecting ? 'Connecting…' : 'Connect API key'}
				</Button>
			</form>
		{:else}
			<p class="muted">{status?.reason || 'Codex App Server is unavailable.'}</p>
			<Button onclick={refresh}><RefreshCw size={15} /> Check connection</Button>
		{/if}
	{/if}
	{#if status?.loginError}<p class="inline-error" role="alert">{status.loginError}</p>{/if}
{/snippet}

{#snippet composer()}
	<section class="card copilot">
		<svg
			class="wave"
			viewBox="0 0 260 120"
			preserveAspectRatio="none"
			fill="none"
			stroke="var(--accent)"
			opacity=".35"
			stroke-width=".8"
			aria-hidden="true"
		>
			{#each Array(25) as _, i}
				<path
					d={'M0 ' +
						(67 + i * 2) +
						' C80 ' +
						(8 + i * 1.5) +
						' 119 ' +
						(175 - i * 4) +
						' 185 ' +
						(57 - i * 0.8) +
						' S280 ' +
						(12 + i * 3) +
						' 327 ' +
						(28 + i * 3)}
				/>
			{/each}
		</svg>
		<div class="row">
			<span class="codemark"><SquareTerminal size={25} /></span>
			<div>
				<h2>Codex</h2>
				<small>
					{#if status?.connected}<span class="ok"><i class="dot"></i>Connected</span>
						{#if status.accountType}
							· <span>
								{status.accountType === 'chatgpt' ? (view === 'overview' ? 'Personal' : 'ChatGPT') : 'API key'}
							</span>{/if}
					{:else}{checkingAI ? 'Checking connection…' : aiError ? 'Unavailable' : 'Disconnected'}{/if}
				</small>
			</div>
		</div>
		{#if status?.connected}
			{#if messages.length}
				<div
					class="talk"
					bind:this={conversation}
					onscroll={() => {
						if (conversation)
							followOutput = conversation.scrollHeight - conversation.scrollTop - conversation.clientHeight < 40;
					}}
					aria-live="polite"
				>
					{#each messages as message (message.id)}
						{#if message.text}<div class:mine={message.role === 'user'} class="bubble">
								<span class="sr-only">{message.role}</span>{message.text}
							</div>{/if}
					{/each}
					{#each events as activity}<small>{activity}</small>{/each}
					{#if busy}<small role="status">Response in progress…</small>{/if}
				</div>
			{:else}<p>How can I help with your VPS?</p>{/if}
			<form
				class="prompt"
				onsubmit={(event) => {
					event.preventDefault();
					void send();
				}}
			>
				<textarea
					id="question"
					aria-label="Message to assistant"
					placeholder="Ask about a process or describe a new project…"
					bind:value={draft}
					maxlength="12000"
					rows="2"
					onkeydown={(event) => {
						if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
							event.preventDefault();
							void send();
						}
					}}></textarea>
				{#if promptTooLong}<p class="inline-error" role="alert">Messages must be at most 16,000 bytes.</p>{/if}
				<div class="bar">
					<small class="row"><Server size={18} />{host || 'This VPS'}</small>
					{#if busy}
						<Button onclick={stop} disabled={stopping}><Square size={14} /> {stopping ? 'Stopping…' : 'Stop'}</Button>
					{:else}
						<Button
							variant="primary"
							type="submit"
							aria-label="Send"
							disabled={promptTooLong || stopping || checkingAI || connecting}
						>
							<ArrowUp size={18} />
						</Button>
					{/if}
				</div>
			</form>
			<div class="quick">
				<Button
					disabled={busy || checkingAI || !!draft.trim()}
					onclick={() => {
						draft = 'Check VPS health and summarize any active incidents.';
						void send();
					}}
				>
					<Activity size={14} />Check health
				</Button>
				{#if !open}<Button onclick={build}><Plus size={14} />Build a project</Button>{/if}
				{#if messages.length}<Button onclick={clear} disabled={busy || stopping}>Clear chat</Button>{/if}
			</div>
		{:else}
			<p>Use your personal ChatGPT account on this VPS.</p>
			{#if open || view === 'codex'}<div class="stack">{@render account()}</div>
			{:else}<a class="button button-primary" href="#codex"><Plug size={18} />Connect Codex</a>{/if}
		{/if}
		{#if failed}<p class="inline-error" role="alert">{failed}</p>{/if}
		{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
	</section>
{/snippet}

{#if open}
	<Dialog open title="Personal Codex" {onclose}>{@render composer()}</Dialog>
{:else if view === 'overview' || view === 'codex'}
	<div class="stack">
		{@render composer()}
		{#if view === 'overview'}
			{#key usageVersion}<CodexUsage accountType={status?.connected ? status.accountType : undefined} compact />{/key}
		{:else}
			<section class="card">
				<h3>Token activity</h3>
				<p>Per-turn input, output and daily token totals are unavailable. The server only reports account limits.</p>
			</section>
		{/if}
	</div>
	{#if view === 'codex'}
		<div class="stack">
			{#if status?.connected}
				<section class="card stack">
					<h3>Personal account</h3>
					{@render account()}
				</section>
			{/if}
			{#key usageVersion}<CodexUsage accountType={status?.connected ? status.accountType : undefined} />{/key}
			{@render children()}
		</div>
	{/if}
{/if}
<Dialog open={confirming} title="Disconnect Codex?" onclose={() => (confirming = false)} locked={connecting}>
	<p>Your VPS dashboard, processes and projects will stay available.</p>
	<div class="actions">
		<Button disabled={connecting} onclick={() => (confirming = false)}>Cancel</Button><Button
			variant="danger"
			disabled={connecting}
			onclick={disconnect}
		>
			Disconnect
		</Button>
	</div>
</Dialog>
