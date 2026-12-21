import { ApiError } from './books';

export interface ExportWarning {
  code: 'stale-audio' | 'created-with-title';
  count?: number;
}

export interface ExportReport {
  /** Echoes the request, so the panel can tell which answer it holds. */
  includeExcluded: boolean;
  chapters: number;
  warnings: ExportWarning[];
}

const base = (id: string) => `/api/studio/books/${encodeURIComponent(id)}`;
const query = (includeExcluded: boolean) => (includeExcluded ? '?includeExcluded=1' : '');

export const exportApi = {
  /** What an Export would contain and what to look at first. */
  check: async (id: string, includeExcluded: boolean): Promise<ExportReport> => {
    const res = await fetch(`${base(id)}/export/check${query(includeExcluded)}`);
    if (!res.ok) throw new ApiError(res.status, `Request failed with status ${res.status}`);
    return (await res.json()) as ExportReport;
  },
  /** A plain link: the browser downloads the streamed file itself. */
  downloadUrl: (id: string, includeExcluded: boolean) => `${base(id)}/export.epub${query(includeExcluded)}`,
};
