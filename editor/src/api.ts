import type { Layout, LayoutInfo, Meta } from "./types";

// Writes carry a header the daemon insists on. A page on another site can't
// send it to localhost, which is what keeps this API closed to the web.
async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: { "Content-Type": "application/json", "X-Morphpad-Editor": "1", ...(init?.headers ?? {}) },
  });
  if (!res.ok) throw new Error((await res.text()).trim() || res.statusText);
  return (res.status === 204 ? undefined : await res.json()) as T;
}

export const api = {
  meta: () => call<Meta>("api/meta"),
  icons: () => call<string[]>("api/icons"),
  list: () => call<LayoutInfo[]>("api/layouts"),
  get: (file: string) => call<Layout>(`api/layouts/${file}`),
  save: (file: string, layout: Layout) => call<void>(`api/layouts/${file}`, { method: "PUT", body: JSON.stringify(layout) }),
  create: (layout: Layout) => call<LayoutInfo>("api/layouts", { method: "POST", body: JSON.stringify(layout) }),
  remove: (file: string) => call<void>(`api/layouts/${file}`, { method: "DELETE" }),
};
