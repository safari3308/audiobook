export type AppMode = 'studio' | 'hosting';

export interface AppInfo {
  name: string;
  version: string;
  mode: AppMode;
}

export async function fetchInfo(signal?: AbortSignal): Promise<AppInfo> {
  const res = await fetch('/api/info', { signal });
  if (!res.ok) {
    throw new Error(`GET /api/info failed with status ${res.status}`);
  }
  const body = (await res.json()) as Partial<AppInfo>;
  if (body.mode !== 'studio' && body.mode !== 'hosting') {
    throw new Error('GET /api/info returned an unknown mode');
  }
  return { name: body.name ?? 'audiobook', version: body.version ?? '', mode: body.mode };
}
