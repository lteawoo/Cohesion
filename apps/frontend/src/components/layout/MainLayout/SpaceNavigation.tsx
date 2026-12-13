import { SpaceConnectionNotice } from '@/features/space/SpaceConnectionNotice';
import { storagePathName } from '@/features/externalStorage/drivePath';
import {
  ApartmentOutlined, CloudOutlined, DeleteOutlined, FolderFilled, FolderOpenOutlined, HddOutlined, SettingOutlined,
} from "@ant-design/icons";
import { Button, Dropdown } from "antd";
import { useLayoutEffect, useRef, useState } from "react";
import type { FocusEvent, MouseEvent, Ref } from "react";
import { useTranslation } from "react-i18next";
import type { Space } from "@/features/space/types";
import { useBrowseStore } from "@/stores/browseStore";
import { useSpaceStore } from "@/stores/spaceStore";

interface SpaceNavigationProps {
  isBrowsing: boolean;
  onSelect: (path: string, space: Space) => void;
  onDelete?: (space: Space) => void;
}

interface SpaceHeaderProps {
  rootButtonRef?: Ref<HTMLButtonElement>;
  space: Space;
  isActive: boolean;
  isCurrentRoot: boolean;
  onSelect: () => void;
  onDelete?: (space: Space) => void;
}

function revealFocusedFolder({ currentTarget, target }: FocusEvent<HTMLDivElement>) {
  const header = currentTarget.previousElementSibling;
  const scrollArea = currentTarget.closest(".layout-sider-body");
  if (!header || !scrollArea) return;

  window.requestAnimationFrame(() => {
    if (target !== document.activeElement) return;

    // A row behind the sticky header can still count as visible to the browser.
    const covered = header.getBoundingClientRect().bottom - target.getBoundingClientRect().top;
    if (covered > 0) scrollArea.scrollTop -= Math.ceil(covered);
  });
}

function SpaceHeader({ rootButtonRef, space, isActive, isCurrentRoot, onSelect, onDelete }: SpaceHeaderProps) {
  const { t } = useTranslation();
  const [menuOpen, setMenuOpen] = useState(false);
  const headerRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const header = headerRef.current;
    const section = header?.parentElement;
    if (!isActive || !header || !section) return;

    const updateScrollMargin = () => {
      section.style.setProperty("--space-nav-header-height", `${header.getBoundingClientRect().height}px`);
    };
    updateScrollMargin();
    const observer = new ResizeObserver(updateScrollMargin);
    observer.observe(header);
    return () => {
      observer.disconnect();
      section.style.removeProperty("--space-nav-header-height");
    };
  }, [isActive]);

  const SourceIcon = space.source_kind === "smb" ? ApartmentOutlined
    : space.source_kind === "google_drive" ? CloudOutlined : HddOutlined;
  return (
    <div className="space-nav-header" ref={headerRef}>
      <button
        ref={rootButtonRef}
        type="button"
        className="space-nav-row space-nav-root"
        aria-current={isCurrentRoot ? "location" : undefined}
        onClick={onSelect}
        onContextMenu={onDelete ? (event) => {
          event.preventDefault();
          setMenuOpen(true);
        } : undefined}
        onKeyDown={onDelete ? (event) => {
          if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) {
            event.preventDefault();
            setMenuOpen(true);
          }
        } : undefined}
      >
        <SourceIcon className="space-nav-icon" aria-hidden="true" />
        <bdi className="space-nav-label">{space.space_name}</bdi>
      </button>
      <SpaceConnectionNotice space={space} />
      {onDelete && (
        <Dropdown
          open={menuOpen}
          onOpenChange={setMenuOpen}
          trigger={["click"]}
          autoFocus
          menu={{
            items: [{
              key: "delete",
              icon: <DeleteOutlined aria-hidden="true" />,
              label: t("mainSider.delete"),
              danger: true,
              onClick: () => {
                setMenuOpen(false);
                onDelete(space);
              },
            }],
          }}
        >
          <Button
            type="text"
            className="space-nav-menu-button"
            icon={<SettingOutlined aria-hidden="true" />}
            aria-label={t("mainSider.spaceActions", { spaceName: space.space_name })}
            aria-haspopup="menu"
            aria-expanded={menuOpen}
          />
        </Dropdown>
      )}
    </div>
  );
}

export default function SpaceNavigation({ isBrowsing, onSelect, onDelete }: SpaceNavigationProps) {
  const { t } = useTranslation();
  const spaces = useSpaceStore((state) => state.spaces);
  const spacesLoading = useSpaceStore((state) => state.isLoading);
  const spacesError = useSpaceStore((state) => state.error);
  const fetchSpaces = useSpaceStore((state) => state.fetchSpaces);
  const selectedSpaceId = useBrowseStore((state) => state.selectedSpace?.id);
  const selectedPath = useBrowseStore((state) => state.selectedPath);
  const content = useBrowseStore((state) => state.content);
  const isLoading = useBrowseStore((state) => state.isLoading);
  const error = useBrowseStore((state) => state.error);
  const fetchSpaceContents = useBrowseStore((state) => state.fetchSpaceContents);
  const currentRootRef = useRef<HTMLButtonElement>(null);
  const currentFolderRef = useRef<HTMLDivElement>(null);
  const folderNavigation = useRef<{ restoreFocus: boolean } | null>(null);

  useLayoutEffect(() => {
    const navigation = folderNavigation.current;
    if (!navigation) return;
    folderNavigation.current = null;
    const target = selectedPath ? currentFolderRef.current : currentRootRef.current;
    if (navigation.restoreFocus) target?.focus({ preventScroll: true });
    target?.scrollIntoView?.({ block: "nearest" });
  }, [selectedPath, selectedSpaceId]);

  if (spaces.length === 0) {
    if (spacesError) {
      return (
        <div className="space-nav-status">
          <div role="status">{t("folderTree.spaceListLoadFailed")}</div>
          <Button size="small" onClick={() => void fetchSpaces()}>{t("folderTree.retry")}</Button>
        </div>
      );
    }
    return (
      <p className="space-nav-status" role="status">
        {t(spacesLoading ? "mainSider.loadingSpaces" : "mainSider.noSpaces")}
      </p>
    );
  }

  const segments = selectedPath.split("/");
  const kind = spaces.find(item => item.id === selectedSpaceId)?.source_kind;
  const currentName = storagePathName(segments[segments.length - 1] || "", kind);
  const parentName = storagePathName(segments[segments.length - 2] || "", kind);
  const parentPath = segments.slice(0, -1).join("/");
  const childFolders = isBrowsing && selectedSpaceId !== undefined && !error
    ? content.filter((item) => item.isDir)
    : [];

  const selectFolder = (event: MouseEvent<HTMLButtonElement>, path: string, space: Space) => {
    folderNavigation.current = { restoreFocus: document.activeElement === event.currentTarget };
    onSelect(path, space);
  };

  return (
    <ul className="space-nav-list">
      {spaces.map((space) => {
        const isActive = isBrowsing && space.id === selectedSpaceId;
        return (
          <li className="space-nav-section" data-active={isActive || undefined} key={space.id}>
            <SpaceHeader
              rootButtonRef={isActive && !selectedPath ? currentRootRef : undefined}
              space={space}
              isActive={isActive}
              isCurrentRoot={isActive && !selectedPath}
              onSelect={() => onSelect("", space)}
              onDelete={onDelete}
            />
            {isActive && (
              <div className="space-nav-folder" onFocus={revealFocusedFolder}>
                {selectedPath && (
                  <>
                    <button
                      type="button"
                      className="space-nav-row"
                      aria-label={t("mainSider.parentFolder", { name: parentName || space.space_name })}
                      onClick={(event) => selectFolder(event, parentPath, space)}
                    >
                      <span className="space-nav-icon space-nav-parent-icon" aria-hidden="true">..</span>
                      <bdi className="space-nav-label">{parentName || space.space_name}</bdi>
                    </button>
                    <div
                      className="space-nav-row space-nav-current"
                      ref={currentFolderRef}
                      tabIndex={-1}
                      role="group"
                      aria-current="location"
                      aria-label={t("mainSider.currentFolder", { name: currentName })}
                    >
                      <FolderOpenOutlined className="space-nav-icon" aria-hidden="true" />
                      <bdi className="space-nav-label">{currentName}</bdi>
                    </div>
                  </>
                )}
                {isLoading && childFolders.length === 0 && (
                  <div className="space-nav-status" role="status">{t("mainSider.loadingFolders")}</div>
                )}
                {!isLoading && error && (
                  <div className="space-nav-status">
                    <div role="status">{t("mainSider.loadFoldersFailed")}</div>
                    <Button size="small" onClick={() => void fetchSpaceContents(space.id, selectedPath)}>
                      {t("folderTree.retry")}
                    </Button>
                  </div>
                )}
                {!isLoading && !error && childFolders.length === 0 && (
                  <div className="space-nav-status">{t("mainSider.noFolders")}</div>
                )}
                {childFolders.length > 0 && (
                  <ul className="space-nav-list space-nav-children">
                    {childFolders.map((folder) => (
                      <li key={folder.path}>
                        <button
                          type="button"
                          className="space-nav-row"
                          onClick={(event) => selectFolder(event, folder.path, space)}
                        >
                          <FolderFilled className="space-nav-icon" aria-hidden="true" />
                          <bdi className="space-nav-label">{folder.name}</bdi>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
