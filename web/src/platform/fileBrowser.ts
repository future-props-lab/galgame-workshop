import {
  browserFile,
  createFileBrowserAdapter,
  type FileBrowserPage,
  type FileBrowserItem,
} from "@fpl/core-ui/files";
import { requestApi } from "@platform/api/client";

type Row = Record<string, unknown>;
export const fileBrowser = createFileBrowserAdapter({
  id: "galgame-workshop",
  request: requestApi,
  projectFiles: ({ read, write, upload }) => ({
    async browse(projectId, signal): Promise<FileBrowserPage> {
      const result = await read<{ items: Row[] }>(
        `/v1/galgame-workshop/projects/${encodeURIComponent(projectId)}/assets`,
        signal,
      );
      const directories = new Map<string, FileBrowserItem>();
      const files = result.items.map((row) => {
        const segments = String(row.virtualPath || "")
          .split("/")
          .filter(Boolean);
        segments.pop();
        let parent = "";
        for (const name of segments) {
          const id = parent ? parent + "/" + name : name;
          directories.set(id, {
            key: `project:${projectId}:folder:${id}`,
            id,
            name,
            type: "folder",
            source: "project",
            projectId,
            parentId: parent || null,
            mimeType: "",
            kind: "file",
            size: 0,
          });
          parent = id;
        }
        return {
          ...browserFile(row, "project", projectId),
          parentId: parent || null,
          canMove: false,
        };
      });
      return { items: [...directories.values(), ...files], breadcrumbs: [] };
    },
    upload: (projectId, file, signal) =>
      upload(
        `/v1/galgame-workshop/projects/${encodeURIComponent(projectId)}/assets`,
        file,
        signal,
      ),
    rename: (item, name) =>
      write(
        `/v1/galgame-workshop/projects/${encodeURIComponent(item.projectId!)}/assets/${encodeURIComponent(item.id)}`,
        "PATCH",
        { displayName: name, expectedRevision: item.revision },
      ),
    remove: (item) =>
      write(
        `/v1/galgame-workshop/projects/${encodeURIComponent(item.projectId!)}/assets/${encodeURIComponent(item.id)}?expected_revision=${item.revision}`,
        "DELETE",
      ),
  }),
});
