import { $, api, notice, problem, start } from './app.js';

await start({ roles: ['superadmin'] });
const open = $('#open');

function show(registration) {
  open.checked = registration;
  $('#open-hint').textContent = registration
    ? 'The login page links to a form for new accounts. They start without a location, so only superadmins see them until you give them one.'
    : 'Only people with an invite link can create an account.';
}

// The switch works at once, so it goes back if saving fails
open.addEventListener('change', async () => {
  const wanted = open.checked;
  open.disabled = true;
  try {
    await api('/api/v1/admin/settings', 'PATCH', { registration: wanted });
    show(wanted);
    notice(wanted ? 'Anyone can create an account now' : 'New accounts now need an invite');
  } catch (error) {
    show(!wanted);
    problem(error.message);
  }
  open.disabled = false;
  open.focus();
});

try {
  show((await api('/auth/options')).registration);
  open.disabled = false;
} catch (error) {
  problem(error.message);
}
