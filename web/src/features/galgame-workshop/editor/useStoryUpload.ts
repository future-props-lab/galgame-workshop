import { useLayoutEffect, useRef, useState } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useProjectAction } from "@fpl/project-library/management";
import { useAccountId } from "@platform/auth/AccountAccess";
import { uploadFailureMessage, rejectedUpload } from "../api/assetUpload";
import { galgameQueryKeys, invalidateGalgameAssetQueries } from "../queryKeys";

// Leaving a panel retires its bindings. The editor may still be showing
// the asset catalog, so refresh only for the same, live story cache entry.
export function captureCatalogRefresh(client: QueryClient, projectId: string) {
  const cache = client.getQueryCache();
  const story = cache.find({
    queryKey: galgameQueryKeys.story(projectId),
    exact: true,
  });
  return () => {
    if (story?.isActive() && cache.get(story.queryHash) === story)
      void invalidateGalgameAssetQueries(client, projectId);
  };
}

// Bind against the latest committed story while the original target is still
// selected. Leaving a target retires the attempt, even after returning to it.
export function useStoryUpload<Input, Result>(
  projectId: string,
  target: readonly unknown[],
  options: {
    mutationFn: (input: Input) => Promise<Result>;
    onSuccess: (result: Result, input: Input) => void;
    onError: (message: string) => void;
    validate?: (input: Input) => string | undefined;
  },
) {
  const client = useQueryClient();
  const [error, setError] = useState("");
  const binding = useRef({ target, options, version: 0 });
  useLayoutEffect(() => {
    const prior = binding.current;
    const changed =
      prior.target.length !== target.length ||
      target.some((key, i) => !Object.is(key, prior.target[i]));
    if (changed) setError("");
    binding.current = {
      target,
      options,
      version: prior.version + Number(changed),
    };
  });
  const action = useProjectAction(
    { owner: useAccountId(), queryKey: galgameQueryKeys.story(projectId) },
    {
      mutationFn: async ({ input }: { input: Input; version: number }) => {
        const refresh = captureCatalogRefresh(client, projectId);
        try {
          const result = await options.mutationFn(input);
          refresh();
          return result;
        } catch (error) {
          if (!rejectedUpload(error)) refresh();
          throw error;
        }
      },
      onSuccess: (result, { input, version }) => {
        if (binding.current.version === version)
          binding.current.options.onSuccess(result, input);
      },
      onError: (error, { version }) => {
        if (binding.current.version === version) {
          const message = uploadFailureMessage(error, "素材上传失败。");
          setError(message);
          binding.current.options.onError(message);
        }
      },
    },
  );
  return {
    error,
    isPending: action.isPending,
    mutate(input: Input) {
      setError("");
      const message = options.validate?.(input);
      if (message) return options.onError(message);
      action.mutate({ input, version: binding.current.version });
    },
  };
}
