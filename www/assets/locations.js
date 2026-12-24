import { $, api, ask, el, icon, jump, notice, onSubmit, problem, start } from './app.js';

await start({ roles: ['superadmin'] });
const PATH = '/api/v1/admin/locations';

async function load() {
  const locations = await api(PATH);
  $('tbody').replaceChildren(...locations.map(row));
  $('table').hidden = locations.length === 0;
  $('#none').hidden = locations.length > 0;
  $('#count').textContent = `${locations.length} ${locations.length === 1 ? 'location' : 'locations'}`;
}

function row(location) {
  const button = (text, shape, onclick) => el('button', {
    type: 'button', className: `button quiet small ${shape}`, ariaLabel: `${text} ${location.name}`, onclick,
  }, icon(shape), text);
  const actions = el('td', {});
  // Only empty locations can be deleted
  if (!location.users && !location.admins) actions.append(button('Delete', 'delete', () => remove(location)));
  actions.append(button('Rename', 'edit', () => rename(location)));
  const count = (label, shape, n) => {
    const td = el('td', { className: n ? '' : 'muted' }, icon(shape), String(n));
    td.dataset.label = label;
    return td;
  };
  return el('tr', {},
    el('td', {}, el('div', { className: 'who' }, icon('places', 'tile'), el('strong', {}, el('a', { href: `/users.html?location=${location.id}` }, location.name)))),
    count('Users', 'user', location.users), count('Admins', 'admin', location.admins), actions);
}

async function remove(location) {
  if (!await ask(`Delete ${location.name}?`, 'Nobody belongs to this location. This cannot be undone.', 'Delete')) return;
  try {
    await api(`${PATH}/${location.id}`, 'DELETE');
    notice(`${location.name} is deleted`);
  } catch (error) {
    problem(error.message);
  }
  await load();
}

const dialog = $('dialog');
let renaming;
function rename(location) {
  renaming = location;
  $('.message', dialog).textContent = '';
  $('#new-name').value = location.name;
  dialog.showModal();
}
onSubmit($('#rename'), async (values) => {
  await api(`${PATH}/${renaming.id}`, 'PATCH', values);
  dialog.close();
  await load();
});

const add = $('#add');
onSubmit(add, async (values) => {
  await api(PATH, 'POST', values);
  add.reset();
  await load();
});
await load();
jump();
