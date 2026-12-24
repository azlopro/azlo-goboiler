// The search field on the settings pages. It finds settings, and for admins
// also users and locations. The API returns only what the user may see.
import { $, api, el, icon } from './app.js';

// Words that people may search for, and where they lead. The part after # is
// the ID of the element to go to.
const ENTRIES = [
  { text: 'Username and email', words: 'account profile name login', href: '/settings.html#profile', icon: 'account' },
  { text: 'Change password', words: 'security devices log out', href: '/settings.html#password', icon: 'password' },
  { text: 'Users', words: 'people employees staff admins roles deactivate', href: '/users.html', icon: 'users' },
  { text: 'Invite someone', words: 'add new user employee link create account', href: '/users.html#invite', icon: 'users' },
  { text: 'Locations', words: 'places sites offices shops rename delete', href: '/locations.html', icon: 'places' },
  { text: 'Add a location', words: 'new create place site', href: '/locations.html#add', icon: 'places' },
  { text: 'Who can create an account', words: 'sign-up signup registration register open closed', href: '/signup.html', icon: 'access' },
  { text: 'Activity log', words: 'history events audit who did what changes logins', href: '/activity.html', icon: 'activity' },
];

export function settingsSearch(pages, admin) {
  const entries = ENTRIES.filter((entry) => pages.includes(entry.href.split('#')[0]));
  const input = el('input', {
    type: 'search', id: 'find', placeholder: admin ? 'Search settings, users, locations' : 'Search settings', autocomplete: 'off', maxLength: 100,
    ariaLabel: admin ? 'Search settings, users and locations' : 'Search settings',
  });
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);
  const results = el('div', { className: 'results', hidden: true });
  const count = el('p', { className: 'unseen', role: 'status' });
  const box = el('div', { className: 'find', role: 'search' }, icon('search'), input, el('kbd', { ariaHidden: 'true' }, mac ? '⌘ K' : 'Ctrl K'), results, count);
  let places; // Loaded once per page, at the first search
  let latest = 0;
  let typing;

  const close = () => { results.hidden = true; };
  const links = () => [...results.querySelectorAll('a')];

  function show(groups) {
    const found = groups.filter(([, items]) => items.length);
    results.replaceChildren(...found.flatMap(([title, items]) => [
      el('h2', {}, title),
      ...items.map((item) => el('a', { href: item.href, onclick: close }, icon(item.icon, 'tile'),
        el('span', {}, el('strong', {}, item.text), item.about ? el('span', { className: 'muted' }, item.about) : ''))),
    ]));
    const total = links().length;
    if (!total) results.append(el('p', {}, 'Nothing found. Try another word.'));
    count.textContent = `${total} ${total === 1 ? 'result' : 'results'}`;
    results.hidden = false;
  }

  async function search() {
    const request = ++latest;
    const text = input.value.trim().toLowerCase();
    if (!text) { close(); return; }
    // Each word typed must begin a word of the entry
    const settings = entries.filter((e) => {
      const words = `${e.text} ${e.words}`.toLowerCase().split(/[\s-]+/);
      return text.split(/[\s-]+/).every((typed) => words.some((word) => word.startsWith(typed)));
    }).slice(0, 5);
    if (!admin) { show([['Settings', settings]]); return; }
    try {
      const [{ users }, locations] = await Promise.all([
        api(`/api/v1/admin/users?${new URLSearchParams({ q: text, limit: 5 })}`), places ??= api('/api/v1/admin/locations')]);
      if (request !== latest) return; // A newer search is on its way
      show([
        ['Settings', settings],
        ['Users', users.map((u) => ({ text: u.username, about: u.email, icon: 'users', href: `/users.html?q=${encodeURIComponent(u.username)}` }))],
        ['Locations', locations.filter((l) => l.name.toLowerCase().includes(text)).slice(0, 5)
          .map((l) => ({ text: l.name, about: `${l.users} ${l.users === 1 ? 'user' : 'users'}`, icon: 'places', href: `/users.html?location=${l.id}` }))],
      ]);
    } catch (error) {
      places = undefined; // Try again next time
      if (request !== latest) return;
      show([['Settings', settings]]);
      results.append(el('p', { className: 'message' }, `Users and locations are missing. ${error.message}`));
    }
  }

  input.addEventListener('input', () => { clearTimeout(typing); typing = setTimeout(search, 200); });
  input.addEventListener('focus', () => { if (input.value && results.hidden) search(); });
  box.addEventListener('focusout', (event) => { if (!box.contains(event.relatedTarget)) close(); });
  box.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') { input.focus(); close(); return; }
    if (event.key === 'Enter' && event.target === input) { links()[0]?.click(); return; }
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (!step || results.hidden) return;
    event.preventDefault();
    const stops = [input, ...links()];
    stops[(stops.indexOf(document.activeElement) + step + stops.length) % stops.length].focus();
  });
  // Clicking a result must not close the list before the click arrives
  results.addEventListener('mousedown', (event) => event.preventDefault());
  document.addEventListener('keydown', (event) => {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k' && !$('dialog[open]')) {
      event.preventDefault();
      input.focus();
      input.select();
    }
  });
  return box;
}
