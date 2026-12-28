// Mirrors the Go structs. Fields the editor doesn't show (live, contexts' extras) are
// carried through untouched, so saving never drops something written by hand.
export type Step = Record<string, unknown>;

export interface Key {
  label: string;
  sub?: string;
  tone?: "" | "accent" | "warn" | "dim";
  icon?: string;
  color?: string;
  do: Step | Step[];
  hold?: Step | Step[];
  confirm?: boolean;
  live?: Record<string, unknown>;
}

export interface Context {
  title?: string;
  url?: string;
  name?: string;
  keys: (Key | null)[];
  use?: string[];
}

export interface Layout {
  default?: boolean;
  bundle?: string;
  bundles?: string[];
  url?: string;
  title?: string;
  name: string;
  icon?: string;
  keys: (Key | null)[];
  contexts?: Context[];
  use?: string[];
}

export interface LayoutInfo {
  file: string;
  name: string;
  icon: string;
  kind: "default" | "app" | "web" | "window" | "folder";
  match: string;
  keys: number;
  problem?: string;
}

export interface Meta {
  cols: number;
  rows: number;
  theme: "dark" | "light";
  maxKeys: number;
  layouts: string[];
  folders: string[];
  providers: string[];
  focus: { bundle: string; title: string; url: string; app: string };
}

export const asSteps = (s: Step | Step[] | undefined): Step[] => (s == null ? [] : Array.isArray(s) ? s : [s]);
