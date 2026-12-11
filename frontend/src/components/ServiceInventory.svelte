<script lang="ts">
  import { ChevronRight, Settings } from '@lucide/svelte'
  import { api, APIError, type SystemService } from '$lib/api'
  import ServiceDetail from './ServiceDetail.svelte'
  import Button from './ui/Button.svelte'

  let { onLogout }: { onLogout: (notice?: string) => void } = $props()
  let services = $state<SystemService[]>()
  let requested = $state(false)
  let pending = $state(false)
  let error = $state('')
  let unsupported = $state('')
  let selected = $state<string>()

  async function refresh() {
    if (pending) return
    requested = true
    pending = true
    error = ''
    try {
      services = (await api.services()).services
    } catch (cause) {
      if (cause instanceof APIError && cause.status === 401) {
        onLogout('Your session ended. Sign in to continue.')
      } else if (cause instanceof APIError && cause.code === 'services_unsupported') {
        unsupported = cause.message
      } else {
        error = cause instanceof Error ? cause.message : 'Service information is unavailable.'
      }
    } finally {
      pending = false
    }
  }
</script>

<details class="panel inventory-panel" ontoggle={(event) => {
  if (event.currentTarget.open && !requested) void refresh()
}}>
  <summary id="service-inventory-title">
    <span><Settings size={17} aria-hidden="true" /> Linux services</span>
    <ChevronRight class="inventory-chevron" size={16} aria-hidden="true" />
  </summary>
  {#if unsupported}
    <p class="inventory-message service-unavailable muted" role="status">{unsupported}</p>
  {:else}
    <div class="inventory-toolbar">
      <Button disabled={pending} onclick={refresh}>Refresh services</Button>
    </div>
    {#if error}<p class="alert inventory-message" role="alert">{error}</p>{/if}
    {#if pending && !services}
      <p class="inventory-message muted" role="status">Loading Linux services…</p>
    {:else if services?.length === 0}
      <p class="inventory-message muted">No systemd services reported.</p>
    {:else if services}
      <table class="service-table" aria-labelledby="service-inventory-title" aria-busy={pending}>
        <thead><tr>
          <th scope="col">Service</th><th scope="col">Runtime state</th><th scope="col">Unit file state</th>
        </tr></thead>
        <tbody>
          {#each services as service (service.name)}
            <tr>
              <th scope="row">
                <button type="button" class="service-name interface-addresses" aria-haspopup="dialog"
                  onclick={() => { selected = service.name }}>{service.name}</button>
                {#if service.description}<span class="service-detail muted">{service.description}</span>{/if}
              </th>
              <td>
                {#if service.activeState}
                  <span class:status-ok={service.activeState === 'active'} class:status-error={service.activeState === 'failed'}>
                    {service.activeState}
                  </span>
                  <span class="service-detail muted">{[service.loadState, service.subState].filter(Boolean).join(' · ')}</span>
                {:else}
                  <span class="muted">Unloaded</span>
                {/if}
              </td>
              <td>{service.unitFileState ?? '—'}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {/if}
</details>

{#if selected}
  <ServiceDetail name={selected} {onLogout} onClose={() => { selected = undefined }} />
{/if}
