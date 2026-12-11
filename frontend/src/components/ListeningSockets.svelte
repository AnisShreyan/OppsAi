<script lang="ts">
  import { ChevronRight, Radio } from '@lucide/svelte'
  import { api, APIError, type ListeningSocket } from '$lib/api'
  import Button from './ui/Button.svelte'

  let { onLogout }: { onLogout: (notice?: string) => void } = $props()
  let listeners = $state<ListeningSocket[]>()
  let requested = $state(false)
  let pending = $state(false)
  let error = $state('')

  const familyLabels = { ipv4: 'IPv4', ipv6: 'IPv6', dualStack: 'IPv4 / IPv6' } as const

  async function refresh() {
    if (pending) return
    requested = true
    pending = true
    error = ''
    try {
      listeners = (await api.listeners()).listeners
    } catch (cause) {
      if (cause instanceof APIError && cause.status === 401) {
        onLogout('Your session ended. Sign in to continue.')
      } else {
        error = cause instanceof Error ? cause.message : 'Listening socket information is unavailable.'
      }
    } finally {
      pending = false
    }
  }
</script>

<details class="panel inventory-panel" ontoggle={(event) => {
  if (event.currentTarget.open && !requested) void refresh()
}}>
  <summary id="listener-inventory-title">
    <span><Radio size={17} aria-hidden="true" /> Listening sockets</span>
    <ChevronRight class="inventory-chevron" size={16} aria-hidden="true" />
  </summary>
  <div class="inventory-toolbar">
    <Button disabled={pending} onclick={refresh}>Refresh sockets</Button>
  </div>
  {#if error}<p class="alert inventory-message" role="alert">{error}</p>{/if}
  {#if pending && !listeners}
    <p class="inventory-message muted" role="status">Loading TCP listeners…</p>
  {:else if listeners?.length === 0}
    <p class="inventory-message muted">No TCP listeners reported.</p>
  {:else if listeners}
    <table class="listener-table" aria-labelledby="listener-inventory-title" aria-busy={pending}>
      <thead><tr>
        <th scope="col">TCP port</th><th scope="col">Local address</th><th scope="col">Address family</th>
      </tr></thead>
      <tbody>
        {#each listeners as listener}
          <tr>
            <th scope="row">{listener.port}</th>
            <td class="interface-addresses">{listener.address}</td>
            <td>{familyLabels[listener.family]}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</details>
