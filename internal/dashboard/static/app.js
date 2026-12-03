// Fragment tokens never reach HTTP logs or referrers. Remove before login.
(() => {
  const params = new URLSearchParams(location.hash.slice(1));
  const token = params.get('token');
  if (token) {
    history.replaceState(null, '', location.pathname);
    fetch('/login', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ token }) })
      .then(response => { if (response.ok) location.replace('/'); else throw new Error('Local dashboard token was rejected.'); })
      .catch(error => { const output = document.getElementById('login-error'); if (output) output.textContent = error.message; });
    return;
  }
  if (!document.body.dataset.dashboard) return;

  async function refresh() {
    if (!document.hidden) {
      try {
        const target = new URL(location.href);
        target.searchParams.delete('notice');
        const response = await fetch(target.pathname + target.search, {cache: 'no-store', signal: AbortSignal.timeout(10000)});
        if (response.ok) {
          const latest = new DOMParser().parseFromString(await response.text(), 'text/html');
          for (const region of document.querySelectorAll('[data-live]')) {
            if (region.contains(document.activeElement) || region.querySelector('details[open], select:valid[required]')) continue;
            const replacement = latest.getElementById(region.id);
            if (replacement && region.innerHTML !== replacement.innerHTML) region.replaceWith(replacement);
          }
        }
      } catch {
        // A transient local connection issue leaves the current view available.
      }
    }
    setTimeout(refresh, 10000);
  }
  setTimeout(refresh, 10000);
})();
