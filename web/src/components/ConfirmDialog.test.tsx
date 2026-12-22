import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { ConfirmDialog } from './ConfirmDialog';

const onConfirm = vi.fn();
function Harness() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        open
      </button>
      {open ? (
        <ConfirmDialog title="Sure?" confirmLabel="Do it" onConfirm={onConfirm} onCancel={() => setOpen(false)}>
          Really.
        </ConfirmDialog>
      ) : null}
    </>
  );
}

beforeEach(() => activateLocale('en'));

describe('ConfirmDialog', () => {
  it('starts on Cancel, keeps Tab inside, cancels with Escape and gives focus back', async () => {
    const behind = vi.fn();
    window.addEventListener('keydown', behind);
    renderWithProviders(<Harness />);
    await userEvent.click(screen.getByRole('button', { name: 'open' }));
    const cancel = screen.getByRole('button', { name: 'Cancel' });
    const confirm = screen.getByRole('button', { name: 'Do it' });
    expect(document.activeElement).toBe(cancel);
    await userEvent.tab();
    expect(document.activeElement).toBe(confirm);
    await userEvent.tab();
    expect(document.activeElement).toBe(cancel);
    await userEvent.tab({ shift: true });
    expect(document.activeElement).toBe(confirm);
    behind.mockClear();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'open' }));
    expect(onConfirm).not.toHaveBeenCalled();
    window.removeEventListener('keydown', behind);
  });
});
