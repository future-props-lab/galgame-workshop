import { ApiError } from "@platform/api/errors";
import type { GalgameProjectAsset } from "./types";

// A transport failure, timeout or unreadable response can follow a successful commit.
export function rejectedUpload(error: unknown): error is ApiError {
  return (
    error instanceof ApiError &&
    error.status >= 400 &&
    error.status < 500 &&
    error.status !== 408
  );
}

export function uploadFailureMessage(error: unknown, fallback: string) {
  return rejectedUpload(error)
    ? error.message || fallback
    : "上传结果未确认，请先在资源总览核对，只补充缺少的文件。";
}

export function checkUploadedAsset(asset: GalgameProjectAsset) {
  if (
    typeof asset?.id !== "string" ||
    !asset.id.trim() ||
    typeof asset.virtualPath !== "string" ||
    !asset.virtualPath.trim()
  )
    throw new Error("素材回执不完整");
}

export function checkUploadedBatch(
  batch: {
    items: GalgameProjectAsset[];
    importItems: { virtualPath: string }[];
  },
  expected: number,
) {
  if (
    !expected ||
    !Array.isArray(batch?.items) ||
    !Array.isArray(batch.importItems) ||
    batch.items.length !== expected ||
    batch.importItems.length !== expected
  )
    throw new Error("批量导入回执不完整");

  // Concurrent uploads may have reserved a previewed path. The final plan in
  // this response, not an earlier preview, identifies each published file.
  const ids = new Set<string>();
  for (const [index, item] of batch.items.entries()) {
    checkUploadedAsset(item);
    if (
      ids.has(item.id) ||
      batch.importItems[index]?.virtualPath !== item.virtualPath
    )
      throw new Error("批量导入回执与已保存的素材不一致");
    ids.add(item.id);
  }
}
