import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { LlmSettingsSection } from './LlmSettingsSection';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

beforeEach(() => {
  activateLocale('en');
  vi.stubGlobal('fetch', vi.fn());
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('LlmSettingsSection', () => {
  it('loads settings without echoing token, saves updated settings, and clears password field', async () => {
    const onSaved = vi.fn();
    let putBody: Record<string, unknown> | null = null;
    vi.mocked(fetch).mockImplementation(async (url, init) => {
      const method = init?.method ?? 'GET';
      if (method === 'GET' && String(url) === '/api/studio/llm/settings') {
        return jsonResponse({
          configured: true,
          llmUrl: 'http://localhost:11434/v1',
          llmModel: 'qwen2.5:7b',
          hasToken: true,
        });
      }
      if (method === 'PUT' && String(url) === '/api/studio/llm/settings') {
        putBody = JSON.parse(String(init?.body)) as Record<string, unknown>;
        return jsonResponse({
          configured: true,
          llmUrl: 'http://localhost:11434/v1',
          llmModel: 'qwen2.5:14b',
          hasToken: true,
        });
      }
      if (method === 'POST' && String(url) === '/api/studio/llm/check') {
        return jsonResponse({ ok: true, model: 'qwen2.5:14b' });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    });

    renderWithProviders(<LlmSettingsSection onSaved={onSaved} />);

    const urlInput = (await screen.findByLabelText('Endpoint URL')) as HTMLInputElement;
    const modelInput = screen.getByLabelText('Model') as HTMLInputElement;
    const tokenInput = screen.getByLabelText('API token (optional)') as HTMLInputElement;

    expect(urlInput.value).toBe('http://localhost:11434/v1');
    expect(modelInput.value).toBe('qwen2.5:7b');
    expect(tokenInput.value).toBe('');
    expect(tokenInput.placeholder).toBe('Saved (leave blank to keep)');

    await userEvent.clear(modelInput);
    await userEvent.type(modelInput, 'qwen2.5:14b');
    await userEvent.type(tokenInput, 'sk-secret-value');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('LLM settings saved.'));
    expect(putBody).toEqual({
      llmUrl: 'http://localhost:11434/v1',
      llmModel: 'qwen2.5:14b',
      llmToken: 'sk-secret-value',
    });
    expect(tokenInput.value).toBe('');
    expect(onSaved).toHaveBeenCalledWith({
      configured: true,
      llmUrl: 'http://localhost:11434/v1',
      llmModel: 'qwen2.5:14b',
      hasToken: true,
    });

    await userEvent.click(screen.getByRole('button', { name: 'Test connection' }));
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('Connected to qwen2.5:14b.'));
  });

  it('supports removing saved token and shows check error alert', async () => {
    let putBody: Record<string, unknown> | null = null;
    vi.mocked(fetch).mockImplementation(async (url, init) => {
      const method = init?.method ?? 'GET';
      if (method === 'GET' && String(url) === '/api/studio/llm/settings') {
        return jsonResponse({
          configured: true,
          llmUrl: 'https://api.example.com/v1',
          llmModel: 'gpt-4o-mini',
          hasToken: true,
        });
      }
      if (method === 'PUT' && String(url) === '/api/studio/llm/settings') {
        putBody = JSON.parse(String(init?.body)) as Record<string, unknown>;
        return jsonResponse({
          configured: true,
          llmUrl: 'https://api.example.com/v1',
          llmModel: 'gpt-4o-mini',
          hasToken: false,
        });
      }
      if (method === 'POST' && String(url) === '/api/studio/llm/check') {
        return jsonResponse({ error: 'LLM endpoint refused token' }, 502);
      }
      throw new Error(`Unexpected ${method} ${url}`);
    });

    renderWithProviders(<LlmSettingsSection />);
    await screen.findByLabelText('Endpoint URL');

    await userEvent.click(screen.getByLabelText('Remove saved token'));
    expect((screen.getByLabelText('API token (optional)') as HTMLInputElement).disabled).toBe(true);

    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(putBody).toEqual({
      llmUrl: 'https://api.example.com/v1',
      llmModel: 'gpt-4o-mini',
      clearToken: true,
    }));
    await waitFor(() => expect(screen.queryByLabelText('Remove saved token')).toBeNull());

    await userEvent.click(screen.getByRole('button', { name: 'Test connection' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('LLM endpoint refused token'));
  });
});
