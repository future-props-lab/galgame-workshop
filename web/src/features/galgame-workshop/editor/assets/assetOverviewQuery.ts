import { queryOptions } from "@tanstack/react-query";
import { getGalgameAssetOverview } from "@features/galgame-workshop/api";
import { galgameQueryKeys } from "@features/galgame-workshop/queryKeys";

export function assetOverviewQuery(projectId: string) {
  return queryOptions({
    queryKey: galgameQueryKeys.assetOverview(projectId),
    queryFn: () => getGalgameAssetOverview(projectId),
  });
}
