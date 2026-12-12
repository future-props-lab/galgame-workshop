import type { components } from "@generated/api";
import { fetchApiJson } from "@platform/api/client";

export type Catalog = components["schemas"]["ModelCatalogOut"];

// Workshop sessions read the embedded Core catalog via apphost.
export function getCatalog() {
  return fetchApiJson<Catalog>("/v1/core/model-providers");
}
