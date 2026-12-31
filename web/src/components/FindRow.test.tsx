import { createRef } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { activateLocale } from '../i18n';
import { FindRow } from './FindRow';

beforeEach(() => activateLocale('en'));

function renderRow(overrides: Partial<Parameters<typeof FindRow>[0]> = {}) {
  const props: Parameters<typeof FindRow>[0] = {
    pattern: '',
    onPattern: vi.fn(),
    patternError: '',
    matchCount: 0,
    current: -1,
    onStep: vi.fn(),
    splittable: 0,
    pending: false,
    busy: false,
    onSplitAll: vi.fn(),
    onClose: vi.fn(),
    input: createRef<HTMLInputElement>(),
    ...overrides,
  };
  const utils = render(
    <I18nProvider i18n={i18n}>
      <FindRow {...props} />
    </I18nProvider>,
  );
  return { ...utils, props };
}

describe('FindRow', () => {
  it('suppresses No matches and stale regex errors while pending', () => {
    const { rerender, props } = renderRow({ pattern: 'abc', pending: true, matchCount: 0 });
    expect(screen.queryByText('No matches')).toBeNull();

    rerender(
      <I18nProvider i18n={i18n}>
        <FindRow {...props} pattern="abc" patternError="bad regex" pending />
      </I18nProvider>,
    );
    expect(screen.queryByRole('alert')).toBeNull();

    rerender(
      <I18nProvider i18n={i18n}>
        <FindRow {...props} pattern="abc" patternError="" pending={false} matchCount={0} />
      </I18nProvider>,
    );
    expect(screen.getByText('No matches')).toBeTruthy();
  });

  it('steps matches, splits, and closes with Escape or the close button', async () => {
    const { props } = renderRow({
      pattern: 'ch',
      matchCount: 3,
      current: 1,
      splittable: 2,
    });
    expect(screen.getByText('2 of 3')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Previous match' }));
    await userEvent.click(screen.getByRole('button', { name: 'Next match' }));
    expect(props.onStep).toHaveBeenNthCalledWith(1, -1);
    expect(props.onStep).toHaveBeenNthCalledWith(2, 1);

    await userEvent.click(screen.getByRole('button', { name: 'Split at all matches (2)' }));
    expect(props.onSplitAll).toHaveBeenCalledTimes(1);

    await userEvent.type(screen.getByRole('searchbox'), '{Escape}');
    expect(props.onClose).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', { name: 'Close find' }));
    expect(props.onClose).toHaveBeenCalledTimes(2);
  });
});
