import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { Route, Routes } from 'react-router-dom';
import { renderWithProviders } from '../test/helpers';
import { StudioShell } from './StudioShell';

describe('StudioShell', () => {
  it('shows the sidebar with the Books link, the language switch and the page', () => {
    renderWithProviders(
      <Routes>
          <Route element={<StudioShell locale="en" onLocaleChange={vi.fn()} />}>
            <Route index element={<p>page body</p>} />
          </Route>
      </Routes>,
    );
    expect(screen.getByText('Audiobook Studio')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Books' }).getAttribute('href')).toBe('/');
    expect(screen.getByRole('button', { name: 'English' })).toBeTruthy();
    expect(screen.getByText('page body')).toBeTruthy();
  });
});
