import { createRoot } from "react-dom/client";
import { QueryClientProvider, QueryClient } from "@tanstack/react-query";
import type { AccountSessionContext } from "@features/accounts";
import { AmadeusWindow } from "@features/amadeus/Window";
import {
  AmadeusPageContext,
  createPageBridge,
} from "@features/amadeus/PageContext";
import "@fpl/theme/studio.css";

document.documentElement.dataset.theme = matchMedia(
  "(prefers-color-scheme: dark)",
).matches
  ? "dark"
  : "light";
const root = createRoot(document.getElementById("app")!);
const queryClient = new QueryClient();
function show(id: string, writable: boolean) {
  const bridge = createPageBridge(id, () => {});
  const session = {
    me: { user: { id }, permission_keys: writable ? ["content.write"] : [] },
  } as AccountSessionContext;
  root.render(
    <QueryClientProvider client={queryClient}>
      <AmadeusPageContext.Provider value={bridge}>
        <AmadeusWindow standalone session={session} />
      </AmadeusPageContext.Provider>
    </QueryClientProvider>,
  );
}
window.addEventListener("switch-account", () => show("B", false));
show("A", true);
