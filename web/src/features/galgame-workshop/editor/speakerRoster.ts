import type { GalgameStoryCharacter } from "@features/galgame-workshop/api";

type Speaker = Pick<GalgameStoryCharacter, "name" | "themeColor">;

/** Project only the two public fields, even when the caller passes full characters. */
export function speakerRoster(visible: readonly Speaker[]): Blob {
  if (visible.length < 1 || visible.length > 200)
    throw new Error("请选择 1 到 200 个角色再导出。");

  const characters = visible.map(({ name, themeColor = "#E75B55" }, index) => {
    const trimmed = name.trim();
    if (
      !trimmed ||
      Array.from(trimmed).length > 120 ||
      /[\uD800-\uDFFF]/u.test(trimmed)
    )
      throw new Error(
        `第 ${index + 1} 个角色的名称无效，请使用 1 到 120 个字符。`,
      );
    if (!/^#[0-9a-fA-F]{6}$/.test(themeColor))
      throw new Error(`第 ${index + 1} 个角色的主题色无效，请重新选择颜色。`);
    return { name: trimmed, color: themeColor.toUpperCase() };
  });
  const json = JSON.stringify({
    format: "fpl.galgame-speakers",
    version: 1,
    characters,
  });
  const blob = new Blob([json], { type: "application/json;charset=utf-8" });
  if (blob.size > 1024 * 1024)
    throw new Error("角色名单超过 1 MiB，请先筛选角色。");
  return blob;
}
