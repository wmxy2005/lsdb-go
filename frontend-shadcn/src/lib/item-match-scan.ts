import type { MatchCandidate, MatchFolder, MatchFolderStats, MatchRecord, MatchScan } from '@/api/item-match';
import type { ReferenceItem } from '@/api/item-reference';
import type { ItemMatchView } from '@/lib/item-match-page-state';

export const matchScanRowKey = (folder: string, itemId: number | null) => JSON.stringify([folder, itemId]);
export const matchFolderKey = (folder: string) => folder.trim().replaceAll('\\', '/').replace(/^\/+|\/+$/g, '').toLowerCase();

export function formatMatchFolderModifiedAt(value?: string | null, locale?: string) {
  const date = value ? new Date(value) : null;
  return date && !Number.isNaN(date.getTime()) ? date.toLocaleString(locale) : '—';
}

export function matchMetadataForDisplay(folder: string, original: Pick<MatchRecord, 'folder' | 'filesInside' | 'modifiedAt'> | null, stats?: MatchFolderStats) {
  if (stats && matchFolderKey(stats.folder) === matchFolderKey(folder) && stats.filesInside !== null && stats.modifiedAt !== null) {
    return { filesInside: stats.filesInside, modifiedAt: stats.modifiedAt };
  }
  if (original?.folder && matchFolderKey(original.folder) === matchFolderKey(folder)) {
    return { filesInside: original.filesInside, modifiedAt: original.modifiedAt };
  }
  return { filesInside: null, modifiedAt: null };
}

export function filterMatchFolders(folders: MatchFolder[], keyword: string, status: ItemMatchView['scanStatus'] = 'all'): MatchFolder[] {
  const search = keyword.trim().toLowerCase();
  if (!search && status === 'all') return folders;
  return folders.filter((folder) => (!search || folder.folder.toLowerCase().includes(search))
    && (status === 'all' || (status === 'matched' ? folder.candidates.length > 0 : folder.candidates.length === 0)));
}

export function replaceScanCandidate(scan: MatchScan, folderName: string, originalItemId: number | null, item: ReferenceItem, metadata?: Pick<MatchFolder, 'filesInside' | 'modifiedAt'>): MatchScan {
  const replacement: MatchCandidate = { ...item, matchedBy: 'manual', categoryMatched: false };
  return {
    ...scan,
    folders: scan.folders.map((folder) => {
      if (folder.folder !== folderName) return folder;
      if (originalItemId === null) return folder.candidates.length ? folder : { ...folder, ...metadata, candidates: [replacement] };
      const index = folder.candidates.findIndex((candidate) => candidate.id === originalItemId);
      if (index < 0) return folder;
      return {
        ...folder,
        ...metadata,
        candidates: folder.candidates.flatMap((candidate, i) => i === index ? [replacement] : candidate.id === item.id ? [] : [candidate]),
      };
    }),
  };
}
