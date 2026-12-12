// Space 관련 타입
export interface Space {
  id: number;
  space_name: string;
  space_path?: string;
  icon?: string;
  space_category?: string;
  source_kind?: "smb" | "google_drive";
  can_write_files?: boolean;
  can_manage_download_links?: boolean;
  quota_bytes?: number | null;
  created_at?: string;
  created_user_id?: string;
  updated_at?: string;
  updated_user_id?: string;
}

export type SpaceRootValidationCode =
  | 'valid'
  | 'not_found'
  | 'not_directory'
  | 'permission_denied'
  | 'reserved_storage_overlap';

export interface SpaceRootValidationResult {
  valid: boolean;
  code: SpaceRootValidationCode;
  message?: string;
}
