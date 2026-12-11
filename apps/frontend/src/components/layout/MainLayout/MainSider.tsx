import SpaceCreationFlow from "@/features/space/components/SpaceCreationFlow";
import SpaceNavigation from "./SpaceNavigation";
import { PlusOutlined, CloseOutlined, ShareAltOutlined, StarOutlined } from "@ant-design/icons";
import { MdDelete } from "react-icons/md";
import { Button, Layout, theme, App } from "antd";
import type { Space } from "@/features/space/types";
import { useState } from "react";
import { useSpaceStore } from "@/stores/spaceStore";
import { useAuth } from "@/features/auth/useAuth";
import SidePanelShell from "@/components/common/SidePanelShell";
import { NavLink, useLocation } from "react-router";
import { useTranslation } from "react-i18next";

const { Sider } = Layout;

interface MainSiderProps {
  onPathSelect?: (path: string, space: Space) => void;
  onClosePanel?: () => void;
  containerType?: "sider" | "panel";
}

export default function MainSider({ onPathSelect, onClosePanel, containerType = "sider" }: MainSiderProps) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const location = useLocation();
  const { user } = useAuth();
  const canWriteSpaces = (user?.permissions ?? []).includes("space.write");
  const [addOpen, setAddOpen] = useState(false);
  const canOpenTrash = useSpaceStore(state => state.spaces.some(space => space.can_write_files));
  const deleteSpaceAction = useSpaceStore((state) => state.deleteSpace);
  const [isDeleting, setIsDeleting] = useState(false);

  const handleDeleteSpace = (space: Space) => {
    modal.confirm({
      title: t("mainSider.deleteSpaceTitle"),
      content: t("mainSider.deleteSpaceContent", { spaceName: space.space_name }),
      okText: t("mainSider.delete"),
      cancelText: t("mainSider.cancel"),
      okButtonProps: { danger: true, loading: isDeleting },
      onOk: async () => {
        try {
          setIsDeleting(true);
          await deleteSpaceAction(space.id);
          message.success(t("mainSider.deleteSuccess"));
        } catch (error) {
          message.error(
            t("mainSider.deleteFailed", {
              error: error instanceof Error ? error.message : t("mainSider.unknownError"),
            })
          );
        } finally {
          setIsDeleting(false);
        }
      },
    });
  };

  const panelContent = (
    <>
      <SpaceCreationFlow open={addOpen} canConnectStorage={user?.role === "admin"}
        onClose={() => setAddOpen(false)} onCreated={space => {
          onPathSelect?.("", space);
          if (containerType === "panel") onClosePanel?.();
        }} />
      <SidePanelShell
        title={t("mainSider.spacesTitle")}
        leftAction={containerType === "panel" ? (
          <Button
            className="panel-close-btn"
            type="text"
            icon={<CloseOutlined />}
            size="small"
            onClick={onClosePanel}
            aria-label={t("mainSider.closeNavigation")}
            title={t("mainSider.closeNavigation")}
          />
        ) : null}
        rightAction={canWriteSpaces ? (
          <Button
            type="text"
            icon={<PlusOutlined />}
            size="small"
            onClick={() => setAddOpen(true)}
            aria-label={t("mainSider.addSpace")}
            title={t("mainSider.addSpace")}
          />
        ) : null}
      >
        <nav aria-label={t("mainSider.spacesTitle")}>
          <SpaceNavigation
            isBrowsing={location.pathname === "/"}
            onSelect={(path, space) => onPathSelect?.(path, space)}
            onDelete={canWriteSpaces ? handleDeleteSpace : undefined}
          />
          {user?.permissions.includes("file.read") && <NavLink className="layout-sider-link" to="/favorites" onClick={onClosePanel}>
            <StarOutlined aria-hidden="true" />
            <span>{t("favorites.title")}</span>
          </NavLink>}
          {canOpenTrash && (
            <NavLink className="layout-sider-link" to="/trash" onClick={onClosePanel}>
              <MdDelete aria-hidden="true" />
              <span>{t("mainSider.trash")}</span>
            </NavLink>
          )}
          <NavLink className="layout-sider-link" to="/my-shares" onClick={onClosePanel}>
            <ShareAltOutlined aria-hidden="true" />
            <span>{t("myShares.title")}</span>
          </NavLink>
        </nav>
      </SidePanelShell>
    </>
  );

  if (containerType === "panel") {
    return (
      <div
        className="layout-sider layout-sider-panel"
        style={{
          height: "100%",
          width: "100%",
          background: token.colorBgContainer,
        }}
      >
        {panelContent}
      </div>
    );
  }

  return (
    <Sider
      className="layout-sider"
      width={256}
      style={{
        background: token.colorBgContainer,
      }}
    >
      {panelContent}
    </Sider>
  );
}
