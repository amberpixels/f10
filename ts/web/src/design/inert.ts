/** memory is a browser's storage that ends with the page. */
function memory(): Storage {
  const held = new Map<string, string>();
  return {
    get length() {
      return held.size;
    },
    clear: () => held.clear(),
    getItem: (k) => held.get(k) ?? null,
    key: (i) => [...held.keys()][i] ?? null,
    removeItem: (k) => void held.delete(k),
    setItem: (k, v) => void held.set(k, String(v)),
  };
}

/** Quiet asks nobody and shows nothing. */
class Quiet {
  static permission = "default";
  static requestPermission = async () => "default";
}

/**
 * inert puts stand-ins in place of what the stylebook shares with the
 * dashboard, being of one origin: the storages, which hold the session and the
 * project a new tab opens on, and notifications. Without it a sample's project
 * would be the one opened next. It runs before any module of the app loads.
 */
export function inert(win: object = window) {
  const put = (name: string, value: unknown) => Object.defineProperty(win, name, { configurable: true, value });
  put("localStorage", memory());
  put("sessionStorage", memory());
  put("Notification", Quiet);
}
