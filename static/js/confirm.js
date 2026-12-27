/* Ask before a form that cannot be undone. Its button is disabled in the page
   and enabled here, so it cannot be pressed when this script did not load. */
document.querySelectorAll('form[data-confirm]').forEach(function (form) {
  form.addEventListener('submit', function (e) {
    if (!confirm(form.dataset.confirm)) e.preventDefault();
  });
  form.querySelector('button').disabled = false;
});
