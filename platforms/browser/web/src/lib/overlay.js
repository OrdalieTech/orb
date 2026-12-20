// Small popovers (the sidebar's grid menu) close on Escape before the app's own Escape does
// anything else, such as stopping the running turn or leaving the conversation.
const held = [];

export function holdEscape(close) {
  held.push(close);
  return () => {
    const i = held.indexOf(close);
    if (i >= 0) held.splice(i, 1);
  };
}

export function closeHeld() {
  const close = held.pop();
  if (!close) return false;
  close();
  return true;
}
