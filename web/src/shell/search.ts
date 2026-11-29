import { useSearch } from "@tanstack/react-router";
import { useMemo } from "react";

import { parseSearch, type ShellSearch } from "../lib/scope";

/**
 * queryOf is the search view's query from a URL's search. A query of digits
 * arrives as a number, since the router parses JSON in a parameter.
 */
export function queryOf(raw: Record<string, unknown>): string | undefined {
  const q = raw.q;
  if (typeof q === "number") return String(q);
  return typeof q === "string" && q.trim() !== "" ? q.trim() : undefined;
}

/**
 * useShellSearch is the URL's shared parameters, validated: the router
 * hands a component the raw search, so everything reads it through this,
 * and an ID that is not one never reaches the API.
 */
export function useShellSearch(): ShellSearch & { q?: string } {
  const raw: Record<string, unknown> = useSearch({ strict: false });
  return useMemo(() => {
    const q = queryOf(raw);
    return { ...parseSearch(raw), ...(q ? { q } : {}) };
  }, [raw]);
}
