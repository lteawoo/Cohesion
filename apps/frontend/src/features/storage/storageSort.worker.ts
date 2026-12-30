import { sortedIndexes, type SortRequest } from './storageSort';

self.onmessage = ({ data }: MessageEvent<SortRequest>) => {
  const indexes = sortedIndexes(data);
  self.postMessage(indexes, { transfer: [indexes.buffer] });
};
