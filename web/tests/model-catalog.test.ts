import { afterEach, beforeEach, expect, it, vi } from "vitest";

const host = vi.hoisted(() => ({
  observeApplicationBuild: vi.fn(),
  addApplicationBuild(request: Request) {
    request.headers.set("X-Test-Build", "galgame");
    return request;
  },
  withEditorRequest: vi.fn(
    (
      _app: string,
      request: Request,
      send: (request: Request) => Promise<Response>,
    ) => send(request),
  ),
}));
vi.mock("@fpl/core-ui/lifecycle", () => host);

const transport = vi.fn<typeof fetch>();
beforeEach(() => {
  vi.stubEnv("VITE_API_BASE", "https://galgame.invalid");
  vi.stubGlobal("window", new EventTarget());
  vi.stubGlobal("fetch", transport);
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.resetModules();
  vi.clearAllMocks();
});

it("reads the voice model catalog through the authenticated embedded host", async () => {
  const { getCatalog } = await import("../src/features/models/api");
  const catalog = { revision: 2, providers: [{ id: "voice", models: [] }] };
  const response = Response.json(catalog);
  transport.mockResolvedValueOnce(response);

  await expect(getCatalog()).resolves.toEqual(catalog);
  expect(transport).toHaveBeenCalledTimes(1);
  const request = transport.mock.calls[0][0] as Request;
  expect(request.url).toBe("https://galgame.invalid/v1/core/model-providers");
  expect(request.credentials).toBe("include");
  expect(request.method).toBe("GET");
  expect(request.headers.get("X-Test-Build")).toBe("galgame");
  expect(host.withEditorRequest).toHaveBeenCalledWith(
    "dsh-galgame-workshop",
    request,
    expect.any(Function),
  );
  expect(host.observeApplicationBuild).toHaveBeenCalledWith(response);
});

it("notifies the host on session expiry without retrying another catalog", async () => {
  const { getCatalog } = await import("../src/features/models/api");
  const expired = vi.fn();
  window.addEventListener("future-props:auth-required", expired);
  transport.mockResolvedValueOnce(
    Response.json({ code: "expired" }, { status: 401 }),
  );
  await expect(getCatalog()).rejects.toMatchObject({ status: 401 });
  expect(expired).toHaveBeenCalledTimes(1);
  expect(transport).toHaveBeenCalledTimes(1);
});
