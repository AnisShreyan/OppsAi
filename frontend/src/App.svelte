<script lang="ts">
  import { onMount } from 'svelte'
  import { api, APIError, type Session } from '$lib/api'
  import Brand from '$components/Brand.svelte'
  import Access from '$components/Access.svelte'
  import Button from '$components/ui/Button.svelte'
  import SetupWizard from '$components/SetupWizard.svelte'

  let page = $state<'loading' | 'setup' | 'login' | 'overview' | 'error'>('loading')
  let theme = $state<'dark' | 'light'>('dark')
  let session = $state<Session>()
  let notice = $state('')
  let error = $state('')
  let dashboard: Promise<typeof import('$components/Dashboard.svelte')> | undefined

  function loadDashboard() {
    return dashboard ??= import('$components/Dashboard.svelte')
  }

  function show(next: 'setup' | 'login' | 'overview') {
    page = next
    if (window.location.pathname !== `/${next}`) history.replaceState(null, '', `/${next}`)
  }

  async function load() {
    page = 'loading'
    session = undefined
    try {
      if ((await api.setupStatus()).required) {
        show('setup')
        return
      }
      try {
        session = await api.session()
        notice = ''
        show(session.setupComplete || !session.permissions.includes('setup:complete') ? 'overview' : 'setup')
      } catch (cause) {
        if (!(cause instanceof APIError) || cause.status !== 401) throw cause
        show('login')
      }
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Connection failed.'
      page = 'error'
    }
  }

  function signIn(message: string) {
    session = undefined
    notice = message
    show('login')
  }

  function openDashboard() {
    if (!session) return
    session = { ...session, setupComplete: true }
    show('overview')
  }

  function toggleTheme() {
    theme = theme === 'dark' ? 'light' : 'dark'
    localStorage.setItem('opps-theme', theme)
    document.documentElement.dataset.theme = theme
  }

  onMount(() => {
    const saved = localStorage.getItem('opps-theme')
    theme = saved === 'dark' || saved === 'light' ? saved :
      matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
    document.documentElement.dataset.theme = theme
    void load()
  })
</script>

<svelte:window onpopstate={load} />

{#if page === 'setup'}
  <SetupWizard {session} {theme} {toggleTheme} onSignIn={signIn} onOpenDashboard={openDashboard} />
{:else if page === 'login'}
  <Access {theme} {toggleTheme} {notice} onLogin={load} />
{:else if page === 'overview' && session}
  {#await loadDashboard()}
    <div class="access-main"><p role="status">Loading overview…</p></div>
  {:then { default: Dashboard }}
    <Dashboard username={session.username} canChangePassword={session.permissions.includes('password:change')}
      {theme} {toggleTheme} onLogout={(message = '') => { signIn(message) }} />
  {:catch}
    <main class="access-main">
      <section class="access-card">
        <h1>Could not load the overview</h1>
        <Button onclick={() => window.location.reload()}>Reload</Button>
      </section>
    </main>
  {/await}
{:else}
  <div class="access-shell">
    <header class="access-header"><Brand /></header>
    <main class="access-main">
      <section class="access-card">
        {#if page === 'loading'}
          <p role="status">Connecting to Opps AI…</p>
        {:else}
          <h1>Could not connect</h1>
          <p class="alert" role="alert">{error}</p>
          <Button onclick={load}>Retry connection</Button>
        {/if}
      </section>
    </main>
  </div>
{/if}
