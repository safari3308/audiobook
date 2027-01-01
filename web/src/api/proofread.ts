import { ApiError } from './books';
import type { SpellIssue } from './spellcheck';

export interface LlmSettings {
  configured: boolean;
  llmUrl: string;
  llmModel: string;
  hasToken: boolean;
}

export interface LlmSettingsUpdate {
  llmUrl: string;
  llmModel: string;
  llmToken?: string;
  clearToken?: boolean;
}

export interface LlmCheckInput {
  llmUrl?: string;
  llmModel?: string;
  llmToken?: string;
}

export interface LlmCheckResult {
  ok: boolean;
  model: string;
}

export interface ProofreadCacheResponse {
  chapterId: string;
  model: string;
  configured: boolean;
  running: boolean;
  issues: SpellIssue[];
}

export interface ProofreadStartResponse {
  chapterId: string;
  model: string;
  started: boolean;
}

export interface ProofreadCancelResponse {
  cancelled: boolean;
}

export interface ProofreadDismissResponse {
  dismissed: boolean;
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) {
    let message = `Request failed with status ${res.status}`;
    let code: string | undefined;
    let ours = false;
    try {
      const body = (await res.json()) as { error?: string; code?: string };
      if (body.error) {
        message = body.error;
        ours = true;
      }
      if (body.code) code = body.code;
    } catch {
      // Keep the generic HTTP status message when the body is not JSON.
    }
    const err = new ApiError(res.status, message, undefined, !ours);
    if (code) err.code = code;
    throw err;
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

function json(method: string, body: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
}

const chapterProofreadUrl = (bookId: string, chapterId: string) =>
  `/api/studio/books/${encodeURIComponent(bookId)}/chapters/${encodeURIComponent(chapterId)}/proofread`;

export const proofreadApi = {
  getSettings: (signal?: AbortSignal) => request<LlmSettings>('/api/studio/llm/settings', { signal }),

  updateSettings: (patch: LlmSettingsUpdate) => request<LlmSettings>('/api/studio/llm/settings', json('PUT', patch)),

  checkConnection: (input?: LlmCheckInput, signal?: AbortSignal) =>
    request<LlmCheckResult>('/api/studio/llm/check', {
      ...json('POST', input ?? {}),
      signal,
    }),

  getCached: (bookId: string, chapterId: string, signal?: AbortSignal) =>
    request<ProofreadCacheResponse>(chapterProofreadUrl(bookId, chapterId), { signal }),

  start: (bookId: string, chapterId: string, opts?: { force?: boolean }) =>
    request<ProofreadStartResponse>(chapterProofreadUrl(bookId, chapterId), json('POST', { force: Boolean(opts?.force) })),

  cancel: (bookId: string, chapterId: string) =>
    request<ProofreadCancelResponse>(chapterProofreadUrl(bookId, chapterId), { method: 'DELETE' }),

  dismiss: (bookId: string, chapterId: string, issueId: string) =>
    request<ProofreadDismissResponse>(`${chapterProofreadUrl(bookId, chapterId)}/dismiss`, json('POST', { issueId })),
};
