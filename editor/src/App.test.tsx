import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import axe from "axe-core";
import { App } from "./App";
import { comboFromEvent } from "./components/StepList";

const layout = { bundle: "com.me.sketch", name: "Sketchy", keys: [
  { label: "export", sub: "cmd+shift+e", icon: "export", tone: "accent", do: { keys: "cmd+shift+e" }, hold: { type: "later" } },
  { label: "deploy", icon: "rocket", confirm: true, do: [{ ask: "Where?", choices: ["staging", "production"], as: "t" }, { if: "{{t}}", matches: "prod", then: [{ notify: "careful" }] }] },
] };
const routes: Record<string, unknown> = {
  "api/meta": { cols: 2, rows: 2, theme: "dark", maxKeys: 32, layouts: ["Desktop", "Sketchy"], folders: [], providers: ["claude", "openai"], focus: { bundle: "com.me.sketch", title: "Untitled", url: "", app: "Sketchy" } },
  "api/icons": ["export", "rocket", "command"],
  "api/layouts": [{ file: "sketchy.json", name: "Sketchy", icon: "", kind: "app", match: "com.me.sketch", keys: 2 }],
  "api/layouts/sketchy.json": layout,
};
let saved: unknown;

beforeEach(() => {
  saved = undefined;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "PUT") { saved = JSON.parse(String(init.body)); return new Response(null, { status: 204 }); }
    return new Response(JSON.stringify(routes[url]), { status: 200 });
  }));
});

test("edits a tile and saves the whole layout, keeping what it doesn't show", async () => {
  render(<App />);
  const label = await screen.findByLabelText("Label");
  expect(label).toHaveValue("export");
  expect(screen.getByRole("button", { name: /Save layout/ })).toBeDisabled();
  fireEvent.change(label, { target: { value: "ship it" } });
  fireEvent.click(screen.getByRole("button", { name: /Save layout/ }));
  await waitFor(() => expect(saved).toBeTruthy());
  const out = saved as typeof layout;
  expect(out.keys[0].label).toBe("ship it");
  expect(out.keys[0].hold).toEqual({ type: "later" });
  expect(out.keys[1]).toEqual(layout.keys[1]); // the if step and confirm survive untouched
  expect(await screen.findByRole("button", { name: /Layout saved/ })).toBeDisabled();
});

test("advanced steps are reachable as JSON", async () => {
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: "Tile 2: deploy" }));
  expect(await screen.findByLabelText("Step 2: advanced, as JSON")).toHaveValue(JSON.stringify((layout.keys[1].do as unknown[])[1], null, 2));
  expect(screen.getByLabelText("Choices, separated by commas")).toHaveValue("staging, production");
});

test("records shortcuts by physical key", () => {
  const ev = (code: string, mods: Partial<Record<"ctrlKey" | "altKey" | "metaKey" | "shiftKey", boolean>>) => ({ code, ctrlKey: false, altKey: false, metaKey: false, shiftKey: false, ...mods });
  expect(comboFromEvent(ev("KeyK", { metaKey: true, shiftKey: true }))).toBe("cmd+shift+k");
  expect(comboFromEvent(ev("BracketLeft", { metaKey: true, shiftKey: true }))).toBe("cmd+shift+[");
  expect(comboFromEvent(ev("F9", {}))).toBe("f9");
  expect(comboFromEvent(ev("ShiftLeft", { shiftKey: true }))).toBeNull();
});

test("has no accessibility violations axe can see", async () => {
  const { container } = render(<App />);
  await screen.findByLabelText("Label");
  const results = await axe.run(container, { rules: { "color-contrast": { enabled: false } } }); // jsdom can't compute colours
  expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.html).join(" | ")}`)).toEqual([]);
});
