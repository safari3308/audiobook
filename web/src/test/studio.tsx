import { Route, Routes, useNavigate, type NavigateFunction } from 'react-router-dom';
import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { BookPage } from '../pages/BookPage';
import { BooksPage } from '../pages/BooksPage';
import { ChapterPage } from '../pages/ChapterPage';
import { PreviewPage } from '../pages/PreviewPage';
import { renderWithProviders } from './helpers';

let navigate: NavigateFunction;
function History() {
  navigate = useNavigate();
  return null;
}
/** What the browser's Back (-1) and Forward (1) buttons do. */
export const historyGo = (delta: number) => act(async () => navigate(delta));

/** Renders the Studio pages at a route, nested the way App nests them. */
export function renderStudio(route: string | { pathname: string; state: unknown }) {
  return renderWithProviders(
    <>
    <History />
    <Routes>
      <Route index element={<BooksPage locale="en" onLocaleChange={() => {}} />} />
      <Route path="books/:id" element={<BookPage />}>
        <Route path="chapters/:cid" element={<ChapterPage />} />
        <Route path="preview/:cid" element={<PreviewPage />} />
      </Route>
    </Routes>
    </>,
    route
  );
}

/** Opens a menu by the name of its button and returns queries for it. */
export async function openMenu(button: string | RegExp) {
  await userEvent.click(await screen.findByRole('button', { name: button }));
  return within(await screen.findByRole('menu'));
}

/** Runs one item of a menu. */
export async function choose(button: string | RegExp, item: string | RegExp) {
  const menu = await openMenu(button);
  await userEvent.click(menu.queryByRole('menuitemradio', { name: item }) ?? menu.getByRole('menuitem', { name: item }));
}

/** Opens the narrator voice popover once the voices are loaded. */
export async function openVoice() {
  await userEvent.click(await screen.findByRole('button', { name: /^Narrator voice/ }));
  const popover = within(await screen.findByRole('dialog', { name: 'Narrator voice' }));
  await within(popover.getByRole('listbox')).findAllByRole('option');
  return popover;
}
