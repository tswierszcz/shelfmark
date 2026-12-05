import type { ReactNode } from "react";
import { Nav } from "./nav";

// Authenticated pages share the same width so navigation never shifts with the route.
export function AppShell({ children }: { children: ReactNode }) {
  return <main className="mx-auto w-full max-w-5xl px-4 py-6 sm:px-6 [&_input]:max-w-full [&_select]:max-w-full [&_textarea]:max-w-full">
    <Nav />
    {children}
  </main>;
}
