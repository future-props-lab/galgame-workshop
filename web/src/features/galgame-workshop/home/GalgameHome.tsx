import { useState } from "react";
import {
  ProjectCreateRecovery,
  useProjectHome,
} from "@fpl/project-library/management";
import { WorkshopHomeFrame, type CoreHomeProps } from "@fpl/core-ui";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { ArrowRight, FolderOpen, Plus, Gamepad2 } from "lucide-react";
import { getGalgameWorkshopProjects } from "../api";
import { galgameProjectCreation } from "../projects/projectCreation";
import { galgameQueryKeys } from "../queryKeys";
import { relativeTime } from "@shared/lib/date";
import { ProjectCoverPreview } from "@shared/ui/project-library/cards";
import hero from "./assets/hero.png";

function HomeContent({
  mascot,
  account,
  writable,
}: CoreHomeProps & { writable: boolean }) {
  const [error, setError] = useState("");
  const { projects, create } = useProjectHome({
    owner: account.id,
    enabled: writable,
    queryKey: galgameQueryKeys.projects,
    listProjects: (signal) => getGalgameWorkshopProjects({ signal }),
    ...galgameProjectCreation,
    onOpen: (id) =>
      window.location.assign(
        `/apps/galgame-workshop/projects/${encodeURIComponent(id)}/editor`,
      ),
    onError: (error) =>
      setError(error instanceof Error ? error.message : "创建失败，请重试。"),
    onUnconfirmed: () => setError(""),
  });
  const recent = [...(projects.data?.items ?? [])]
    .sort(
      (a, b) =>
        b.updated_at.localeCompare(a.updated_at) || a.id.localeCompare(b.id),
    )
    .slice(0, 3);
  return (
    <>
      <WorkshopHomeFrame
        title="Galgame 工坊"
        icon={<Gamepad2 aria-hidden />}
        className="workshop-home-frame--galgame"
        links={
          <a href="/apps/galgame-workshop">
            <FolderOpen aria-hidden />
            我的项目
          </a>
        }
        headline={
          <>
            让故事，
            <br />
            被亲身经历。
          </>
        }
        description="从一句对白，到一个可探索的世界。"
        primaryAction={
          writable ? (
            <button
              className="workshop-home-frame__primary"
              onClick={() => {
                setError("");
                create.mutate();
              }}
              disabled={create.isPending || create.needsReview}
            >
              <Plus aria-hidden />
              {create.isPending ? "正在创建…" : "新建项目"}
            </button>
          ) : (
            <a
              className="workshop-home-frame__primary"
              href="/apps/galgame-workshop"
            >
              <FolderOpen aria-hidden />
              浏览项目
            </a>
          )
        }
        secondaryAction={null}
        illustration={{ src: hero, alt: "Galgame 工坊的创作场景插画" }}
        mascot={mascot}
      >
        <ProjectCreateRecovery create={create} />
        {error && (
          <p className="workshop-home-frame__notice" role="alert">
            {error}
          </p>
        )}
        <section
          className="workshop-home-frame__recent"
          aria-labelledby="home-recent-heading"
        >
          <div className="workshop-home-frame__section-heading">
            <h2 id="home-recent-heading">最近项目</h2>
            <a href="/apps/galgame-workshop">
              全部项目
              <ArrowRight aria-hidden />
            </a>
          </div>
          {projects.isError && (
            <div className="workshop-home-frame__notice" role="alert">
              <span>暂时无法读取最近项目</span>
              <button onClick={() => void projects.refetch()}>重新加载</button>
            </div>
          )}
          {projects.isPending ? (
            <div
              className="workshop-home-frame__grid"
              aria-label="正在读取项目"
              aria-busy="true"
            >
              {[0, 1, 2].map((i) => (
                <div className="workshop-home-frame__skeleton" key={i} />
              ))}
            </div>
          ) : recent.length ? (
            <div className="workshop-home-frame__grid">
              {recent.map((project) => (
                <article
                  className="workshop-home-frame__project"
                  key={project.id}
                >
                  <button
                    className="workshop-home-frame__cover"
                    aria-label={`打开 ${project.title}`}
                    onClick={() =>
                      window.location.assign(
                        `/apps/galgame-workshop/projects/${encodeURIComponent(project.id)}/editor`,
                      )
                    }
                  >
                    <ProjectCoverPreview
                      namespace="galgame"
                      projectId={project.id}
                      title={project.title}
                      preview={project.preview}
                    />
                  </button>
                  <div className="workshop-home-frame__project-copy">
                    <div>
                      <h3>
                        <a
                          href={`/apps/galgame-workshop/projects/${encodeURIComponent(project.id)}/editor`}
                        >
                          {project.title}
                        </a>
                      </h3>
                      <time dateTime={project.updated_at}>
                        {relativeTime(project.updated_at)}
                      </time>
                    </div>
                    <a
                      className="workshop-home-frame__continue"
                      href={`/apps/galgame-workshop/projects/${encodeURIComponent(project.id)}/editor`}
                    >
                      继续创作
                      <ArrowRight aria-hidden />
                    </a>
                  </div>
                </article>
              ))}
            </div>
          ) : (
            !projects.isError && (
              <div className="workshop-home-frame__empty">
                <FolderOpen aria-hidden />
                <h3>这里将展示你的创作项目</h3>
                <p>
                  {writable
                    ? "从上方开始，留下你的第一份创作。"
                    : "可以访问的内容会显示在这里。"}
                </p>
              </div>
            )
          )}
        </section>
      </WorkshopHomeFrame>
    </>
  );
}
export default function GalgameHome(props: CoreHomeProps) {
  const writable = props.account.permissions.includes("content.write");
  return (
    <AccountAccessProvider
      userId={props.account.id}
      permissions={props.account.permissions}
    >
      <HomeContent
        key={`${props.account.id}:${writable}`}
        {...props}
        writable={writable}
      />
    </AccountAccessProvider>
  );
}
