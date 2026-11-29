import { useNavigate } from "@tanstack/react-router";
import { useMemo, useRef, useState } from "react";

import { ChevronIcon, CollapseIcon } from "../components/icons";
import type { AreaEntry } from "../gen/horizon/v1/service_pb";
import { scopeOf, searchFor, type Scope } from "../lib/scope";
import { useAreas } from "./areas";
import { useShellSearch } from "./search";

/** Node is one area in the drawer's tree. */
interface Node {
  id: string;
  name: string;
  children: Node[];
}

/** treeOf builds the tree from the list, which arrives in tree order. */
export function treeOf(entries: AreaEntry[]): Node[] {
  const roots: Node[] = [];
  const byId = new Map<string, Node>();
  for (const e of entries) {
    if (!e.area) continue;
    const node: Node = { id: e.area.id, name: e.area.name, children: [] };
    byId.set(node.id, node);
    const parent = e.area.parentId ? byId.get(e.area.parentId) : undefined;
    (parent ? parent.children : roots).push(node);
  }
  return roots;
}

/** An item is a focusable row of the tree: Global, Unassigned, or an area. */
interface Item {
  key: string;
  scope: Scope;
  label: string;
  level: number;
  node?: Node;
  parentKey?: string;
}

/**
 * AreaDrawer is the area tree, with Global and Unassigned above it. It is a
 * tree widget that works by keyboard alone: the arrows move and open and
 * close, Home and End jump, and Enter or Space selects (docs/ux.md §7,
 * https://www.w3.org/WAI/ARIA/apg/patterns/treeview/).
 */
export function AreaDrawer({ onCollapse, onSelect }: { onCollapse: () => void; onSelect: () => void }) {
  const search = useShellSearch();
  const navigate = useNavigate();
  const scope = scopeOf(search);
  const areas = useAreas();
  const roots = useMemo(() => treeOf(areas.entries ?? []), [areas.entries]);
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const [focusKey, setFocusKey] = useState<string | null>(null);
  const refs = useRef(new Map<string, HTMLLIElement>());

  const descendants = scope.kind === "area" ? scope.descendants : search.descendants === true;
  const items = useMemo(() => {
    const out: Item[] = [
      { key: "global", scope: { kind: "global" }, label: "Global", level: 1 },
      { key: "unassigned", scope: { kind: "unassigned" }, label: "Unassigned", level: 1 },
    ];
    const walk = (nodes: Node[], level: number, parentKey?: string) => {
      for (const n of nodes) {
        out.push({ key: n.id, scope: { kind: "area", areaId: n.id, descendants }, label: n.name, level, node: n, ...(parentKey ? { parentKey } : {}) });
        if (n.children.length > 0 && !closed.has(n.id)) walk(n.children, level + 1, n.id);
      }
    };
    walk(roots, 1);
    return out;
  }, [roots, closed, descendants]);

  const selectedKey = scope.kind === "area" ? scope.areaId : scope.kind;
  // One item always takes Tab: the focused one, else the selected one, else
  // the first, so a scope the tree does not list never strands the keyboard.
  const tabKey = items.some((i) => i.key === focusKey) ? focusKey : items.some((i) => i.key === selectedKey) ? selectedKey : items[0]?.key;

  const select = (item: Item) => {
    void navigate({ to: ".", search: (prev) => searchFor(item.scope, prev) });
    onSelect();
  };
  const focus = (key: string) => {
    setFocusKey(key);
    refs.current.get(key)?.focus();
  };
  const toggle = (id: string, open: boolean) => {
    setClosed((prev) => {
      const next = new Set(prev);
      if (open) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const onKeyDown = (e: React.KeyboardEvent, item: Item, index: number) => {
    const hasChildren = (item.node?.children.length ?? 0) > 0;
    const open = hasChildren && item.node ? !closed.has(item.node.id) : false;
    let handled = true;
    switch (e.key) {
      case "ArrowDown": {
        const next = items[index + 1];
        if (next) focus(next.key);
        break;
      }
      case "ArrowUp": {
        const prev = items[index - 1];
        if (prev) focus(prev.key);
        break;
      }
      case "ArrowRight":
        if (hasChildren && item.node) {
          if (!open) toggle(item.node.id, true);
          else {
            const child = item.node.children[0];
            if (child) focus(child.id);
          }
        }
        break;
      case "ArrowLeft":
        if (hasChildren && open && item.node) toggle(item.node.id, false);
        else if (item.parentKey) focus(item.parentKey);
        break;
      case "Home": {
        const first = items[0];
        if (first) focus(first.key);
        break;
      }
      case "End": {
        const last = items.at(-1);
        if (last) focus(last.key);
        break;
      }
      case "Enter":
      case " ":
        select(item);
        break;
      default:
        handled = false;
    }
    if (handled) e.preventDefault();
  };

  return (
    <nav className="drawer" aria-label="Areas">
      <div className="drawer-head">
        <h2 id="areas-heading">Scope</h2>
        <button type="button" className="icon-button" onClick={onCollapse} aria-label="Collapse the area drawer" title="Collapse the area drawer">
          <CollapseIcon />
        </button>
      </div>
      <ul className="tree" role="tree" aria-labelledby="areas-heading">
        {items.map((item, index) => {
          const hasChildren = (item.node?.children.length ?? 0) > 0;
          const open = hasChildren && item.node ? !closed.has(item.node.id) : undefined;
          return (
            <li
              key={item.key}
              ref={(el) => {
                if (el) refs.current.set(item.key, el);
                else refs.current.delete(item.key);
              }}
              role="treeitem"
              aria-level={item.level}
              aria-selected={item.key === selectedKey}
              aria-expanded={open}
              tabIndex={item.key === tabKey ? 0 : -1}
              onKeyDown={(e) => { onKeyDown(e, item, index); }}
              onFocus={() => { setFocusKey(item.key); }}
            >
              <div className="tree-row" style={{ paddingLeft: 8 + (item.level - 1) * 16 }} onClick={() => { select(item); }}>
                <span
                  className="tree-toggle"
                  onClick={(e) => {
                    if (hasChildren && item.node) {
                      e.stopPropagation();
                      toggle(item.node.id, !open);
                    }
                  }}
                >
                  {hasChildren ? <ChevronIcon open={open === true} /> : null}
                </span>
                <span>{item.label}</span>
              </div>
              {item.key === "unassigned" ? <div className="tree-separator" role="presentation" /> : null}
            </li>
          );
        })}
      </ul>
      {areas.isPending ? <p className="tree-note muted">Loading areas…</p> : null}
      {areas.complete && areas.entries?.length === 0 ? <p className="tree-note muted">No areas yet.</p> : null}
      {areas.entries && !areas.complete ? <p className="tree-note muted">Loading more areas…</p> : null}
    </nav>
  );
}
