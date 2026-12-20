import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import { LanguageSwitch } from './LanguageSwitch';

describe('LanguageSwitch', () => {
  it('marks the active language and reports a change', async () => {
    const onChange = vi.fn();
    renderWithProviders(<LanguageSwitch locale="en" onChange={onChange} />);
    expect(screen.getByRole('button', { name: 'EN' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('button', { name: 'VI' }).getAttribute('aria-pressed')).toBe('false');
    await userEvent.click(screen.getByRole('button', { name: 'VI' }));
    expect(onChange).toHaveBeenCalledWith('vi');
  });
});
