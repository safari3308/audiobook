import { vi } from 'vitest';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { render } from '@testing-library/react';
import { i18n } from '@lingui/core';

export function renderWithProviders(ui: ReactElement, route: string | { pathname: string; state: unknown } = '/') {
  return render(
    <I18nProvider i18n={i18n}>
      <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
    </I18nProvider>
  );
}

export function mockInfo(body: unknown, status = 200) {
  const fetchMock = vi.fn(async () => new Response(JSON.stringify(body), { status }));
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

type Handler = unknown | ((init?: RequestInit) => unknown);

/**
 * Stubs fetch with a table keyed by "METHOD /path" (or just "/path" for GET). A value is a JSON body, a
 * function returning one, or a number for an empty response with that status. Unknown routes answer 404.
 */
export function routeFetch(routes: Record<string, Handler>) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = String(input);
    const hit = routes[`${method} ${path}`] ?? (method === 'GET' ? routes[path] : undefined);
    if (hit === undefined) return new Response(JSON.stringify({ error: 'not found' }), { status: 404 });
    const value = await (typeof hit === 'function' ? (hit as (i?: RequestInit) => unknown)(init) : hit);
    if (typeof value === 'number') return new Response(null, { status: value });
    if (value instanceof Response) return value;
    return new Response(JSON.stringify(value), { status: 200 });
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}
