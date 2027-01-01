// A form is sent once however often its button is tapped: a second Undo would reverse the
// first. The buttons come back whenever the page does, such as on going back to it.
(() => {
  const disable = (disabled) => {
    for (const button of document.querySelectorAll('form button')) button.disabled = disabled;
  };
  document.addEventListener('submit', () => disable(true));
  addEventListener('pageshow', () => disable(false));
})();
