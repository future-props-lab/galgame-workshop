import { useLayoutEffect, useRef, type ComponentProps } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { LibraryBrowser } from "@shared/ui/LibraryAttachmentPicker";
import { uploadGalgameProjectAsset } from "../api";
import { uploadFailureMessage } from "../api/assetUpload";
import { captureCatalogRefresh } from "./useStoryUpload";

type Select = NonNullable<ComponentProps<typeof LibraryBrowser>["onSelect"]>;
type Choice = { fileId: string; name: string };

// A keyed picker owns the target. Core aborts its signal on close or scope
// change. An issued upload can still finish, but cannot start another copy.
export function useStoryFileSelection(
  projectId: string,
  choose: (choices: Choice[]) => void,
): Select {
  const client = useQueryClient();
  const latest = useRef(choose);
  useLayoutEffect(() => {
    latest.current = choose;
  });

  return async (items, signal, readFile) => {
    const choices: Choice[] = [];
    const refresh = captureCatalogRefresh(client, projectId);
    let attempted = false;
    let copied = 0;
    try {
      for (const item of items) {
        signal.throwIfAborted();
        if (
          item.source === "core" ||
          (item.source === "project" && item.projectId !== projectId)
        ) {
          const file = await readFile(item);
          signal.throwIfAborted();
          attempted = true;
          const asset = await uploadGalgameProjectAsset(projectId, file).catch(
            (error) => {
              throw new Error(uploadFailureMessage(error, "导入素材失败。"));
            },
          );
          signal.throwIfAborted();
          copied++;
          choices.push({ fileId: asset.id, name: asset.display_name });
        } else choices.push({ fileId: item.id, name: item.name });
      }
      if (choices.length) latest.current(choices);
    } catch (error) {
      if (signal.aborted || !copied) throw error;
      const detail =
        error instanceof Error ? error.message : "文件选择未完成。";
      throw new Error(`已复制 ${copied} 个文件，请在资源总览核对。${detail}`);
    } finally {
      if (attempted) refresh();
    }
  };
}
