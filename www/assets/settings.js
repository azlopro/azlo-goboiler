import { $, api, jump, notice, onSubmit, passwordFields, start } from './app.js';

const user = await start();
passwordFields();

const profile = $('#profile');
profile.username.value = user.username;
profile.email.value = user.email;
onSubmit(profile, async (values) => {
  await api('/api/v1/profile', 'PUT', values);
  notice('Your profile is saved');
});

const password = $('#password');
$('#account').value = user.username; // For password managers
onSubmit(password, async (values) => {
  await api('/api/v1/password', 'PUT', values);
  password.reset();
  notice('Your password is changed, and your other devices are logged out');
});
jump();
