<script lang="ts">
	import { onMount } from 'svelte';
	import { EditorView, basicSetup } from 'codemirror';
	import { javascript } from '@codemirror/lang-javascript';
	import { json } from '@codemirror/lang-json';
	import { html } from '@codemirror/lang-html';
	import { css } from '@codemirror/lang-css';
	import { python } from '@codemirror/lang-python';

	let { value, filename, onedit }: { value: string; filename: string; onedit: (value: string) => void } = $props();
	let element: HTMLDivElement;

	function language() {
		const extension = filename.split('.').pop()?.toLowerCase();
		switch (extension) {
			case 'js': case 'jsx': case 'ts': case 'tsx': case 'mjs': case 'cjs':
				return javascript({ jsx: extension.endsWith('x'), typescript: extension.startsWith('t') });
			case 'json': return json();
			case 'html': case 'htm': case 'svelte': return html();
			case 'css': return css();
			case 'py': return python();
			default: return [];
		}
	}

	onMount(() => {
		const view = new EditorView({
			doc: value,
			parent: element,
			extensions: [
				basicSetup,
				language(),
				EditorView.lineWrapping,
				EditorView.contentAttributes.of({ 'aria-label': filename + ' editor' }),
				EditorView.updateListener.of((update) => {
					if (update.docChanged) onedit(update.state.doc.toString());
				})
			]
		});
		return () => view.destroy();
	});
</script>

<div class="editor" bind:this={element}></div>
