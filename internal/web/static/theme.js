// Loaded in <head>, so the theme is set before anything is painted. The system decides until
// someone uses the toggle; from then on their choice is remembered.
(() => {
  const dark = matchMedia('(prefers-color-scheme: dark)');
  const root = document.documentElement;
  const apply = () => {
    root.dataset.theme = localStorage?.getItem('theme') ?? (dark.matches ? 'dark' : 'light');
  };
  apply();
  dark.addEventListener('change', apply);
  document.addEventListener('click', (event) => {
    if (!event.target.closest('[data-theme-toggle]')) return;
    const next = root.dataset.theme === 'dark' ? 'light' : 'dark';
    localStorage?.setItem('theme', next);
    root.dataset.theme = next;
  });
})();
