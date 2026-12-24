import { $, api, APP_NAME, brand, mark, onSubmit, passwordFields } from './app.js';

document.title = `${document.title} · ${APP_NAME}`;
$('.poster').append(mark('giant'), brand());
passwordFields();

sessionStorage.removeItem('role'); // Someone else may log in now
const login = $('#login');
const register = $('#register');
const { registration } = await api('/auth/options').catch(() => ({ registration: false }));

if (login) {
  $('#invite').hidden = !registration;
  onSubmit(login, async (values) => {
    await api('/auth/login', 'POST', values);
    location.replace('/index.html');
  });
}

if (register) {
  // Invite links end in #token
  const token = location.hash.slice(1);
  const invite = token && await api('/auth/invite', 'POST', { token }).catch((error) => {
    $('#closed').textContent = error.status === 404 ? 'This invite link has been used, cancelled or has expired. Ask for a new one.' : error.message;
  });
  if (invite) {
    register.email.value = invite.email;
    register.email.readOnly = true;
    $('#email-hint').hidden = false;
  }
  register.hidden = token ? !invite : !registration;
  $('#closed').hidden = !register.hidden;
  onSubmit(register, async ({ username, email, password }) => {
    if (invite) await api('/auth/invite/accept', 'POST', { token, username, password });
    else await api('/auth/register', 'POST', { username, email, password });
    await api('/auth/login', 'POST', { username, password });
    location.replace('/index.html');
  });
  // Pasting another link into the same tab does not load the page again
  addEventListener('hashchange', () => location.reload());
}
