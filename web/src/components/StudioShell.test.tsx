import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { Route, Routes } from 'react-router-dom';
import { renderWithProviders } from '../test/helpers';
import { StudioShell } from './StudioShell';

describe('StudioShell', () => {
  it('gives the page the whole window, without a sidebar', () => {
    renderWithProviders(
      <Routes>
        <Route element={<StudioShell />}>
          <Route index element={<p>page body</p>} />
        </Route>
      </Routes>
    );
    expect(screen.getByRole('main').textContent).toBe('page body');
    expect(screen.queryByRole('navigation')).toBeNull();
  });
});
