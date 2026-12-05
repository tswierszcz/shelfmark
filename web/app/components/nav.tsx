import { useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import { useAuth, type Me } from "../lib/auth";
import { Button } from "./button";
import { Logo } from "./logo";

const LINKS: { to: string; label: string; roles: Me["role"][] }[] = [
  { to: "/dashboard", label: "Dashboard", roles: ["admin", "architect", "viewer"] },
  { to: "/catalog", label: "Catalog", roles: ["admin"] },
  { to: "/public-catalog", label: "Knowledge", roles: ["admin", "architect", "viewer"] },
  { to: "/dependency-track", label: "Dependency-Track", roles: ["admin", "architect"] },
  { to: "/users", label: "Users", roles: ["admin"] },
  { to: "/organization", label: "Organization", roles: ["architect", "viewer"] },
  { to: "/redundancy", label: "Redundancy", roles: ["architect", "viewer"] },
];

export function Nav() {
  const { me, logout } = useAuth();
  const location = useLocation();
  const navigate = useNavigate();
  const [logoutError, setLogoutError] = useState(false);

  async function handleLogout() {
    setLogoutError(false);
    try {
      await logout();
      navigate("/login");
    } catch {
      setLogoutError(true);
    }
  }

  const links = LINKS.filter((link) => me && link.roles.includes(me.role));

  return (
    <nav aria-label="Main navigation" className="mb-8 space-y-4 border-b border-rule pb-4">
      <div className="flex items-center justify-between gap-2 sm:gap-4">
        <Link to="/dashboard" aria-label="Dashboard" className="shrink-0">
          <Logo />
        </Link>
        <div className="flex min-w-0 items-center justify-end gap-3 text-sm text-ink-dim">
          <span className="hidden min-w-0 max-w-64 truncate sm:block" title={me?.email}>{me?.email}</span>
          <Button type="button" variant="secondary" onClick={handleLogout} className="shrink-0 whitespace-nowrap px-3 py-1.5 text-sm">Log out</Button>
        </div>
      </div>
      {logoutError && <p role="alert" className="text-sm text-destructive">Log out failed.</p>}
      <div className="flex flex-wrap items-center gap-1">
        {links.map((link) => {
          const active = location.pathname === link.to;
          return (
            <Link key={link.to} to={link.to} aria-current={active ? "page" : undefined}
              className={`whitespace-nowrap rounded-full px-3 py-1.5 text-sm font-medium ${active ? "bg-accent text-bg" : "text-ink-dim hover:text-ink"}`}>
              {link.label}
            </Link>
          );
        })}
      </div>
    </nav>
  );
}
