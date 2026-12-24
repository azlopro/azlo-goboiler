// Shared by every page: name, menu, API calls and small helpers.
import { settingsSearch } from './search.js';

export const APP_NAME = 'Azlo';

// How dates and numbers look, and the clock they follow. The name of the time zone
// includes summer time, so everyone sees the same time wherever they are.
export const LOCALE = 'en-GB';
export const TIME_ZONE = 'Europe/Copenhagen';

// The names shown for the roles in the API's models/user.go
export const ROLES = { user: 'User', admin: 'Admin', superadmin: 'Superadmin' };

// Items with roles are shown only to users who have one of them. The API checks
// the role on every request, so hiding a link is for convenience, not security.
const MENU = [
  { href: '/index.html', text: 'Home', icon: 'home' },
  { href: '/settings.html', text: 'Settings', icon: 'settings' },
];

// The side menu on the settings pages
const SETTINGS = [
  { href: '/settings.html', text: 'Account', icon: 'account' },
  { href: '/users.html', text: 'Users', icon: 'users', roles: ['admin', 'superadmin'] },
  { href: '/locations.html', text: 'Locations', icon: 'places', roles: ['superadmin'] },
  { href: '/signup.html', text: 'Sign-up', icon: 'access', roles: ['superadmin'] },
  { href: '/activity.html', text: 'Activity', icon: 'activity', roles: ['superadmin'] },
];

export const $ = (selector, root = document) => root.querySelector(selector);

// el('a', { href: '/' }, 'Home') builds an element. Text is never read as HTML.
export function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

// ahead starts a request before its answer is needed, so requests do not wait for
// each other. Await the result as usual: errors are thrown there.
export function ahead(path) {
  const answer = api(path);
  answer.catch(() => {}); // Not an unhandled error if the page is left first
  return answer;
}

export async function api(path, method = 'GET', body) {
  let response;
  try {
    response = await fetch(path, {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body && JSON.stringify(body),
    });
  } catch {
    throw new Error('No connection to the server. Try again in a moment.');
  }
  // Errors from outside the API, such as a 502, are not JSON
  const isJSON = (response.headers.get('content-type') || '').includes('application/json');
  const json = isJSON ? await response.json() : {};
  if (response.ok && isJSON) return json.data;
  const error = new Error(sentence(json.error || `The server gave an unexpected answer (${response.status}).`));
  error.status = response.status;
  throw error;
}

function sentence(text) {
  const clean = text.replace(/^validation failed: /, '').replaceAll('; ', '. ');
  return clean[0].toUpperCase() + clean.slice(1);
}

// icon draws one of the shapes in icons.svg. With 'tile' it gets a square in the
// colour of what it stands for: users, places or access.
export function icon(name, className = '') {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', `icon ${className} is-${name}`);
  svg.setAttribute('aria-hidden', 'true');
  const use = document.createElementNS(svg.namespaceURI, 'use');
  use.setAttribute('href', `/assets/icons.svg#${name}`);
  svg.append(use);
  return svg;
}

export const roleBadge = (role) => el('span', { className: `badge ${role}` }, icon(role), ROLES[role]);
export const placeBadge = (name) => el('span', { className: 'badge place' }, icon('places'), name);
export const noPlace = () => el('span', { className: 'badge wait' }, icon('warning'), 'No location');

export function mark(className = 'mark') {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '4 4 24 24');
  svg.setAttribute('class', className);
  svg.setAttribute('aria-hidden', 'true');
  const path = document.createElementNS(svg.namespaceURI, 'path');
  path.setAttribute('d', 'M4 28A12 12 0 0 1 16 16v12zM16 4h12v12H16zM28 22a6 6 0 1 1-12 0 6 6 0 0 1 12 0z');
  svg.append(path);
  return svg;
}

export const brand = () => el('a', { className: 'brand', href: '/index.html' }, mark(), APP_NAME);

// What the menu was last drawn for. Only a hint: the API decides what a user may see.
export const lastRole = () => sessionStorage.getItem('role');

// start loads the logged-in user and draws the menu. Without a valid session it
// goes to the login page, and pages that need a role go to the start page.
export async function start({ roles } = {}) {
  document.title = `${document.title} · ${APP_NAME}`;
  // Draw the menu before the server has answered, so it does not flash on each
  // page. The role is only remembered for that, and is checked again below.
  const drawn = lastRole();
  if (drawn) draw(drawn);
  let user;
  try {
    user = await api('/api/v1/profile');
  } catch (error) {
    if (error.status !== 401) {
      problem(error.message);
      throw error;
    }
    await leave();
    return new Promise(() => {}); // The page is being replaced
  }
  if (roles && !roles.includes(user.role)) {
    location.replace('/index.html');
    return new Promise(() => {});
  }
  if (user.role !== drawn) draw(user.role);
  sessionStorage.setItem('role', user.role);
  return user;
}

function draw(role) {
  const page = location.pathname === '/' ? '/index.html' : location.pathname;
  const links = (items) => items.filter((item) => !item.roles || item.roles.includes(role)).map((item) => {
    const link = el('a', { href: item.href }, icon(item.icon, items === SETTINGS ? 'tile' : ''), item.text);
    if (item.href === page) link.setAttribute('aria-current', 'page');
    return link;
  });
  const nav = el('nav', { ariaLabel: 'Main' }, ...links(MENU));
  const side = $('.side');
  if (side) {
    side.replaceChildren(...links(SETTINGS));
    $('.find')?.remove();
    $('.band').append(settingsSearch([...side.children].map((a) => a.pathname), role !== 'user'));
    side.hidden = side.children.length < 2;
    if (page !== '/settings.html') $('[href="/settings.html"]', nav).setAttribute('aria-current', 'true');
  }
  $('.bar').replaceChildren(brand(), nav, el('button', { type: 'button', className: 'link', onclick: leave }, icon('logout'), 'Log out'));
}

// jump goes to the part of the page named after # in the address. Call it when the
// page is ready. Only elements marked data-jump can be opened this way.
export function jump() {
  const go = () => {
    const target = document.getElementById(location.hash.slice(1));
    if (!target || !('jump' in target.dataset)) return;
    history.replaceState(null, '', location.pathname + location.search); // So the same link works again
    if (target.tagName === 'BUTTON') target.click();
    else {
      target.scrollIntoView({ block: 'center' });
      $('input:not([hidden])', target).focus();
    }
  };
  addEventListener('hashchange', go);
  go();
}

// The server also clears the cookie, which scripts cannot reach
async function leave() {
  sessionStorage.removeItem('role');
  await api('/auth/logout', 'POST').catch(() => {});
  location.replace('/login.html');
}

// notice tells that something worked, and goes away by itself.
let hideNotice;
export function notice(text) {
  const box = $('#notice') || document.body.appendChild(el('div', { id: 'notice', role: 'status' }));
  box.replaceChildren(text);
  clearTimeout(hideNotice);
  hideNotice = setTimeout(() => box.replaceChildren(), 5000);
}

// problem tells that something failed, and stays until it is closed.
export function problem(text) {
  notice(text);
  clearTimeout(hideNotice);
  $('#notice').append(el('button', { type: 'button', onclick: () => $('#notice').replaceChildren() }, 'Close'));
}

// ask opens a dialog and resolves to true if the user presses the main button.
export function ask(title, text, action, cancel = 'Cancel') {
  const dialog = el('dialog', { ariaLabel: title });
  const form = el('form', { method: 'dialog' }, el('h2', {}, title), el('p', {}, text),
    el('div', { className: 'actions' }, el('button', { className: 'button quiet', value: 'no' }, cancel),
      el('button', { className: 'button', value: 'yes' }, action)));
  dialog.append(form);
  document.body.append(dialog);
  dialog.showModal();
  return new Promise((done) => {
    dialog.addEventListener('close', () => { dialog.remove(); done(dialog.returnValue === 'yes'); });
  });
}

// Buttons marked data-close close their dialog
for (const button of document.querySelectorAll('[data-close]')) {
  button.addEventListener('click', () => button.closest('dialog').close());
}

// onSubmit runs send() with the form values, and shows any error in the form.
export function onSubmit(form, send) {
  const message = $('.message', form);
  const button = $('[type=submit]', form);
  form.addEventListener('input', () => { message.textContent = ''; });
  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    message.textContent = '';
    button.disabled = true;
    try {
      await send(Object.fromEntries(new FormData(form)));
    } catch (error) {
      message.textContent = error.message;
    } finally {
      button.disabled = false;
    }
  });
}

// passwordFields adds a Show button to password inputs, and a live list of
// rules to those marked data-rules. The API enforces the same rules.
const RULES = [
  ['8 characters', (p) => p.length >= 8],
  ['Lowercase letter', (p) => /\p{Ll}/u.test(p)],
  ['Uppercase letter', (p) => /\p{Lu}/u.test(p)],
  ['Number', (p) => /\p{N}/u.test(p)],
  ['Symbol', (p) => /[\p{P}\p{S}]/u.test(p)],
];
export function passwordFields() {
  for (const input of document.querySelectorAll('input[type=password]')) {
    const box = el('div', { className: 'secret' });
    input.replaceWith(box);
    const toggle = el('button', { type: 'button', ariaLabel: 'Show password' }, 'Show');
    toggle.addEventListener('click', () => {
      const show = input.type === 'password';
      input.type = show ? 'text' : 'password';
      toggle.textContent = show ? 'Hide' : 'Show';
      toggle.ariaLabel = `${toggle.textContent} password`;
    });
    box.append(input, toggle);
    if (!('rules' in input.dataset)) continue;
    const items = RULES.map(([text]) => el('li', {}, text));
    box.after(el('ul', { className: 'rules', ariaLabel: 'The password needs' }, ...items));
    const check = () => RULES.forEach(([, met], i) => items[i].classList.toggle('met', met(input.value)));
    input.addEventListener('input', check);
    input.form.addEventListener('reset', () => setTimeout(check));
  }
}

const dateFormat = new Intl.DateTimeFormat(LOCALE, { timeZone: TIME_ZONE, day: 'numeric', month: 'short', year: 'numeric' });
const timeFormat = new Intl.DateTimeFormat(LOCALE, { timeZone: TIME_ZONE, day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
export const date = (value) => dateFormat.format(new Date(value));
export const time = (value) => (value ? timeFormat.format(new Date(value)) : 'Never');
