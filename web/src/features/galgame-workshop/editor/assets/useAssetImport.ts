import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useProjectAction } from "@fpl/project-library/management";
import { useTransferProgress } from "@fpl/transfer/react";
import { rejectedUpload } from "@features/galgame-workshop/api/assetUpload";
import { useAccountId } from "@platform/auth/AccountAccess";
import {
  batchUploadGalgameProjectAssets,
  previewGalgameAssetImport,
  type GalgameAssetCategory,
} from "@features/galgame-workshop/api";
import {
  galgameQueryKeys,
  invalidateGalgameAssetQueries,
} from "@features/galgame-workshop/queryKeys";

export function useAssetImport(
  projectId: string,
  onNotice: (message: string) => void,
  onImported: (id: string) => void,
  onReview: () => void,
) {
  const { run, progress } = useTransferProgress();
  const client = useQueryClient();
  const scope = {
    owner: useAccountId(),
    queryKey: galgameQueryKeys.assetOverview(projectId),
  };
  const [importOpen, setOpen] = useState(false);
  const [importFiles, setFiles] = useState<File[]>([]);
  const [importCategory, setCategory] = useState<GalgameAssetCategory>("other");
  const [unconfirmed, setUnconfirmed] = useState(false);
  const [error, setError] = useState("");
  const importPreview = useMutation({
    mutationFn: () =>
      previewGalgameAssetImport(
        projectId,
        importFiles.map((file) => file.name),
        importCategory,
      ),
    retry: false,
  });

  function reset() {
    setError("");
    importPreview.reset();
  }
  function close() {
    reset();
    setOpen(false);
    setUnconfirmed(false);
    setFiles([]);
  }
  const refresh = () => invalidateGalgameAssetQueries(client, projectId);
  const upload = useProjectAction(scope, {
    mutationFn: async () => {
      setError("");
      const result = await run((onProgress) =>
        batchUploadGalgameProjectAssets(
          projectId,
          importFiles,
          importCategory,
          { onProgress },
        ),
      );
      return result.items;
    },
    onSuccess: (items) => {
      void refresh();
      close();
      onImported(items[0].id);
      onNotice(`已导入 ${items.length} 个资源。`);
    },
    onError: (error) => {
      if (rejectedUpload(error)) {
        setError(error.message);
      } else {
        setUnconfirmed(true);
      }
    },
  });
  const review = useProjectAction(scope, {
    mutationFn: async () => {
      setError("");
      await refresh();
      // invalidateQueries resolves even when the active query failed.
      const state = client.getQueryState(scope.queryKey);
      if (state?.status !== "success" || state.isInvalidated)
        throw new Error("资源总览暂时无法读取，请稍后再核对。");
    },
    onSuccess: () => {
      close();
      onReview();
      onNotice("请对照预览路径核对素材，只补充缺少的文件。");
    },
    onError: () => setError("资源总览暂时无法读取，请稍后再核对。"),
  });
  const locked = () => upload.running() || review.running();
  return {
    transferProgress: progress,
    importOpen,
    importFiles,
    importCategory,
    importPreview,
    unconfirmed,
    importError: error || importPreview.error?.message,
    setImportOpen(open: boolean) {
      if (locked()) return;
      if (open) setOpen(true);
      else {
        if (unconfirmed) void refresh();
        close();
      }
    },
    setImportFiles(files: File[]) {
      if (locked() || unconfirmed) return;
      reset();
      setFiles(files);
    },
    setImportCategory(category: GalgameAssetCategory) {
      if (locked() || unconfirmed) return;
      reset();
      setCategory(category);
    },
    importUpload: {
      isPending: upload.isPending,
      mutate() {
        if (
          importOpen &&
          !unconfirmed &&
          importFiles.length &&
          importPreview.data
        )
          upload.mutate();
      },
    },
    importReview: {
      isPending: review.isPending,
      mutate() {
        if (importOpen && unconfirmed) review.mutate();
      },
    },
  };
}
