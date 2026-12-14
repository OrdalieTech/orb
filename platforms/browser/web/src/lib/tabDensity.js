// The outer flex row needs the sum of the pane floors, including both borders
// and the active group's fixed 24px unsplit button. Titles can give up the rest.
export function splitTabMinimums(tabs, active) {
  const panes = tabs.map(tab => 64 + (tab.ask ? 28 : 0) + (tab.kind === "file" ? 6 : 0) + (tab.dirty ? 10 : 0));
  const group = panes.reduce((sum, width) => sum + width, 2 + (active ? 24 : 0));
  return { panes, group };
}
