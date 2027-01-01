// A form is sent once however often its button is tapped: a second Undo would reverse the
// first. The buttons come back whenever the page does, such as on going back to it.
(() => {
  const disable = (disabled) => {
    for (const button of document.querySelectorAll('form button')) button.disabled = disabled;
  };
  document.addEventListener('submit', () => disable(true));
  addEventListener('pageshow', () => disable(false));
})();

// A Bill names a card only while its Payment Channel is a card. Without this the field always
// shows, and the server ignores it for the others.
(() => {
  const channel = document.getElementById('channel');
  if (!channel) return;
  const match = () => {
    document.getElementById('card-field').hidden = channel.value !== 'charged_to_card';
  };
  channel.addEventListener('change', match);
  addEventListener('pageshow', match);
})();
