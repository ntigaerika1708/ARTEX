const TOKEN_KEY = "artex_token";
const COOKIE_MAX_AGE = 7 * 24 * 60 * 60; // 7 days (seconds)

// The built-in account keeps its original name: the backend stores it in the
// users table, the JWT subject and the audit rows. Renaming that identifier
// would break sign-in, so the console shows ACCOUNT_DISPLAY_NAME instead.
export const ACCOUNT_USERNAME = "ARTEX";
export const ACCOUNT_DISPLAY_NAME = "AegisStrike";

// displayAccountName is the name shown for a signed-in user. Only the built-in
// account is renamed on screen; any other account keeps the name it signed in with.
export function displayAccountName(username: string): string {
  return username === ACCOUNT_USERNAME ? ACCOUNT_DISPLAY_NAME : username;
}

export interface CurrentUser {
  id: string;
  name: string;
  username: string;
  email: string;
  avatar: string;
  role: string;
}

// clearTokenCookie expires the route-guard cookie with the same attributes
// setToken uses, so every path that ends a session leaves no cookie behind.
function clearTokenCookie(): void {
  const secure = window.location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `${TOKEN_KEY}=; path=/; max-age=0; SameSite=Lax${secure}`;
}

// clearSession ends the session after the API answered 401: it drops the
// stored token and the route-guard cookie and sends the browser to /login.
export function clearSession(): void {
  if (typeof window === "undefined") return;
  localStorage.removeItem(TOKEN_KEY);
  clearTokenCookie();
  window.location.href = "/login";
}

export const auth = {
  getToken(): string | null {
    if (typeof window === "undefined") return null;
    // Mock demo: no real login; return a fake token so the route guard allows going straight into the main UI.
    return localStorage.getItem(TOKEN_KEY) ?? (process.env.NEXT_PUBLIC_MOCK === "1" ? "mock-demo" : null);
  },

  setToken(token: string): void {
    localStorage.setItem(TOKEN_KEY, token);
    // Also write a cookie for the Next.js route guard (src/proxy.ts), which only
    // checks that it is present. It holds a marker, not the token: the API takes
    // the session from the Authorization header only, and a cookie the browser
    // sends on its own must not carry a credential.
    const secure = window.location.protocol === "https:" ? "; Secure" : "";
    document.cookie = `${TOKEN_KEY}=1; path=/; max-age=${COOKIE_MAX_AGE}; SameSite=Lax${secure}`;
  },

  clearToken(): void {
    localStorage.removeItem(TOKEN_KEY);
    clearTokenCookie();
  },

  // Parse the current user from the JWT payload's sub field; display only, no signature verification.
  getCurrentUser(): CurrentUser | null {
    const token = this.getToken();
    if (!token) return null;
    try {
      const parts = token.split(".");
      if (parts.length !== 3) return null;
      // base64url → base64
      const payload = JSON.parse(atob(parts[1].replace(/-/g, "+").replace(/_/g, "/")));
      const username: string = payload.sub ?? ACCOUNT_USERNAME;
      return { id: "1", name: displayAccountName(username), username, email: "", avatar: "", role: "operator" };
    } catch {
      return null;
    }
  },
};
