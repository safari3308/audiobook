import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '../test/helpers';
import userEvent from '@testing-library/user-event';
import { Inspector } from './Inspector';
import type { InspectorTab } from '../lib/layoutStorage';

function Harness({ start = 'metadata' }: { start?: InspectorTab }) {
  const [tab, setTab] = useState<InspectorTab>(start);
  return <Inspector tab={tab} onTab={setTab} metadata={<p>meta body</p>} narration={<p>narration body</p>} publish={<p>publish body</p>} exportPanel={<p>export body</p>} />;
}

describe('Inspector', () => {
  it('shows Metadata first and switches tabs', async () => {
    renderWithProviders(<Harness />);
    expect(screen.getByText('meta body')).toBeTruthy();
    expect(screen.queryByText('narration body')).toBeNull();
    await userEvent.click(screen.getByRole('tab', { name: 'Narration' }));
    expect(screen.getByText('narration body')).toBeTruthy();
    expect(screen.getByRole('tab', { name: 'Narration' }).getAttribute('aria-selected')).toBe('true');
    await userEvent.click(screen.getByRole('tab', { name: 'Publish' }));
    expect(screen.getByText('publish body')).toBeTruthy();
    expect(screen.queryByText('meta body')).toBeNull();
    await userEvent.click(screen.getByRole('tab', { name: 'Export' }));
    expect(screen.getByText('export body')).toBeTruthy();
  });

  it('moves between tabs with the arrow keys and only the open tab is in the tab order', async () => {
    renderWithProviders(<Harness />);
    const meta = screen.getByRole('tab', { name: 'Metadata' });
    expect(meta.getAttribute('tabindex')).toBe('0');
    expect(screen.getByRole('tab', { name: 'Narration' }).getAttribute('tabindex')).toBe('-1');
    meta.focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(screen.getByText('narration body')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Narration' }));
    await userEvent.keyboard('{ArrowLeft}{ArrowLeft}');
    expect(screen.getByText('export body')).toBeTruthy(); // wraps around to the last tab
  });
});
