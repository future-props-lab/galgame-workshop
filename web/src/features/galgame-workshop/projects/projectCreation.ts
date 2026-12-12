import type { ProjectCreation } from "@fpl/project-library/management";
import {
  createGalgameWorkshopProject,
  getGalgameWorkshopProject,
  type GalgameWorkshopProject,
} from "../api";

export const galgameProjectCreation: ProjectCreation<
  GalgameWorkshopProject,
  void
> = {
  prepare: (_: void, operationId: string) => () =>
    createGalgameWorkshopProject("未命名工程", operationId),
  reload: (id) => getGalgameWorkshopProject(id),
};
