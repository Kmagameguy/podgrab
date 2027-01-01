import { $, api, onPage, toast } from './ui.js';

onPage('#settings', (form) => {
  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    try {
      // Unchecked boxes are left out of the params, which the server interprets as false.
      await api('POST', '/settings', new URLSearchParams(new FormData(form)));
      toast('Settings saved successfully.', 'success');
      document.documentElement.dataset.theme = form.elements.darkMode.checked ? 'dark' : 'light';
    } catch (error) {
      toast(error.message, 'error');
    }
  });
});
