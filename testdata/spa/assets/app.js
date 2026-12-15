// A tiny client side router, like the router of a built SPA.
(function () {
  // Read at boot, before any user action: this is where an app reads its
  // auth tokens.
  const token = localStorage.getItem('token');
  document.getElementById('user').textContent = token ? 'Logged in as ' + token : 'Guest';

  const titles = { '/': 'Home', '/products': 'Products', '/settings': 'Settings' };
  function render() {
    const t = titles[location.pathname] || 'Not found';
    document.getElementById('main').innerHTML = '<h1>' + t + '</h1>';
    document.title = 'SPA - ' + t;
  }
  document.addEventListener('click', (e) => {
    const a = e.target.closest('a[data-link]');
    if (!a) return;
    e.preventDefault();
    history.pushState({}, '', a.getAttribute('href'));
    render();
  });
  window.addEventListener('popstate', render);
  render();

  fetch('/api/hello').then((r) => r.text()).then((t) => {
    document.getElementById('api').textContent = 'API: ' + t;
  });

  document.getElementById('logout').onclick = () => {
    localStorage.clear();
    document.getElementById('user').textContent = 'Guest';
  };
  document.getElementById('err').onclick = () => console.error('boom', 42);
  document.getElementById('throw').onclick = () => setTimeout(() => { throw new Error('kaboom'); });
})();
