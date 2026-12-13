<script lang="ts">
	import { onMount } from 'svelte';
	import { EditorView, basicSetup } from 'codemirror';
	import { EditorState, StateEffect } from '@codemirror/state';

	let { value, filename, onedit }: { value: string; filename: string; onedit: (value: string) => void } = $props();
	let element: HTMLDivElement;

	async function language() {
		const extension = filename.split('.').pop()?.toLowerCase();
		switch (extension) {
			case 'js': case 'jsx': case 'ts': case 'tsx': case 'mjs': case 'cjs':
				return (await import('@codemirror/lang-javascript')).javascript({ jsx: extension.endsWith('x'), typescript: extension.startsWith('t') });
			case 'json': return (await import('@codemirror/lang-json')).json();
			case 'html': case 'htm': case 'svelte': return (await import('@codemirror/lang-html')).html();
			case 'css': return (await import('@codemirror/lang-css')).css();
			case 'py': return (await import('@codemirror/lang-python')).python();
		}
	}

	onMount(() => {
		const separators = value.match(/\r\n|\r|\n/g);
		const first = separators?.[0];
		const separator = first && separators?.every((item) => item === first) ? first : '\n';
		const view = new EditorView({
			doc: value,
			parent: element,
			extensions: [
				basicSetup,
				EditorState.lineSeparator.of(separator),
				EditorView.lineWrapping,
				EditorView.contentAttributes.of({ 'aria-label': filename + ' editor' }),
				EditorView.updateListener.of((update) => {
					if (update.docChanged) onedit(update.state.sliceDoc());
				})
			]
		});
		let disposed = false;
		void language().then((extension) => {
			if (extension && !disposed) view.dispatch({ effects: StateEffect.appendConfig.of(extension) });
		}).catch(() => { /* The editor remains available as plain text. */ });
		return () => {
			disposed = true;
			view.destroy();
		};
	});
</script>

<div class="editor" bind:this={element}></div>
