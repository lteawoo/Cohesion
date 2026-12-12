// 이미지 확장자 목록
const IMAGE_EXTENSIONS = [
  'jpg',
  'jpeg',
  'png',
  'gif',
  'webp',
  'svg',
  'bmp',
  'ico',
];

const OFFICE_WORD_EXTENSIONS = ['doc', 'docx', 'odt', 'rtf'];
const OFFICE_EXCEL_EXTENSIONS = ['xls', 'xlsx', 'ods', 'csv'];
const OFFICE_PPT_EXTENSIONS = ['ppt', 'pptx', 'odp'];
const ARCHIVE_EXTENSIONS = ['zip', 'rar', '7z', 'tar', 'gz', 'bz2', 'xz', 'tgz'];
const AUDIO_EXTENSIONS = new Set(['mp3', 'aac', 'flac', 'm4a', 'm4b', 'ogg', 'oga', 'opus', 'wav']);
const VIDEO_EXTENSIONS = [
  'mp4', 'mov', 'm4v', 'mkv', 'webm', 'avi', 'mts', 'm2ts', 'mpg', 'mpeg', 'vob',
  'wmv', 'asf', 'flv', 'f4v', 'ogv', '3gp', '3g2', 'm2v', 'mxf',
];
const CODE_EXTENSIONS = [
  'js', 'jsx', 'ts', 'tsx', 'json', 'xml', 'html', 'css', 'scss', 'sass',
  'go', 'py', 'java', 'c', 'cpp', 'h', 'hpp', 'rs', 'sh', 'bash', 'zsh',
  'yml', 'yaml', 'toml', 'ini', 'sql', 'php', 'rb', 'swift', 'kt',
];
const TEXT_EXTENSIONS = ['txt', 'log', 'md', 'markdown'];

export type FileCategory =
  | 'image'
  | 'comic'
  | 'pdf'
  | 'word'
  | 'excel'
  | 'ppt'
  | 'archive'
  | 'audio'
  | 'video'
  | 'code'
  | 'text'
  | 'default';

export const getFileExtension = (filename: string): string => {
  const ext = filename.split('.').pop()?.toLowerCase();
  return ext ?? '';
};

const isVideoFile = (filename: string) => VIDEO_EXTENSIONS.includes(getFileExtension(filename));

export function supportsFileProgress(filename: string) {
  const extension = getFileExtension(filename);
  return extension === 'pdf' || extension === 'cbz' || isVideoFile(filename);
}

const thumbnailPhotos = new Set(['jpg', 'jpeg', 'png', 'gif', 'webp', 'bmp', 'tif', 'tiff']);
const thumbnailDocuments = new Set(['pdf', 'docx', 'xlsx', 'pptx', 'odt', 'ods', 'odp', 'ora', 'kra', 'epub', 'cbz']);

export const hasAudioArtwork = (filename: string) => AUDIO_EXTENSIONS.has(getFileExtension(filename));

export function getThumbnailKind(filename: string) {
  const extension = getFileExtension(filename);
  if (thumbnailPhotos.has(extension)) return 'thumb';
  if (AUDIO_EXTENSIONS.has(extension) || thumbnailDocuments.has(extension)) return 'cover';
  if (isVideoFile(filename)) return 'poster';
}

export const getFileCategory = (filename: string): FileCategory => {
  const ext = getFileExtension(filename);
  if (!ext) return 'default';

  if (IMAGE_EXTENSIONS.includes(ext)) return 'image';
  if (ext === 'cbz') return 'comic';
  if (ext === 'pdf') return 'pdf';
  if (OFFICE_WORD_EXTENSIONS.includes(ext)) return 'word';
  if (OFFICE_EXCEL_EXTENSIONS.includes(ext)) return 'excel';
  if (OFFICE_PPT_EXTENSIONS.includes(ext)) return 'ppt';
  if (ARCHIVE_EXTENSIONS.includes(ext)) return 'archive';
  if (AUDIO_EXTENSIONS.has(ext)) return 'audio';
  if (VIDEO_EXTENSIONS.includes(ext)) return 'video';
  if (CODE_EXTENSIONS.includes(ext)) return 'code';
  if (TEXT_EXTENSIONS.includes(ext)) return 'text';

  return 'default';
};
