import {
  browserFile,
  browserJson,
  createFileBrowserAdapter,
  referencedBrowserFiles,
  type FileBrowserItem,
  type FileBrowserPage,
} from "@fpl/core-ui/files";
import { requestApi } from "@platform/api/client";
type Row = Record<string, unknown>;
const read = <T>(path: string, signal?: AbortSignal) =>
  browserJson<T>(requestApi, path, { signal });
const write = (
  path: string,
  method: string,
  body?: unknown,
  signal?: AbortSignal,
) =>
  browserJson(requestApi, path, {
    method,
    signal,
    ...(body
      ? {
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        }
      : {}),
  });
const projects = async (signal?: AbortSignal) =>
  (
    await read<{ items: Array<{ id: string; title?: string; name?: string }> }>(
      "/v1/app/file-projects",
      signal,
    )
  ).items.map((p) => ({ id: p.id, title: p.title || p.name || p.id }));
export const fileBrowser = createFileBrowserAdapter({
  id: "galgame-workshop",
  request: requestApi,
  projects,
  projectFiles: {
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
    async upload(projectId, file, signal) {
      const body = new FormData();
      body.set("upload", file);
      return browserJson(
        requestApi,
        `/v1/galgame-workshop/projects/${encodeURIComponent(projectId)}/assets`,
        { method: "POST", body, signal },
      );
    },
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
  },
});
