import { useEffect, useLayoutEffect, useRef, type RefObject } from "react";

/** A click older than this did not open the record now shown. */
const anchorLife = 1000;

/**
 * useKeptPlace returns the canvas's ref, and keeps a link clicked in the
 * canvas where it was on screen when the record it opens appears beside
 * the view: the panel takes room from the canvas, its text rewraps, and
 * without this the row a person chose would slide away from under them
 * (docs/ux.md §4).
 */
export function useKeptPlace(record: string | undefined): RefObject<HTMLDivElement | null> {
  const canvas = useRef<HTMLDivElement>(null);
  const anchor = useRef<{ el: Element; top: number; at: number } | null>(null);

  useEffect(() => {
    const c = canvas.current;
    if (!c) return;
    const onClick = (e: MouseEvent) => {
      const link = e.target instanceof Element ? e.target.closest("a") : null;
      if (link && c.contains(link)) anchor.current = { el: link, top: link.getBoundingClientRect().top, at: performance.now() };
    };
    c.addEventListener("click", onClick, true);
    return () => {
      c.removeEventListener("click", onClick, true);
    };
  }, []);

  useLayoutEffect(() => {
    const a = anchor.current;
    anchor.current = null;
    const c = canvas.current;
    if (!a || !c || !a.el.isConnected || performance.now() - a.at > anchorLife) return;
    c.scrollBy({ top: a.el.getBoundingClientRect().top - a.top });
  }, [record]);

  return canvas;
}
