import React from 'react';
import { Card, Empty, Grid } from 'antd';
import { FolderFilled } from '@ant-design/icons';
import type { FileNode } from '../../types';
import type { FileProgress } from '../../hooks/useFileProgress';
import { FileProgressIndicator } from './FileProgressIndicator';
import { formatSize } from '../../constants';
import { getThumbnailKind } from '../../utils/fileTypeUtils';
import { FileThumbnail } from '../FileThumbnail';
import { VisibleThumbnails } from '../visibleThumbnails';
import { FileTypeIcon } from '../FileTypeIcon';
import { useTranslation } from 'react-i18next';

interface FolderContentGridProps {
  dataSource: FileNode[];
  progressFor?: (row: FileNode) => FileProgress | undefined;
  loading: boolean;
  selectedItems: Set<string>;
  dragOverFolder: string | null;
  spaceId?: number;
  thumbnailRegistry?: VisibleThumbnails;
  resolveThumbnail?: (path: string) => { spaceId: number; path: string } | null;
  onItemClick: (e: React.MouseEvent<HTMLElement>, record: FileNode, index: number) => void;
  onItemDoubleClick: (path: string) => void;
  onItemTouchStart?: (record: FileNode, index: number) => void;
  onItemTouchEnd?: () => void;
  onItemTouchCancel?: () => void;
  onContextMenu: (e: React.MouseEvent<HTMLElement>, record: FileNode) => void;
  onItemDragStart?: (e: React.DragEvent<HTMLElement>, record: FileNode) => void;
  onItemDragEnd?: (e: React.DragEvent<HTMLElement>) => void;
  onFolderDragOver?: (e: React.DragEvent<HTMLElement>, record: FileNode) => void;
  onFolderDragLeave?: (e: React.DragEvent<HTMLElement>) => void;
  onFolderDrop?: (e: React.DragEvent<HTMLElement>, record: FileNode) => void;
  itemsRef?: React.MutableRefObject<Map<string, HTMLElement>>;
  disableDraggable?: boolean;
  disableDrop?: boolean;
  renderName?: (record: FileNode) => React.ReactNode;
  renderActions?: (record: FileNode) => React.ReactNode;
  renderMeta?: (record: FileNode) => React.ReactNode;
  emptyText?: React.ReactNode;
}

const FolderContentGrid: React.FC<FolderContentGridProps> = ({
  dataSource,
  progressFor,
  loading,
  selectedItems,
  dragOverFolder,
  onItemClick,
  onItemDoubleClick,
  onItemTouchStart,
  onItemTouchEnd,
  onItemTouchCancel,
  onContextMenu,
  onItemDragStart,
  onItemDragEnd,
  onFolderDragOver,
  onFolderDragLeave,
  onFolderDrop,
  itemsRef,
  disableDraggable = false,
  disableDrop = false,
  renderName,
  renderMeta,
  renderActions,
  emptyText,
  spaceId,
  resolveThumbnail,
  thumbnailRegistry,
}) => {
  const { t } = useTranslation();
  const id = React.useId();
  const [previews] = React.useState(() => thumbnailRegistry ?? new VisibleThumbnails());
  const resolvedEmptyText = emptyText ?? t('folderContent.folderEmpty');
  const screens = Grid.useBreakpoint();
  const isMobile = !screens.lg;
  const gridTemplateColumns = isMobile
    ? 'repeat(2, minmax(0, 1fr))'
    : 'repeat(auto-fill, minmax(172px, 1fr))';

  return (
    <>
      {dataSource.length === 0 && !loading ? (
        <Empty description={resolvedEmptyText} />
      ) : (
        <div
          style={{
            display: 'grid',
            gridTemplateColumns,
            justifyContent: 'start',
            gap: '12px',
          }}
        >
          {dataSource.map((item, index) => {
            const isSelected = selectedItems.has(item.path);
            const thumbnail = spaceId ? { spaceId, path: item.path } : resolveThumbnail?.(item.path);
            const progress = progressFor?.(item);
            const progressId = progress ? id + '-' + index : undefined;
            const image = getThumbnailKind(item.name);
            const activate = (event: React.KeyboardEvent<HTMLElement>) => {
              if (event.key === 'Enter') {
                event.preventDefault();
                onItemDoubleClick(item.path);
              } else if (event.key === ' ') {
                event.preventDefault();
                event.currentTarget.click();
              }
            };
            const card = (
              <Card
                key={item.path}
                ref={(el) => {
                  if (el) itemsRef?.current.set(item.path, el);
                  else itemsRef?.current.delete(item.path);
                }}
                role={renderActions ? undefined : 'button'}
                tabIndex={renderActions ? undefined : 0}
                aria-label={renderActions ? undefined : item.name}
                aria-pressed={renderActions ? undefined : isSelected}
                aria-describedby={renderActions ? undefined : progressId}
                data-explorer-item={renderActions ? undefined : item.path}
                onKeyDown={renderActions ? undefined : activate}
                hoverable
                draggable={!disableDraggable}
                onClick={(e) => onItemClick(e, item, index)}
                onDoubleClick={() => onItemDoubleClick(item.path)}
                onTouchStart={() => onItemTouchStart?.(item, index)}
                onTouchMove={() => onItemTouchCancel?.()}
                onTouchEnd={() => onItemTouchEnd?.()}
                onTouchCancel={() => onItemTouchCancel?.()}
                onContextMenu={(e) => onContextMenu(e, item)}
                onDragStart={disableDraggable ? undefined : (e) => onItemDragStart?.(e, item)}
                onDragEnd={disableDraggable ? undefined : (e) => onItemDragEnd?.(e)}
                onDragOver={disableDrop ? undefined : (e) => item.isDir && onFolderDragOver?.(e, item)}
                onDragLeave={disableDrop ? undefined : (e) => item.isDir && onFolderDragLeave?.(e)}
                onDrop={disableDrop ? undefined : (e) => item.isDir && onFolderDrop?.(e, item)}
                style={{
                  textAlign: 'center',
                  cursor: 'pointer',
                  backgroundColor: isSelected
                    ? 'var(--browse-selection-bg)'
                    : dragOverFolder === item.path
                      ? 'var(--browse-dragover-bg)'
                      : undefined,
                  userSelect: 'none',
                }}
                styles={{ body: { padding: '12px 8px' } }}
              >
                {renderActions && <button type="button" className="collection-grid-target"
                  data-explorer-item={item.path} aria-label={item.name} aria-pressed={isSelected} aria-describedby={progressId}
                  onKeyDown={activate} />}
                <div style={{ marginBottom: '6px', position: 'relative', borderRadius: 6, overflow: 'hidden', pointerEvents: 'none' }}>
                  {item.isDir ? (
                    <div
                      style={{
                        height: '128px',
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        borderRadius: '6px',
                        backgroundColor: 'var(--ant-color-fill-tertiary, rgba(119, 141, 169, 0.12))',
                      }}
                    >
                      <FolderFilled style={{ fontSize: '48px', color: 'var(--app-folder-icon-color, #415a77)' }} />
                    </div>
                  ) : thumbnail && image ? (
                    <FileThumbnail registry={previews} spaceId={thumbnail.spaceId} path={thumbnail.path} image={image}
                      name={item.name} size={item.size} modified={item.modTime} />
                  ) : (
                    <div
                      style={{
                        height: '128px',
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        borderRadius: '6px',
                        backgroundColor: 'var(--ant-color-fill-tertiary, rgba(119, 141, 169, 0.12))',
                      }}
                    >
                      <FileTypeIcon filename={item.name} size={48} />
                    </div>
                  )}
                  {progress && <FileProgressIndicator album progress={progress} id={progressId} />}
                </div>
                <div
                  title={item.name}
                  data-grid-filename
                  style={{
                    fontSize: '12px',
                    overflow: 'hidden',
                    display: '-webkit-box',
                    WebkitBoxOrient: 'vertical',
                    WebkitLineClamp: 3,
                    lineHeight: '16px',
                    minHeight: '48px',
                    overflowWrap: 'anywhere',
                    marginBottom: '4px',
                  }}
                >
                  {renderName ? renderName(item) : item.name}
                </div>
                {(renderMeta || !item.isDir) && (
                  <div style={{ fontSize: '11px', color: 'var(--ant-color-text-secondary, #778da9)' }}>
                    {renderMeta
                      ? renderMeta(item)
                      : !item.isDir
                        ? formatSize(item.size)
                        : null}
                  </div>
                )}
              </Card>
            );
            return renderActions ? (
              <div key={item.path} className="collection-grid-cell">
                {card}
                <div className="collection-grid-actions">{renderActions(item)}</div>
              </div>
            ) : card;
          })}
        </div>
      )}
    </>
  );
};

export default FolderContentGrid;
