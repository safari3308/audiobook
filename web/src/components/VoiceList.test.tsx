import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { TtsVoice } from '../api/narration';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { VoiceList } from './VoiceList';

const voice = (id: string, over: Partial<TtsVoice> = {}): TtsVoice => ({ id, name: id, gender: '', description: '', languages: ['vi'], ...over });
const voices = [
  voice('Hải Đăng', { gender: 'male', description: 'Nam · Bắc · Phong cách tự nhiên', source: 'builtin', default: true }),
  voice('xiaoao', { displayName: 'Tiểu Áo', gender: 'female', region: { vi: 'south' }, speakingRate: { vi: 4.5, en: 2.5 }, source: 'service' }),
  voice('an-voice', { source: 'bundle' }),
];

function Harness({ list = voices, start = '', missing = '', disabled = false, language = 'vi', onChange = () => {} }: { list?: TtsVoice[]; start?: string; missing?: string; disabled?: boolean; language?: string; onChange?: (id: string) => void }) {
  const [value, setValue] = useState(start);
  return (
    <VoiceList
      voices={list}
      value={value}
      onChange={(id) => {
        setValue(id);
        onChange(id);
      }}
      language={language}
      disabled={disabled}
      missing={missing}
    />
  );
}
const options = () => within(screen.getByRole('listbox')).queryAllByRole('option');
const texts = () => options().map((o) => o.textContent);
const chosen = () => options().filter((o) => o.getAttribute('aria-selected') === 'true').map((o) => o.textContent);

beforeEach(() => activateLocale('en'));

describe('VoiceList', () => {
  it('groups the voices and shows what is known about each', () => {
    renderWithProviders(<Harness />);
    const own = within(screen.getByRole('group', { name: 'Your voices' })).getAllByRole('option');
    expect(own.map((o) => o.textContent)).toEqual(['Tiểu ÁoxiaoaoFemale · Southern · 4.5 syllables/s', 'an-voice']);
    const builtIn = within(screen.getByRole('group', { name: 'Built-in' })).getAllByRole('option');
    expect(builtIn.map((o) => o.textContent)).toEqual(['Hải ĐăngDefaultNam · Bắc · Phong cách tự nhiên']);
  });

  it('uses the region and rate of the language, and one list when no source is known', () => {
    renderWithProviders(<Harness language="en" list={[voice('a', { region: { en: 'uk' }, speakingRate: { en: 2.5 } }), voice('b', { region: { en: 'mars' } })]} />);
    expect(texts()).toEqual(['aBritish · 2.5 words/s', 'bmars']);
    expect(screen.queryByRole('group')).toBeNull();
  });

  it('searches without accents and filters by gender', async () => {
    renderWithProviders(<Harness />);
    const search = screen.getByRole('searchbox', { name: 'Search voices' });
    await userEvent.type(search, 'tieu ao');
    expect(texts()).toHaveLength(1);
    expect(screen.getByText('1 voice')).toBeTruthy();
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Gender' }), 'Male');
    expect(texts()).toEqual([]);
    expect(screen.getByText('No voices match.')).toBeTruthy();
    await userEvent.clear(search);
    expect(texts()).toHaveLength(1);
  });

  it('chooses with the keyboard in the order shown, starting from the search field', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    renderWithProviders(<Harness />);
    const list = screen.getByRole('listbox', { name: 'Narrator voice' });
    screen.getByRole('searchbox').focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(list);
    await userEvent.keyboard('{ArrowDown}');
    expect(chosen()[0]).toContain('Tiểu Áo');
    expect(document.getElementById(list.getAttribute('aria-activedescendant') ?? '')?.textContent).toContain('Tiểu Áo');
    await userEvent.keyboard('{End}{ArrowDown}');
    expect(chosen()[0]).toContain('Hải Đăng');
    await userEvent.keyboard('{ArrowUp}');
    expect(chosen()).toEqual(['an-voice']);
    await userEvent.keyboard('{Home}{ArrowUp}');
    expect(chosen()[0]).toContain('Tiểu Áo');
    expect(scroll).toHaveBeenCalled();
  });

  it('keeps a saved voice the service no longer lists, by its id', async () => {
    renderWithProviders(<Harness start="old-voice" missing="old-voice" />);
    expect(texts()[0]).toBe('old-voiceNot available now');
    expect(chosen()).toEqual(['old-voiceNot available now']);
    await userEvent.type(screen.getByRole('searchbox'), 'zzz');
    expect(texts()).toEqual(['old-voiceNot available now']);
  });

  it('cannot be changed while disabled, but can be searched', async () => {
    const onChange = vi.fn();
    renderWithProviders(<Harness disabled onChange={onChange} />);
    await userEvent.click(options()[0]);
    screen.getByRole('listbox').focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(onChange).not.toHaveBeenCalled();
    await userEvent.type(screen.getByRole('searchbox'), 'an-voice');
    expect(texts()).toEqual(['an-voice']);
  });
});
