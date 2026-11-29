/** announcerId names the polite live region the shell renders. */
export const announcerId = "announcer";

/**
 * announce tells assistive technology what just happened, such as a save,
 * without moving focus (docs/ux.md §7).
 */
export function announce(message: string): void {
  const region = document.getElementById(announcerId);
  if (!region) return;
  region.textContent = "";
  // A change of text is what a live region announces; clearing first makes
  // the same message announce twice in a row.
  requestAnimationFrame(() => {
    region.textContent = message;
  });
}
