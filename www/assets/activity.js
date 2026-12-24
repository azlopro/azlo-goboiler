import { $, ahead, api, el, icon, problem, ROLES, start, time } from './app.js';

const LOG = '/api/v1/admin/activity';
const first = ahead(LOG);
await start({ roles: ['superadmin'] });

const list = $('.log');
const more = $('#more');
const b = (text) => el('strong', {}, text);
const names = (places) => places.join(', ');
const role = (value) => ROLES[value] ?? value;

// One sentence for each action in the API's repository/activity_repo.go, after
// the name of the person who did it. a.target is the user it was done to.
const SENTENCES = {
  registered: () => ['account', 'created an account'],
  login: () => ['account', 'logged in'],
  password_changed: () => ['password', 'changed their password'],
  profile_changed: (a) => ['account', `changed their ${a.details.fields.join(' and ')}`],
  role_changed: (a) => ['access', 'changed ', b(a.target), ` from ${role(a.details.from)} to ${role(a.details.to)}`],
  deactivated: (a) => ['locked', 'stopped ', b(a.target), ' from logging in'],
  reactivated: (a) => ['users', 'let ', b(a.target), ' log in again'],
  locations_changed: (a) => {
    const { added, removed } = a.details;
    return ['places', ...(added ? ['added ', b(a.target), ` to ${names(added)}`] : []), added && removed ? ' and ' : '',
      ...(removed ? ['removed ', added ? 'them' : b(a.target), ` from ${names(removed)}`] : [])];
  },
  location_created: (a) => ['places', 'added the location ', b(a.details.name)],
  location_renamed: (a) => ['places', 'renamed the location ', b(a.details.from), ' to ', b(a.details.to)],
  location_deleted: (a) => ['places', 'deleted the location ', b(a.details.name)],
  invite_created: (a) => ['users', `made an invite for a new ${role(a.details.role)}`],
  invite_cancelled: (a) => ['users', `cancelled an invite for a new ${role(a.details.role)}`],
  invite_accepted: (a) => ['users', `created an account as ${role(a.details.role)}, invited by `, b(a.target)],
  registration_opened: () => ['access', 'let anyone create an account'],
  registration_closed: () => ['access', 'closed sign-up, so new accounts need an invite'],
};

function line(entry) {
  const [shape, ...sentence] = SENTENCES[entry.action]?.(entry) ?? ['activity', entry.action.replaceAll('_', ' ')];
  return el('li', {}, icon(shape, 'tile'),
    el('p', {}, b(entry.actor ?? 'The command line'), ' ', ...sentence),
    el('time', { className: 'muted time', dateTime: entry.at }, time(entry.at)));
}

let oldest;
function show(answer) {
  list.append(...answer.activity.map(line));
  oldest = answer.activity.at(-1)?.id ?? oldest;
  list.hidden = !list.children.length;
  $('#loading').hidden = !list.hidden;
  $('#loading').textContent = 'Nothing has happened yet.';
  $('.pager').hidden = !answer.more;
}

more.addEventListener('click', async () => {
  more.disabled = true;
  const next = list.children.length;
  try {
    show(await api(`${LOG}?before=${oldest}`));
    list.children[next].tabIndex = -1; // Keyboard users go on from the first new line
    list.children[next].focus();
  } catch (error) {
    problem(error.message);
  }
  more.disabled = false;
});

try {
  show(await first);
} catch (error) {
  $('#loading').textContent = 'The activity could not be loaded. Reload the page to try again.';
  problem(error.message);
}
