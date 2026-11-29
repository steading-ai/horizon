import { useId } from "react";

// Form controls that carry their own label and the server's error for the
// field, tied together for assistive technology (docs/ux.md §7).

interface FieldProps {
  label: string;
  error?: string | undefined;
  hint?: string;
}

function Help({ id, error, hint }: { id: string; error?: string | undefined; hint?: string | undefined }) {
  return (
    <>
      {hint ? (
        <p id={`${id}-hint`} className="field-hint">
          {hint}
        </p>
      ) : null}
      {error ? (
        <p id={`${id}-error`} className="error-text">
          {error}
        </p>
      ) : null}
    </>
  );
}

function described(id: string, error?: string, hint?: string): string | undefined {
  const ids = [hint ? `${id}-hint` : "", error ? `${id}-error` : ""].filter(Boolean).join(" ");
  return ids || undefined;
}

export function TextField({
  label,
  error,
  hint,
  value,
  onChange,
  type = "text",
  required = false,
}: FieldProps & { value: string; onChange: (v: string) => void; type?: string; required?: boolean }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>
        {label}
        {required ? <span className="muted"> (required)</span> : null}
      </label>
      <input
        id={id}
        className="input"
        type={type}
        value={value}
        aria-invalid={error ? true : undefined}
        aria-describedby={described(id, error, hint)}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      />
      <Help id={id} error={error} hint={hint} />
    </div>
  );
}

export function TextArea({
  label,
  error,
  hint,
  value,
  onChange,
  required = false,
  rows = 3,
}: FieldProps & { value: string; onChange: (v: string) => void; required?: boolean; rows?: number }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>
        {label}
        {required ? <span className="muted"> (required)</span> : null}
      </label>
      <textarea
        id={id}
        className="input"
        rows={rows}
        value={value}
        aria-invalid={error ? true : undefined}
        aria-describedby={described(id, error, hint)}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      />
      <Help id={id} error={error} hint={hint} />
    </div>
  );
}

export function Select<T extends string | number>({
  label,
  error,
  hint,
  value,
  options,
  onChange,
}: FieldProps & { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <select
        id={id}
        className="input"
        value={String(value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={described(id, error, hint)}
        onChange={(e) => {
          const found = options.find((o) => String(o.value) === e.target.value);
          if (found) onChange(found.value);
        }}
      >
        {options.map((o) => (
          <option key={String(o.value)} value={String(o.value)}>
            {o.label}
          </option>
        ))}
      </select>
      <Help id={id} error={error} hint={hint} />
    </div>
  );
}

/**
 * ListEditor edits a list of rows: each rendered by row, with a remove
 * button, and an add button that appends an empty one.
 */
export function ListEditor<T>({
  label,
  error,
  hint,
  items,
  onChange,
  empty,
  row,
  addLabel,
  rowError,
}: FieldProps & {
  items: T[];
  onChange: (items: T[]) => void;
  empty: () => T;
  row: (item: T, set: (item: T) => void, index: number, invalid: boolean) => React.ReactNode;
  addLabel: string;
  /** rowError is the error a row carries, if any. */
  rowError?: (index: number) => string | undefined;
}) {
  const id = useId();
  return (
    <fieldset className="list-field" aria-describedby={described(id, error, hint)}>
      <legend>{label}</legend>
      {hint ? (
        <p id={`${id}-hint`} className="field-hint">
          {hint}
        </p>
      ) : null}
      {items.length === 0 ? <p className="muted">None.</p> : null}
      {items.map((item, i) => {
        const problem = rowError?.(i);
        return (
        <div className="list-row" key={i} aria-describedby={problem ? `${id}-row-${i}` : undefined}>
          {row(
            item,
            (next) => {
              onChange(items.map((x, j) => (j === i ? next : x)));
            },
            i,
            problem !== undefined,
          )}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onChange(items.filter((_, j) => j !== i));
            }}
          >
            Remove<span className="visually-hidden"> {label.toLowerCase()} {i + 1}</span>
          </button>
          {problem ? (
            <p id={`${id}-row-${i}`} className="error-text row-error">
              {problem}
            </p>
          ) : null}
        </div>
        );
      })}
      <button
        type="button"
        className="button"
        onClick={() => {
          onChange([...items, empty()]);
        }}
      >
        {addLabel}
      </button>
      <Help id={id} error={error} />
    </fieldset>
  );
}
