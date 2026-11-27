import {
  LibraryBrowser,
  readLibraryFile,
} from "@shared/ui/LibraryAttachmentPicker";
import { uploadGalgameProjectAsset } from "@features/galgame-workshop/api";
import { Upload, X } from "lucide-react";
export type StoryImagePickerState = {
  mode: "add" | "replace" | "sequence";
  source: "project" | "library";
};

export function StoryImagePicker({
  projectId,
  state,
  usedFileIds,
  addTitle,
  replaceTitle,
  sequenceTitle,
  searchLabel,
  projectEmptyCopy,
  onState,
  onChoose,
  onChooseMany,
  onUpload,
  onClose,
}: {
  projectId: string;
  state: StoryImagePickerState;
  usedFileIds: Set<string>;
  addTitle: string;
  replaceTitle: string;
  sequenceTitle?: string;
  searchLabel: string;
  projectEmptyCopy: string;
  onState: (state: StoryImagePickerState) => void;
  onChoose: (fileId: string, name: string) => void;
  onChooseMany?: (files: Array<{ fileId: string; name: string }>) => void;
  onUpload: () => void;
  onClose: () => void;
}) {
  const title =
    state.mode === "add"
      ? addTitle
      : state.mode === "sequence"
        ? sequenceTitle || "添加序列帧"
        : replaceTitle;
  return (
    <div className="galgame-asset-picker-backdrop" role="presentation">
      <section
        className="galgame-asset-picker"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        style={{
          width: "min(1040px, 92vw)",
          maxHeight: "90vh",
          overflow: "auto",
        }}
      >
        <header>
          <strong>{title}</strong>
          <div>
            <button type="button" onClick={onUpload}>
              <Upload size={15} />
              上传新图片
            </button>
            <button type="button" aria-label="关闭素材选择器" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
        </header>
        <LibraryBrowser
          picker
          projectId={projectId}
          accept="image/png,image/jpeg,image/webp,image/avif"
          multiple={state.mode === "sequence"}
          initialSource={state.source === "project" ? "project" : "library"}
          onSelect={async (items, signal) => {
            const choices: Array<{ fileId: string; name: string }> = [];
            for (const item of items) {
              signal.throwIfAborted();
              if (
                item.source === "core" ||
                (item.source === "project" && item.projectId !== projectId)
              ) {
                const file = await readLibraryFile(item, signal);
                signal.throwIfAborted();
                const asset = await uploadGalgameProjectAsset(projectId, file);
                signal.throwIfAborted();
                choices.push({ fileId: asset.id, name: asset.display_name });
              } else choices.push({ fileId: item.id, name: item.name });
            }
            if (state.mode === "sequence" && onChooseMany)
              onChooseMany(choices);
            else if (choices[0]) onChoose(choices[0].fileId, choices[0].name);
          }}
        />
      </section>
    </div>
  );
}
