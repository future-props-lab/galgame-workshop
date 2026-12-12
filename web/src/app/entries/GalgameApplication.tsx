import { WorkshopUtilities } from "@fpl/theme/workshop-utilities";
import { lazy } from "react";
import { useStudioSession } from "@app/StudioAuthGate";
import { WorkshopShell } from "@fpl/core-ui/shell";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import "@fpl/core-ui/shell.css";
import "@fpl/controls/workshop-shell.css";
import { AmadeusPageProvider } from "@features/amadeus/PageProvider";
import { GALGAME_WORKSHOP_MODULE as galgame } from "@features/galgame-workshop/module";
import { useAccountPermission } from "@platform/auth/AccountAccess";
import { useWorkshopNavigation, NavigationProtection } from "@fpl/navigation";
import { ApplicationUpdate } from "./ApplicationUpdate";
import { ApplicationPage } from "@app/layout/ApplicationPage";

const Projects = lazy(galgame.pages.projects);
const Overview = lazy(galgame.pages.overview);
const Editor = lazy(galgame.pages.editor);
const Preview = lazy(galgame.pages.preview);
const ReadOnly = lazy(() =>
  import("@features/galgame-workshop/ReadOnlyGalgame").then((module) => ({
    default: module.ReadOnlyGalgame,
  })),
);

function GalgameWorkspace() {
  const writable = useAccountPermission("content.write");
  const { route, navigate } = useWorkshopNavigation(galgame, "/v1/app/core?target=home");
  const openProjects = () => navigate("galgame-workshop-projects");
  const openOverview = (id: string) =>
    navigate("galgame-workshop-overview", id);
  const page = route?.page ?? "galgame-workshop-projects";
  const projectId = route?.projectId;

  if (writable && projectId) {
    if (page === "galgame-workshop-editor") {
      return (
        <Editor
          key={projectId}
          projectId={projectId}
          onOverview={() => openOverview(projectId)}
        />
      );
    }
    if (page === "galgame-workshop-preview") {
      return <Preview key={projectId} projectId={projectId} />;
    }
  }

  return (
    <WorkshopShell
      BrandImage={ResponsiveImage}
      module={galgame}
      page={page}
      navigate={navigate}
      onBack={() => navigate("apps")}
    >
      <ApplicationPage>
        {!writable ? (
          <ReadOnly
            key={projectId}
            utilities={<WorkshopUtilities />}
            projectId={projectId}
            onOpen={openOverview}
            onBack={openProjects}
          />
        ) : projectId ? (
          <Overview
            key={projectId}
            projectId={projectId}
            onProjects={openProjects}
            onOpenEditor={() => navigate("galgame-workshop-editor", projectId)}
          />
        ) : (
          <Projects
            utilities={<WorkshopUtilities />}
            onOpenProject={openOverview}
          />
        )}
      </ApplicationPage>
    </WorkshopShell>
  );
}

export default function GalgameApplication() {
  const session = useStudioSession();
  return (
    <AmadeusPageProvider key={session.me.user.id} session={session}>
      <NavigationProtection>
        <ApplicationUpdate />
        <ApplicationPage>
          <GalgameWorkspace />
        </ApplicationPage>
      </NavigationProtection>
    </AmadeusPageProvider>
  );
}
