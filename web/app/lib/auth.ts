import {
  createContext,
  createElement,
  useCallback,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";

export type Me = {
  email: string;
  role: "admin" | "architect" | "viewer";
};

export function useGoogleLoginEnabled(): boolean {
  const [enabled, setEnabled] = useState(false);
  useEffect(() => {
    let active = true;
    fetch("/api/auth/providers").then(async res => res.ok ? res.json() : null)
      .then(result => { if (active) setEnabled(result?.google_enabled === true); })
      .catch(() => { if (active) setEnabled(false); });
    return () => { active = false; };
  }, []);
  return enabled;
}

export async function login(email: string, password: string): Promise<Me> {
  const res = await fetch("/api/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  });

  if (!res.ok) {
    throw new Error("Login failed");
  }

  return (await res.json()) as Me;
}

export async function logout(): Promise<void> {
  const res = await fetch("/api/logout", { method: "POST" });

  if (!res.ok) {
    throw new Error("Logout failed");
  }
}

export async function me(): Promise<Me | null> {
  const res = await fetch("/api/me");

  if (res.status === 401) {
    return null;
  }

  if (!res.ok) {
    throw new Error("Failed to fetch current user");
  }

  return (await res.json()) as Me;
}

type AuthContextValue = {
  me: Me | null;
  loading: boolean;
  login: (email: string, password: string) => Promise<Me>;
  logout: () => Promise<void>;
};

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [currentUser, setCurrentUser] = useState<Me | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;

    me()
      .then((result) => {
        if (active) {
          setCurrentUser(result);
        }
      })
      .catch((err: unknown) => {
        // A failing /api/me (500, network) reads as "no session" for now; log
        // it so the rejection is not lost. See testing-frontend-harness
        // research.md open question 1.
        console.error("Failed to load the current user:", err);
      })
      .finally(() => {
        if (active) {
          setLoading(false);
        }
      });

    return () => {
      active = false;
    };
  }, []);

  const handleLogin = useCallback(async (email: string, password: string) => {
    const result = await login(email, password);
    setCurrentUser(result);
    return result;
  }, []);

  const handleLogout = useCallback(async () => {
    await logout();
    setCurrentUser(null);
  }, []);

  return createElement(
    AuthContext.Provider,
    {
      value: {
        me: currentUser,
        loading,
        login: handleLogin,
        logout: handleLogout,
      },
    },
    children,
  );
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);

  if (!context) {
    throw new Error("useAuth must be used within an AuthProvider");
  }

  return context;
}
