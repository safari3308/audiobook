import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import type { BookDetail } from '../api/books';
import { renderWithProviders } from '../test/helpers';
import { BookMetadataForm } from './BookMetadataForm';

beforeEach(() => activateLocale('en'));

const book = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', contributors: [{ name: 'Dịch giả', role: 'trl' }], credits: 'Nguồn: x',
} as unknown as BookDetail;

describe('BookMetadataForm', () => {
  it('saves title, author, language, contributors and credits', async () => {
    const onSave = vi.fn();
    renderWithProviders(<BookMetadataForm book={book} saving={false} onSave={onSave} />);
    expect((screen.getByRole('textbox', { name: 'Contributor name 1' }) as HTMLInputElement).value).toBe('Dịch giả');
    expect((screen.getByRole('combobox', { name: 'Contributor role 1' }) as HTMLSelectElement).value).toBe('trl');
    expect((screen.getByRole('textbox', { name: 'Credits' }) as HTMLTextAreaElement).value).toBe('Nguồn: x');

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Contributor role 1' }), 'edt');
    await userEvent.click(screen.getByRole('button', { name: 'Add contributor' }));
    await userEvent.type(screen.getByRole('textbox', { name: 'Contributor name 2' }), 'Hoạ sĩ');
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Contributor role 2' }), 'ill');
    await userEvent.click(screen.getByRole('button', { name: 'Add contributor' })); // left empty: dropped on save
    const credits = screen.getByRole('textbox', { name: 'Credits' });
    await userEvent.clear(credits);
    await userEvent.type(credits, 'Mới');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onSave).toHaveBeenCalledWith({
      title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', series: '', seriesIndex: 0, credits: 'Mới',
      contributors: [{ name: 'Dịch giả', role: 'edt' }, { name: 'Hoạ sĩ', role: 'ill' }],
    });
  });

  it('edits, validates, and normalizes series and order', async () => {
    const onSave = vi.fn();
    renderWithProviders(<BookMetadataForm book={book} saving={false} onSave={onSave} />);
    const seriesInput = screen.getByRole('textbox', { name: 'Series' });
    const orderInput = screen.getByRole('textbox', { name: 'Order (#)' });

    await userEvent.type(seriesInput, '  Phiêu lưu ');
    await userEvent.type(orderInput, '-1');
    expect(screen.getByRole('alert').textContent).toContain('non-negative');
    expect((screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true);

    await userEvent.clear(orderInput);
    await userEvent.type(orderInput, '0.5');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ series: 'Phiêu lưu', seriesIndex: 0.5 }));

    // Empty series normalizes order to 0.
    await userEvent.clear(seriesInput);
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({ series: '', seriesIndex: 0 }));
  });

  it('removes a contributor and stops adding at the limit', async () => {
    const many = { ...book, contributors: Array.from({ length: 20 }, (_, i) => ({ name: `N${i}`, role: 'ctb' })) } as unknown as BookDetail;
    renderWithProviders(<BookMetadataForm book={many} saving={false} onSave={() => {}} />);
    expect((screen.getByRole('button', { name: 'Add contributor' }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: 'Remove contributor 1' }));
    expect(screen.getAllByRole('textbox', { name: /Contributor name/ })).toHaveLength(19);
    expect((screen.getByRole('button', { name: 'Add contributor' }) as HTMLButtonElement).disabled).toBe(false);
  });
});
