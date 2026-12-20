// Blocking, same-origin script so the saved palette applies before first paint.
try {
	if (localStorage.getItem('oppsai-theme') === 'light') document.documentElement.dataset.theme = 'light';
} catch { /* Use the default palette when storage is blocked. */ }
