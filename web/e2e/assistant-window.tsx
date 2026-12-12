import { createRoot } from "react-dom/client";
import { QueryClientProvider, QueryClient } from "@tanstack/react-query";
import type { AccountSessionContext } from "@features/accounts";
import { AmadeusWindow } from "@features/amadeus/Window";
import { RuntimeAccessContext } from "@features/accounts/useRuntimeAccess";
import { AmadeusPageContext } from "@features/amadeus/PageContext";
import { createPageBridge } from "@features/amadeus/pageBridge";
import "@app/styles.css";

document.documentElement.dataset.theme = matchMedia(
  "(prefers-color-scheme: dark)",
).matches
  ? "dark"
  : "light";
const root = createRoot(document.getElementById("app")!);
const queryClient = new QueryClient();
function show(id: string, writable: boolean, local: boolean) {
  const bridge = createPageBridge(id, () => {});
  const session = {
    me: { user: { id }, permission_keys: writable ? ["content.write"] : [] },
  } as AccountSessionContext;
  root.render(
    <QueryClientProvider client={queryClient}>
      <RuntimeAccessContext.Provider value={local}>
        <AmadeusPageContext.Provider value={bridge}>
          <AmadeusWindow standalone session={session} />
        </AmadeusPageContext.Provider>
      </RuntimeAccessContext.Provider>
    </QueryClientProvider>,
  );
}
window.addEventListener("switch-account", () => show("B", false, false));
show("A", true, true);
