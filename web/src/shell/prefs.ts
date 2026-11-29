// Layout preferences stay in the browser (docs/ux.md §2): a browser that
// keeps nothing falls back to the default.

/** remembered is a stored on-or-off preference, or the fallback. */
export function remembered(key: string, fallback: boolean): boolean {
  try {
    const v = localStorage.getItem(key);
    return v === null ? fallback : v === "1";
  } catch {
    return fallback;
  }
}

/** remember stores an on-or-off preference. */
export function remember(key: string, value: boolean) {
  try {
    localStorage.setItem(key, value ? "1" : "0");
  } catch {
    // A browser that keeps nothing simply forgets the preference.
  }
}
