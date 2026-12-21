import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '../test/helpers';
import userEvent from '@testing-library/user-event';
import { Inspector } from './Inspector';

describe('Inspector', () => {
  it('shows Metadata first and switches tabs', async () => {
    renderWithProviders(<Inspector metadata={<p>meta body</p>} narration={<p>narration body</p>} publish={<p>publish body</p>} />);
    expect(screen.getByText('meta body')).toBeTruthy();
    expect(screen.queryByText('narration body')).toBeNull();
    await userEvent.click(screen.getByRole('tab', { name: 'Narration' }));
    expect(screen.getByText('narration body')).toBeTruthy();
    expect(screen.getByRole('tab', { name: 'Narration' }).getAttribute('aria-selected')).toBe('true');
    await userEvent.click(screen.getByRole('tab', { name: 'Publish' }));
    expect(screen.getByText('publish body')).toBeTruthy();
    expect(screen.queryByText('meta body')).toBeNull();
  });
});
