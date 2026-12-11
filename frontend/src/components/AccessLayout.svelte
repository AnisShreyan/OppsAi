<script lang="ts">
  import { Moon, Sun } from '@lucide/svelte'
  import type { Snippet } from 'svelte'
  import Brand from './Brand.svelte'
  import Button from './ui/Button.svelte'

  let { theme, toggleTheme, children }: {
    theme: string; toggleTheme: () => void; children: Snippet
  } = $props()
</script>

<div class="access-shell">
  <header class="access-header">
    <Brand />
    <Button variant="ghost" class="icon-button" onclick={toggleTheme} aria-label={theme === 'dark' ? 'Use light theme' : 'Use dark theme'}>
      {#if theme === 'dark'}<Sun size={17} aria-hidden="true" />{:else}<Moon size={17} aria-hidden="true" />{/if}
    </Button>
  </header>
  <main class="access-main">{@render children()}</main>
  <footer class="access-footer">Your server. Your AI. Your infrastructure.</footer>
</div>
