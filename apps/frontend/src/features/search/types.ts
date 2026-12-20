export interface SearchFileResult {
  spaceId: number;
  spaceName: string;
  name: string;
  path: string;
  parentPath: string;
  isDir: boolean;
  size: number;
  modTime: string;
}

export interface SearchFilesResponse {
  nextCursor?: string;
  readableSpaceIds?: number[];
  items: SearchFileResult[];
  limit: number;
  hasMore: boolean;
}
