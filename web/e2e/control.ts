import { expect } from "@playwright/test";

// The control endpoint tests/browser serves beside the instance: what a
// spec does to the world outside the browser, through the same binary a
// person would run.

const control = process.env.HORIZON_CONTROL_URL ?? "";

async function call(path: string, body: unknown = {}): Promise<unknown> {
  expect(control, "HORIZON_CONTROL_URL names the control endpoint").not.toBe("");
  const res = await fetch(control + path, { method: "POST", body: JSON.stringify(body), headers: { "Content-Type": "application/json" } });
  const text = await res.text();
  expect(res.ok, `${path}: ${text}`).toBe(true);
  return text ? (JSON.parse(text) as unknown) : null;
}

/** reset gives the spec a fresh instance, empty or with the demo seeded. */
export async function reset(opts: { demo?: boolean } = {}): Promise<void> {
  await call("/reset", { demo: opts.demo ?? false });
}

export interface CLIResult {
  status: number;
  stdout: string;
  stderr: string;
}

/** horizon runs the CLI against the instance, as a person would. */
export async function horizon(...args: string[]): Promise<CLIResult> {
  return horizonWith("", ...args);
}

/** horizonWith runs the CLI with stdin, for a request given as --file -. */
export async function horizonWith(stdin: string, ...args: string[]): Promise<CLIResult> {
  const out = (await call("/cli", { args, stdin })) as CLIResult;
  expect(out.status, `horizon ${args.join(" ")}: ${out.stderr}`).toBe(0);
  return out;
}

/** stopServer stops the service; startServer starts it again. */
export async function stopServer(): Promise<void> {
  await call("/stop");
}

export async function startServer(): Promise<void> {
  await call("/start");
}
