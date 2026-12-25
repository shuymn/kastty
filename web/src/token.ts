export const TOKEN_STORAGE_KEY = "kastty.token";

export interface TokenEnvironment {
  location: Pick<Location, "hash" | "pathname" | "search">;
  history: Pick<History, "replaceState">;
  // Accessing sessionStorage can throw when the browser blocks storage.
  storage: () => Pick<Storage, "getItem" | "setItem">;
}

export function resolveToken(env: TokenEnvironment): string | null {
  const fromHash = env.location.hash.slice(1);
  if (fromHash) {
    try {
      env.storage().setItem(TOKEN_STORAGE_KEY, fromHash);
    } catch {
      // The fragment still supplies the token when browser storage is blocked.
    }
    env.history.replaceState(null, "", env.location.pathname + env.location.search);
    return fromHash;
  }

  try {
    return env.storage().getItem(TOKEN_STORAGE_KEY) || null;
  } catch {
    return null;
  }
}
