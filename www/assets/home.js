import { $, ahead, api, date, el, icon, lastRole, LOCALE, noPlace, placeBadge, roleBadge, start, time } from './app.js';

const OVERVIEW = '/api/v1/admin/overview';
const overview = ['admin', 'superadmin'].includes(lastRole()) && ahead(OVERVIEW);
const user = await start();
$('h1').textContent = `Hi, ${user.username}`;

const facts = {
  Username: user.username,
  Email: user.email,
  Role: [roleBadge(user.role)],
  Locations: user.locations.length ? user.locations.map((l) => placeBadge(l.name)) : user.role === 'superadmin' ? 'All' : [noPlace()],
  'Member since': date(user.created_at),
  'Last login': time(user.last_login),
};
for (const [name, value] of Object.entries(facts)) $('#account').append(el('dt', {}, name), el('dd', {}, ...[value].flat()));

if (user.role !== 'user') {
  const { total, recent, admins, locations, signups } = await (overview || api(OVERVIEW));
  const figures = [[total, total === 1 ? 'User' : 'Users', 'users'], [recent, 'Logged in this week', 'week'], [admins, admins === 1 ? 'Admin' : 'Admins', 'admin'],
    [locations, locations === 1 ? 'Location' : 'Locations', 'places']];
  $('.band').append(el('dl', { className: 'figures' },
    ...figures.map(([value, name, shape]) => el('div', {}, el('dt', {}, icon(shape), name), el('dd', {}, value.toLocaleString(LOCALE))))));
  drawSignups(signups);
}

function drawSignups(days) {
  // The top of the scale is an even number, so the middle is a whole one
  const top = Math.max(2, 2 * Math.ceil(Math.max(...days.map((d) => d.count)) / 2));
  const sum = days.reduce((n, d) => n + d.count, 0);
  // The day is already right, so it must not be moved to another time zone
  const label = (day) => new Date(`${day}T00:00Z`).toLocaleDateString(LOCALE, { timeZone: 'UTC', day: 'numeric', month: 'short' });
  const users = (n) => `${n} new ${n === 1 ? 'user' : 'users'}`;
  const total = `${users(sum)} in 30 days`;
  const readout = $('#readout');
  readout.textContent = total;

  const bars = el('div', { className: 'bars', role: 'img', ariaLabel: `${total}. ${days.filter((d) => d.count).map((d) => `${label(d.day)}: ${d.count}`).join(', ')}` });
  for (const { day, count } of days) {
    const bar = el('i');
    bar.style.height = `${(100 * count) / top}%`;
    const slot = el('span', {}, bar);
    slot.addEventListener('pointerenter', () => { readout.textContent = `${label(day)}: ${users(count)}`; });
    bars.append(slot);
  }
  bars.addEventListener('pointerleave', () => { readout.textContent = total; });
  $('#chart').append(
    el('div', { className: 'scale' }, ...[top, top / 2, 0].map((n) => el('span', {}, String(n)))),
    bars,
    el('div', { className: 'days' }, ...[days[0], days[15], days.at(-1)].map((d) => el('span', {}, label(d.day)))),
  );
  $('#signups').hidden = false;
}
