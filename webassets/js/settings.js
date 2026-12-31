import { $, api, toast } from './ui.js';

const form = $('#settings');
if (form) {
  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    try {
      // Unchecked boxes are left out of the params, which the server interprets as false.
      await api('POST', '/settings', new URLSearchParams(new FormData(form)));
      toast('Settings saved successfully.', 'success');
      const dark = form.elements.darkMode.checked ? 'dark' : 'light';
      if (document.documentElement.dataset.theme !== dark) location.reload();
    } catch (error) {
      toast(error.message, 'error');
    }
  });
}
