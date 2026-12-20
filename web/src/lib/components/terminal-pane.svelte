<script lang="ts">
	import { onMount } from 'svelte';
	import { Terminal } from '@xterm/xterm';
	import { FitAddon } from '@xterm/addon-fit';
	import '@xterm/xterm/css/xterm.css';
	import { errorMessage, pathParam, websocket } from '../api';
	import Button from './ui/button.svelte';

	let { path, active }: { path: string; active: boolean } = $props();
	let element: HTMLDivElement;
	let terminal: Terminal | undefined;
	let fit: FitAddon | undefined;
	let socket: WebSocket | undefined;
	let status = $state('Connecting');
	let disconnectReason = $state('');
	let clipboardError = $state('');
	const maxFrame = 64 * 1024;

	$effect(() => {
		if (active) requestAnimationFrame(() => fit?.fit());
	});

	function connect() {
		disposeSocket();
		terminal?.reset();
		status = 'Connecting';
		disconnectReason = '';
		clipboardError = '';
		socket = websocket('/terminal/ws' + pathParam(path));
		socket.binaryType = 'arraybuffer';
		socket.onopen = () => {
			status = 'Connected';
			if (active) fit?.fit();
			resize();
		};
		socket.onmessage = ({ data }) => terminal?.write(typeof data === 'string' ? data : new Uint8Array(data));
		socket.onclose = ({ reason }) => {
			if (status !== 'Connection failed') status = 'Disconnected';
			disconnectReason = reason;
		};
		socket.onerror = () => { status = 'Connection failed'; };
	}

	function disposeSocket() {
		if (!socket) return;
		socket.onopen = socket.onmessage = socket.onerror = socket.onclose = null;
		socket.close();
		socket = undefined;
	}

	function resize() {
		if (terminal && terminal.cols >= 1 && terminal.cols <= 1000 && terminal.rows >= 1 && terminal.rows <= 1000 && socket?.readyState === WebSocket.OPEN) {
			socket.send(JSON.stringify({ type: 'resize', cols: terminal.cols, rows: terminal.rows }));
		}
	}

	function send(value: string | Uint8Array<ArrayBuffer>) {
		if (socket?.readyState !== WebSocket.OPEN) return;
		const bytes = typeof value === 'string' ? new TextEncoder().encode(value) : value;
		for (let start = 0; start < bytes.length; start += maxFrame) {
			socket.send(bytes.subarray(start, start + maxFrame));
		}
	}

	async function copy() {
		clipboardError = '';
		const selection = terminal?.getSelection();
		if (!selection) return;
		try {
			await navigator.clipboard.writeText(selection);
		} catch (cause) {
			clipboardError = errorMessage(cause);
		}
	}

	async function paste() {
		const activeSocket = socket;
		clipboardError = '';
		try {
			const text = await navigator.clipboard.readText();
			if (activeSocket !== socket || activeSocket?.readyState !== WebSocket.OPEN) return;
			terminal?.paste(text);
			terminal?.focus();
		} catch (cause) {
			clipboardError = errorMessage(cause);
		}
	}

	onMount(() => {
		const palette = getComputedStyle(element);
		terminal = new Terminal({
			cursorBlink: true,
			fontFamily: 'ui-monospace, SFMono-Regular, Consolas, monospace',
			fontSize: 13,
			scrollback: 4000,
			theme: { background: palette.getPropertyValue('--console').trim(), foreground: palette.getPropertyValue('--console-text').trim(), cursor: '#50dfa6', selectionBackground: '#285744' }
		});
		fit = new FitAddon();
		terminal.loadAddon(fit);
		terminal.open(element);
		const observer = new ResizeObserver(() => {
			if (active) fit?.fit();
		});
		observer.observe(element);
		terminal.onData(send);
		terminal.onBinary((value) => send(Uint8Array.from(value, (character) => character.charCodeAt(0))));
		terminal.onResize(resize);
		terminal.attachCustomKeyEventHandler((event) => {
			if (event.type !== 'keydown' || !event.shiftKey || !(event.ctrlKey || event.metaKey)) return true;
			switch (event.key.toLowerCase()) {
				case 'c':
					void copy();
					return false;
				case 'v':
					void paste();
					return false;
				default:
					return true;
			}
		});
		connect();
		return () => {
			observer.disconnect();
			disposeSocket();
			terminal?.dispose();
		};
	});
</script>

<div class="terminal-pane" hidden={!active}>
	<div class="terminal-toolbar">
		<span role="status">{status}</span>
		<span class="mono terminal-path">{path}</span>
		<div class="actions">
			<Button variant="ghost" onclick={copy}>Copy</Button>
			<Button variant="ghost" onclick={paste} disabled={status !== 'Connected'}>Paste</Button>
			{#if status === 'Disconnected' || status === 'Connection failed'}
				<Button variant="ghost" onclick={connect}>Reconnect</Button>
			{/if}
		</div>
	</div>
	{#if disconnectReason}<p class="terminal-error muted" role="status">{disconnectReason}</p>{/if}
	{#if clipboardError}<p class="inline-error terminal-error" role="alert">{clipboardError}</p>{/if}
	<div class="terminal-surface" bind:this={element}></div>
</div>
