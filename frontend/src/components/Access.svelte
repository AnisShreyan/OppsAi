<script lang="ts">
  import { ArrowRight, KeyRound } from '@lucide/svelte'
  import AccessLayout from './AccessLayout.svelte'
  import Button from './ui/Button.svelte'
  import { api } from '$lib/api'

  let { notice, theme, toggleTheme, onLogin }: {
    notice: string; theme: string; toggleTheme: () => void; onLogin: () => void
  } = $props()

  let username = $state('')
  let password = $state('')
  let error = $state('')
  let pending = $state(false)

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (pending) return
    pending = true
    error = ''
    try {
      await api.login({ username, password })
      onLogin()
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'The request failed.'
    } finally {
      password = ''
      pending = false
    }
  }
</script>

<AccessLayout {theme} {toggleTheme}>
  <section class="access-card" aria-labelledby="access-title">
    <p class="eyebrow"><KeyRound size={14} aria-hidden="true" /> Local access</p>
    <h1 id="access-title">Sign in to Opps AI</h1>
    {#if notice}<p class="notice" role="status">{notice}</p>{/if}
    <form onsubmit={submit}>
      <label>Username<input required bind:value={username} pattern={/[A-Za-z0-9_\-]{3,32}/.source} autocomplete="username" autocapitalize="none" maxlength="32" /></label>
      <label>Password<input required bind:value={password} type="password" autocomplete="current-password" maxlength="256" /></label>
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      <Button type="submit" variant="primary" class="submit-button" disabled={pending}>
        {pending ? 'Submitting…' : 'Sign in'} <ArrowRight size={16} aria-hidden="true" />
      </Button>
    </form>
  </section>
</AccessLayout>
