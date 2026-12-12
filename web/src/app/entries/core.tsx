import { brandAsset, localBrandEnabled } from "@platform/programAsset";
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
  brandAsset,
  assetPrefix: "/core-assets",
  localBrand: localBrandEnabled,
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
