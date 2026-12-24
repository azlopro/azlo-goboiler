import { $, ahead, api, ask, date, el, icon, jump, noPlace, notice, onSubmit, placeBadge, problem, roleBadge, ROLES, start, time } from './app.js';

const search = $('#search');
const asked = new URLSearchParams(location.search);
search.value = asked.get('q') ?? '';
let page = 1;
const query = (at) => `/api/v1/admin/users?${new URLSearchParams({ q: search.value, location: at, page, limit: 20 })}`;

const askedPlace = asked.get('location') ?? '';
const loading = ahead('/api/v1/admin/locations');
let first = ahead(query(askedPlace));
const me = await start({ roles: ['admin', 'superadmin'] });
const USERS = '/api/v1/admin/users';
const INVITES = '/api/v1/admin/invites';
const superadmin = me.role === 'superadmin';
const locations = await loading;

const HINTS = {
  user: 'Sees only their own account.',
  admin: 'Manages the users at the locations you tick below.',
  superadmin: 'Manages all users, roles and locations.',
};

const place = $('#location');
place.append(...locations.map((l) => el('option', { value: l.id }, l.name)));
const homeless = el('option', { value: 'none' }, 'No location yet');
if (superadmin) place.append(homeless);
place.value = askedPlace;
if (place.selectedIndex < 0) {
  place.value = '';
  first = null; // Asked for a location that is not there
}

let latest = 0;

async function load() {
  const request = ++latest;
  let data;
  try {
    const answer = first ?? api(query(place.value));
    first = null;
    data = await answer;
  } catch (error) {
    problem(error.message);
    return;
  }
  if (request !== latest) return; // A newer search is on its way
  const { users, pagination } = data;
  $('tbody').replaceChildren(...users.map(row));
  $('table').hidden = users.length === 0;
  $('#none').hidden = users.length > 0;
  $('#none').textContent = superadmin || locations.length
    ? 'Nobody matches that.' : 'You do not have a location yet. Ask a superadmin to give you one.';
  $('#count').textContent = `${pagination.total_count} ${pagination.total_count === 1 ? 'user' : 'users'}`;
  $('.pager').hidden = pagination.total_pages < 2;
  $('#where').textContent = `Page ${pagination.page} of ${pagination.total_pages}`;
  $('#back').disabled = !pagination.has_prev;
  $('#next').disabled = !pagination.has_next;
}

// Users without a location are easy to forget, so the filter shows how many there are
async function countHomeless() {
  if (!superadmin) return;
  const { pagination } = await api(`${USERS}?location=none&limit=1`).catch(() => ({}));
  if (pagination) homeless.textContent = `No location yet (${pagination.total_count})`;
}

function row(user) {
  const cell = (label, ...content) => {
    const td = el('td', {}, ...content);
    if (label) td.dataset.label = label;
    return td;
  };
  const places = user.locations.map((l) => placeBadge(l.name));
  if (user.elsewhere) places.push(el('span', { className: 'badge' }, '+ others'));
  if (!places.length) places.push(user.role === 'superadmin' ? el('span', { className: 'muted' }, 'All') : noPlace());
  const actions = cell('');
  // Admins can change employees, but not each other
  if (superadmin || user.role === 'user') {
    actions.append(el('button', {
      type: 'button', className: 'button quiet small', ariaLabel: `Edit ${user.username}`, onclick: () => edit(user),
    }, icon('edit'), 'Edit'));
  }
  return el('tr', { className: user.is_active ? '' : 'off' },
    cell('', el('div', { className: 'who' }, el('span', { className: 'initial', ariaHidden: 'true' }, user.username[0].toUpperCase()),
      el('div', {}, el('strong', {}, user.username, user.id === me.id ? ' (you)' : ''), el('span', { className: 'muted' }, user.email),
        user.is_active ? '' : el('span', { className: 'badge bad' }, icon('locked'), 'Cannot log in')))),
    cell('', el('div', { className: 'badges' }, ...places)),
    cell('', roleBadge(user.role)),
    cell('Last login', el('span', { className: 'time' }, time(user.last_login))),
    actions);
}

// --- Editing ---

const dialog = $('#edit-dialog');
const role = $('#role');
const active = $('#active');
let editing;

function roleField(select) {
  select.append(...Object.entries(ROLES).map(([value, text]) => el('option', { value }, text)));
  select.addEventListener('change', () => { $(`#${select.id}-hint`).textContent = HINTS[select.value]; });
  $(`#${select.id}-field`).hidden = !superadmin; // Only superadmins choose roles
}
function setRole(select, value) {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}
function setPlaces(box, ids) {
  box.replaceChildren(...locations.map((l) => el('label', { className: 'check' },
    el('input', { type: 'checkbox', value: l.id, checked: ids.includes(l.id) }), l.name)));
  if (!locations.length) {
    box.append(superadmin ? el('a', { className: 'check', href: '/locations.html' }, 'Add the first location')
      : el('p', { className: 'check' }, 'You do not have a location yet'));
  }
}
const chosenPlaces = (box) => [...box.querySelectorAll('input:checked')].map((input) => input.value);

roleField(role);

function edit(user) {
  editing = user;
  $('#who').textContent = user.username;
  $('#about').textContent = user.email;
  $('.message', dialog).textContent = '';
  setRole(role, user.role);
  active.checked = user.is_active;
  active.disabled = !superadmin && Boolean(user.elsewhere);
  $('#elsewhere').hidden = !user.elsewhere;
  setPlaces($('#places'), user.locations.map((l) => l.id));
  dialog.showModal();
}

onSubmit($('#edit'), async () => {
  const ids = chosenPlaces($('#places'));
  const before = editing.locations.map((l) => l.id);
  const change = {};
  if (role.value !== editing.role) change.role = role.value;
  if (active.checked !== editing.is_active) change.is_active = active.checked;
  if (ids.length !== before.length || ids.some((id) => !before.includes(id))) change.location_ids = ids;
  if (Object.keys(change).length) {
    await api(`${USERS}/${editing.id}`, 'PATCH', change);
    if (editing.id === me.id) { location.reload(); return; }
    notice(`${editing.username} is updated`);
  }
  dialog.close();
  countHomeless();
  await load();
});

// --- Invites ---

const inviting = $('#invite-dialog');
const pending = $('#pending');
const inviteRole = $('#invite-role');
const link = $('#link');
roleField(inviteRole);

$('#invite').addEventListener('click', () => {
  $('#new-invite').reset();
  $('.message', inviting).textContent = '';
  setRole(inviteRole, 'user');
  // Start with the location in the filter, or the only one there is
  setPlaces($('#invite-places'), locations.length === 1 ? [locations[0].id] : [place.value]);
  inviting.showModal();
});

onSubmit($('#new-invite'), async () => {
  await createInvite($('#invite-email').value, inviteRole.value, chosenPlaces($('#invite-places')));
});

async function createInvite(email, inviteAs, ids) {
  const { token, expires_at: expires } = await api(INVITES, 'POST', { email, role: inviteAs, location_ids: ids });
  // Browsers never send the part after #, so the token stays out of server logs
  link.value = `${location.origin}/register.html#${token}`;
  $('#link-about').textContent = `Only for ${email}. It works once, until ${date(expires)}.`;
  $('#copy span').textContent = 'Copy link';
  inviting.close();
  $('#link-dialog').showModal();
  $('#copy').focus();
  await loadInvites();
}

$('#copy').addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(link.value);
    $('#copy span').textContent = 'Copied';
  } catch {
    link.select(); // Ready to copy by hand
  }
});
$('#link-dialog').addEventListener('close', () => { link.value = ''; });

async function loadInvites() {
  const invites = await api(INVITES).catch((error) => { problem(error.message); return []; });
  pending.hidden = invites.length === 0;
  $('summary', pending).replaceChildren(icon('pending'), `${invites.length} pending ${invites.length === 1 ? 'invite' : 'invites'}`);
  $('ul', pending).replaceChildren(...invites.map(inviteRow));
}

function inviteRow(invite) {
  const button = (text, shape, label, action) => el('button', {
    type: 'button', className: 'button quiet small', ariaLabel: `${label} ${invite.email}`,
    onclick: () => action().catch((error) => { problem(error.message); return loadInvites(); }),
  }, icon(shape), text);
  const places = invite.locations.length ? invite.locations.map((l) => placeBadge(l.name)) : [noPlace()];
  return el('li', {},
    el('div', {}, el('strong', {}, invite.email),
      el('span', { className: 'muted' }, `Works until ${date(invite.expires_at)}`),
      el('div', { className: 'badges' }, roleBadge(invite.role), ...places)),
    el('span', {},
      button('Cancel', 'close', 'Cancel the invite to', async () => {
        if (!await ask('Cancel this invite?', `The link sent to ${invite.email} stops working.`, 'Cancel invite', 'Keep it')) return;
        await api(`${INVITES}/${invite.id}`, 'DELETE');
        notice('The invite is cancelled');
        await loadInvites();
      }),
      button('New link', 'link', 'Make a new link for', async () => {
        if (!await ask('Make a new link?', `The old link for ${invite.email} stops working.`, 'Make new link')) return;
        await createInvite(invite.email, invite.role, invite.locations.map((l) => l.id));
      })));
}

const reload = () => { page = 1; load(); };
let typing;
search.addEventListener('input', () => {
  clearTimeout(typing);
  typing = setTimeout(reload, 250);
});
place.addEventListener('change', reload);
$('#back').addEventListener('click', () => { page--; load(); });
$('#next').addEventListener('click', () => { page++; load(); });
await Promise.all([load(), loadInvites(), countHomeless()]);
jump();
