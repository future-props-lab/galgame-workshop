import {
  LibraryBrowser,
  readLibraryFile,
} from "@shared/ui/LibraryAttachmentPicker";
import { uploadGalgameProjectAsset } from "@features/galgame-workshop/api";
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
  onClose,
}: {
  projectId: string;
  title: string;
  source: StoryAudioPickerSource;
  usedFileIds: Set<string>;
  onSource: (source: StoryAudioPickerSource) => void;
  onChoose: (fileId: string, name: string) => void;
  onUpload: () => void;
  onClose: () => void;
}) {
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
            <button type="button" onClick={onUpload}>
              <Upload size={15} />
              上传声音
            </button>
            <button type="button" aria-label="关闭声音选择器" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
        </header>
        <LibraryBrowser
          picker
          projectId={projectId}
          accept="audio/*"
          initialSource={source === "project" ? "project" : "library"}
          onSelect={async (items, signal) => {
            const item = items[0];
            if (!item) return;
            signal.throwIfAborted();
            if (
              item.source === "core" ||
              (item.source === "project" && item.projectId !== projectId)
            ) {
              const file = await readLibraryFile(item, signal);
              signal.throwIfAborted();
              const asset = await uploadGalgameProjectAsset(projectId, file);
              signal.throwIfAborted();
              onChoose(asset.id, asset.display_name);
            } else onChoose(item.id, item.name);
          }}
        />
      </section>
    </div>
  );
}
