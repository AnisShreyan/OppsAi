import type { Incident, InventoryItem, Service } from './api';

export function running(item: Service) {
	return ['active', 'running', 'listening'].includes(item.status);
}

export function issue(item: Service) {
	return ['failed', 'dead', 'exited', 'blocked', 'zombie', 'stopped'].includes(item.status);
}

export function processKeyFor(item: Service) {
	return encodeURIComponent(JSON.stringify([item.kind, item.name, item.kind === 'process' ? item.pid : null]));
}

// Inventory enriches a row, but only the management list can enable controls.
export function processes(services: Service[], inventory: InventoryItem[]) {
	const key = processKeyFor;
	const rows = new Map<string, InventoryItem>();
	for (const item of inventory) rows.set(key(item), { ...item, manageable: false });
	for (const service of services) {
		const id = key(service);
		rows.set(id, { ...rows.get(id), ...service, manageable: service.kind === 'systemd' && service.manageable === true });
	}
	const priority = (s: InventoryItem) => (issue(s) ? 0 : s.projectPath || s.ports?.length ? 1 : running(s) ? 2 : 3);
	return [...rows.values()].sort((a, b) => priority(a) - priority(b));
}

export function recoveryTarget(service: Service, incidents: Incident[]) {
	if (service.kind !== 'systemd' || !service.manageable || service.status !== 'failed') return;
	return incidents.find((i) => i.status === 'active' && i.service === service.name);
}
