import { lazy } from "react";
import { fileBrowser } from "@platform/fileBrowser";
import { createRoot } from "react-dom/client";
import { CoreWorkspace, configureCorePlatform } from "@fpl/core-ui";
import "@fpl/core-ui/style.css";
const ProductHome = lazy(
  () => import("@features/galgame-workshop/home/GalgameHome"),
);
configureCorePlatform({
  apiPrefix: "/v1/core",
  routePrefix: "/core",
  csrfCookie: "dsh_galgame_workshop_csrf",
  brandAsset: import.meta.env.VITE_FPL_LOCAL_BRAND === "1"
    ? "/brand/galgame-workshop-mark.png"
    : "/app-icon.svg",
  assetPrefix: "/core-assets",
  localBrand: import.meta.env.VITE_FPL_LOCAL_BRAND === "1",
  product: {
    application: "dsh-galgame-workshop",
    fileBrowser,
    name: "Galgame 工坊",
    projectsUrl: "/apps/galgame-workshop",
  },
});
createRoot(document.getElementById("root")!).render(
  <CoreWorkspace home={ProductHome} />,
);
