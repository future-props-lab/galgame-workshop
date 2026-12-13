import { LibraryBrowser } from "@shared/ui/LibraryAttachmentPicker";
import { useStoryFileSelection } from "./useStoryFileSelection";
import { Upload, X } from "lucide-react";
export type StoryAudioPickerSource = "project" | "library";

export function StoryAudioPicker({
  projectId,
  title,
  source,
  usedFileIds,
  onSource,
  onChoose,
  onUpload,
  uploadError,
  uploading,
  onClose,
}: {
  projectId: string;
  title: string;
  source: StoryAudioPickerSource;
  usedFileIds: Set<string>;
  onSource: (source: StoryAudioPickerSource) => void;
  onChoose: (fileId: string, name: string) => void;
  onUpload: () => void;
  uploadError?: string;
  uploading?: boolean;
  onClose: () => void;
}) {
  const select = useStoryFileSelection(projectId, (choices) => {
    onChoose(choices[0].fileId, choices[0].name);
  });
  return (
    <div className="galgame-asset-picker-backdrop" role="presentation">
      <section
        className="galgame-asset-picker galgame-audio-picker"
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
              上传声音
            </button>
            <button type="button" aria-label="关闭声音选择器" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
        </header>
        {uploadError && <p role="alert">{uploadError}</p>}
        <LibraryBrowser
          picker
          projectId={projectId}
          accept="audio/*"
          initialSource={source === "project" ? "project" : "library"}
          onSelect={select}
        />
      </section>
    </div>
  );
}
