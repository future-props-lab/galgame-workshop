import { BookOpen } from "lucide-react";
import type { components } from "@generated/api";

export const GALGAME_WORKSHOP_DEFINITION = {
  id: "galgame-workshop",
  serviceId: "galgame" satisfies components["schemas"]["ServiceId"],
  name: "Galgame 工坊",
  description: "本地优先的 Galgame 创作工坊，编辑结构化剧本、分支并直接试玩。",
  category: "visual",
  capabilities: ["剧本", "分支", "试玩"],
  path: "/apps/galgame-workshop",
  icon: BookOpen,
  brandImage: "/brand/galgame-workshop-mark.png",
} as const;

export type ApplicationDefinition = typeof GALGAME_WORKSHOP_DEFINITION;

// Conversation groups only display a workshop name and its local mark.
function workshop(id: string, name: string) {
  return { id, name, brandImage: `/brand/${id}-mark.png` };
}

export const APPLICATION_DEFINITIONS = [
  workshop("presentation-workshop", "演示工坊"),
  workshop("thought-workshop", "思绪工坊"),
  workshop("interview-assistant", "面试助手"),
  workshop("visual-workshop", "视觉创作工坊"),
  GALGAME_WORKSHOP_DEFINITION,
  workshop("video-editor", "视频剪辑工坊"),
  workshop("motion-compositor", "特效制作工坊"),
  workshop("audio-annotation", "录音标注工坊"),
  workshop("director-desk", "导演台"),
  workshop("spreadsheet-workshop", "表格工坊"),
] as const;
