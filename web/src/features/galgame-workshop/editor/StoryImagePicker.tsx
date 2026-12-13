import { LibraryBrowser } from "@shared/ui/LibraryAttachmentPicker";
import { useStoryFileSelection } from "./useStoryFileSelection";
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
  uploadError,
  uploading,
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
  uploadError?: string;
  uploading?: boolean;
  onClose: () => void;
}) {
  const title =
    state.mode === "add"
      ? addTitle
      : state.mode === "sequence"
        ? sequenceTitle || "添加序列帧"
        : replaceTitle;
  const select = useStoryFileSelection(projectId, (choices) => {
    if (state.mode === "sequence" && onChooseMany) onChooseMany(choices);
    else onChoose(choices[0].fileId, choices[0].name);
  });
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
            <button type="button" disabled={uploading} onClick={onUpload}>
              <Upload size={15} />
              上传新图片
            </button>
            <button type="button" aria-label="关闭素材选择器" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
        </header>
        {uploadError && <p role="alert">{uploadError}</p>}
        <LibraryBrowser
          picker
          projectId={projectId}
          accept="image/png,image/jpeg,image/webp,image/avif"
          multiple={state.mode === "sequence"}
          initialSource={state.source === "project" ? "project" : "library"}
          onSelect={select}
        />
      </section>
    </div>
  );
}
