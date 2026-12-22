import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { Editor } from '@tiptap/core';
import { findKey } from '../components/editor/extensions';
import { activateLocale } from '../i18n';
import type { Paragraph } from '../api/books';
import { rememberFind } from '../lib/chapterSearch';
import { resetSavers } from '../lib/saver';
import { at, chapterServer, findEditor, place, write } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { openMenu, renderStudio } from '../test/studio';

const stat = (id: string, title: string) => ({ id, title, excluded: false, paragraphCount: 3, characterCount: 100 });
const detail = {
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 2, createdAt: '', updatedAt: '1', undoSplit: false, contributors: [], credits: '',
  chapters: [stat('c1', 'Chương 1'), stat('c2', 'Chương 2')],
};
const base = '/api/studio/books/b1/chapters/c1';
const para = (text: string, extra: Partial<Paragraph> = {}, marks?: Paragraph['sentences'][0]['marks']): Paragraph => ({ kind: 'text', sentences: [{ id: text, text, ...(marks ? { marks } : {}) }], ...extra });
const sceneBreak: Paragraph = { kind: 'break', sentences: [] };

beforeEach(() => {
  activateLocale('en');
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
});
afterEach(() => {
  resetSavers();
  vi.unstubAllGlobals();
});

async function page(...paragraphs: Paragraph[]) {
  const server = chapterServer(base, { id: 'c1', title: 'Chương 1', paragraphs });
  routeFetch({
    '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/books/b1': detail,
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    ...server.routes,
  });
  renderStudio('/books/b1/chapters/c1');
  const editor = await findEditor();
  /** The paragraphs of the last save. */
  const sent = () => (JSON.parse(server.calls.at(-1)!.slice(4)) as { paragraphs: unknown[]; formatted: boolean }).paragraphs;
  const stored = async () => {
    await screen.findByText('Saved', {}, { timeout: 4000 });
    return sent();
  };
  return { server, editor, stored };
}

const select = (editor: Editor, block: number, from: number, to: number) => act(() => void editor.commands.setTextSelection({ from: at(editor, block, from), to: at(editor, block, to) }));
const press = (editor: Editor, key: string, extra: Partial<KeyboardEventInit> = {}) => act(() => void fireEvent.keyDown(editor.view.dom, { key, ...extra }));
/** One typed character, through the handlers typing goes through. */
function typeKeys(editor: Editor, text: string) {
  for (const ch of text) {
    act(() => {
      const { view } = editor;
      const { from, to } = view.state.selection;
      const insert = () => (from === to ? view.state.tr.insertText(ch) : view.state.tr.insertText(ch, from, to));
      if (!view.someProp('handleTextInput', (f) => f(view, from, to, ch, insert))) view.dispatch(insert());
    });
  }
}

describe('formatting in the editor', () => {
  it('shows what a Chapter holds and sends nothing for opening it', async () => {
    const { editor, server } = await page(
      para('👍 đậm nghiêng', {}, [{ t: 'b', s: 2, e: 5 }, { t: 'br', s: 5 }, { t: 'i', s: 6, e: 13 }]),
      para('Trích.', { kind: 'quote' }),
      sceneBreak,
      para('Hết.')
    );
    expect(editor.getHTML()).toBe('<p>👍 <strong>đậm</strong><br><em>nghiêng</em></p><blockquote>Trích.</blockquote><hr><p>Hết.</p>');
    await new Promise((r) => setTimeout(r, 1200));
    expect(server.calls).toEqual([]);
  });

  it('saves a change of formatting alone, by the keys', async () => {
    const { editor, stored, server } = await page(para('một hai ba'));
    select(editor, 0, 4, 7);
    press(editor, 'b', { ctrlKey: true });
    expect(screen.queryByText('Saved')).toBeNull();
    expect(await stored()).toEqual([{ kind: 'text', text: 'một hai ba', marks: [{ t: 'b', s: 4, e: 7 }] }]);
    press(editor, 'i', { ctrlKey: true });
    expect(await stored()).toEqual([{ kind: 'text', text: 'một hai ba', marks: [{ t: 'b', s: 4, e: 7 }, { t: 'i', s: 4, e: 7 }] }]);
    press(editor, 'b', { ctrlKey: true });
    press(editor, 'i', { ctrlKey: true });
    expect(await stored()).toEqual([{ kind: 'text', text: 'một hai ba' }]);
    expect(server.calls.length).toBeGreaterThan(1);
  });

  it('has a bar over a selection for Bold, Italic and Quote, reached and left by keyboard', async () => {
    const { editor, stored } = await page(para('một hai'), { kind: 'heading', sentences: [{ id: 'h', text: 'Mục' }] });
    expect(screen.queryByRole('toolbar', { name: 'Formatting' })).toBeNull();
    select(editor, 0, 0, 3);
    const bar = within(screen.getByRole('toolbar', { name: 'Formatting' }));
    const pressed = () => bar.getAllByRole('button').map((b) => b.getAttribute('aria-pressed'));
    expect(pressed()).toEqual(['false', 'false', 'false']);
    // The bar comes after the text, so Tab goes from the selection to it.
    expect(editor.view.dom.compareDocumentPosition(screen.getByRole('toolbar', { name: 'Formatting' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const bold = bar.getByRole('button', { name: 'Bold' });
    act(() => bold.focus());
    await userEvent.keyboard('{Enter}');
    expect(pressed()).toEqual(['true', 'false', 'false']);
    await userEvent.click(bar.getByRole('button', { name: 'Italic' }));
    await userEvent.click(bar.getByRole('button', { name: 'Quote' }));
    expect(pressed()).toEqual(['true', 'true', 'true']);
    expect(await stored()).toEqual([{ kind: 'quote', text: 'một hai', marks: [{ t: 'b', s: 0, e: 3 }, { t: 'i', s: 0, e: 3 }] }, { kind: 'heading', text: 'Mục' }]);
    await userEvent.click(bar.getByRole('button', { name: 'Quote' }));
    expect(editor.state.doc.child(0).type.name).toBe('paragraph');
    act(() => bold.focus());
    await userEvent.keyboard('{Escape}');
    expect(document.activeElement).toBe(editor.view.dom);
    // A heading holds plain text.
    select(editor, 1, 0, 3);
    expect(bar.getByRole('button', { name: 'Bold' }).getAttribute('aria-disabled')).toBe('true');
    await userEvent.click(bar.getByRole('button', { name: 'Bold' }));
    expect(editor.getHTML()).toContain('<h2>Mục</h2>');
    place(editor, 0, 1);
    expect(screen.queryByRole('toolbar', { name: 'Formatting' })).toBeNull();
  });

  it('drops formatting and line breaks of a paragraph made a heading, keeping its words apart', async () => {
    const { editor, stored } = await page(para('một hai', { kind: 'quote' }, [{ t: 'b', s: 0, e: 3 }, { t: 'br', s: 3 }]));
    const menu = await openMenu('Paragraph actions');
    expect(menu.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Split chapterNot at the very start of the chapter', 'Merge with next chapter', 'Heading', 'Text', 'Scene break', 'Delete paragraph']);
    await userEvent.click(menu.getByRole('menuitem', { name: 'Heading' }));
    expect(editor.getHTML()).toBe('<h2>một hai</h2>');
    expect(await stored()).toEqual([{ kind: 'heading', text: 'một hai' }]);
  });

  it('puts a scene break after a paragraph, which can only be deleted', async () => {
    const { editor, stored } = await page(para('Một.'), para('Hai.'));
    let menu = await openMenu('Paragraph actions');
    await userEvent.click(menu.getByRole('menuitem', { name: 'Scene break' }));
    expect(editor.getHTML()).toBe('<p>Một.</p><hr><p>Hai.</p>');
    expect(editor.state.selection.$from.index(0)).toBe(2);
    expect(await stored()).toEqual([{ kind: 'text', text: 'Một.' }, { kind: 'break', text: '' }, { kind: 'text', text: 'Hai.' }]);
    // At the end there is a new paragraph to go on in.
    place(editor, 2);
    write(editor, ' /scene');
    await screen.findByRole('listbox', { name: 'Commands' });
    press(editor, 'Enter');
    expect(editor.getHTML()).toBe('<p>Một.</p><hr><p>Hai. </p><hr><p></p>');
    act(() => void editor.commands.setNodeSelection(at(editor, 1, 0) - 1));
    menu = await openMenu('Paragraph actions');
    expect(menu.getAllByRole('menuitem').map((m) => m.textContent)).toEqual(['Delete paragraph']);
  });

  it('deletes a scene break by its menu, also the only block', async () => {
    const { editor } = await page(sceneBreak, para('Một.'));
    const menu = await openMenu('Paragraph actions');
    await userEvent.click(menu.getByRole('menuitem', { name: 'Delete paragraph' }));
    expect(editor.getHTML()).toBe('<p>Một.</p>');
  });

  it('continues a quote with Enter and leaves it from an empty line; Shift+Enter breaks the line', async () => {
    const { editor, stored } = await page(para('Một.', { kind: 'quote' }));
    place(editor, 0);
    press(editor, 'Enter');
    write(editor, 'Hai.');
    press(editor, 'Enter', { shiftKey: true });
    write(editor, 'ba.');
    press(editor, 'Enter');
    press(editor, 'Enter');
    write(editor, 'Ngoài.');
    expect(editor.getHTML()).toBe('<blockquote>Một.</blockquote><blockquote>Hai.<br>ba.</blockquote><p>Ngoài.</p>');
    expect(await stored()).toEqual([{ kind: 'quote', text: 'Một.' }, { kind: 'quote', text: 'Hai. ba.', marks: [{ t: 'br', s: 4 }] }, { kind: 'text', text: 'Ngoài.' }]);
  });

  it.each([
    ['**đậm**', '<p>đầu <strong>đậm</strong></p>'],
    ['*nghiêng*', '<p>đầu <em>nghiêng</em></p>'],
  ])('formats %s as it is typed, and one Undo gives the typed characters back', async (typed, html) => {
    const { editor, stored } = await page(para('đầu'));
    place(editor, 0);
    typeKeys(editor, ` ${typed}`);
    expect(editor.getHTML()).toBe(html);
    act(() => void editor.commands.undo());
    expect(editor.state.doc.textContent).toBe(`đầu ${typed}`);
    act(() => void editor.commands.undo());
    expect(editor.state.doc.textContent).toBe('đầu');
    act(() => void editor.commands.redo());
    act(() => void editor.commands.redo());
    expect(editor.getHTML()).toBe(html);
    // What is typed next is plain, and is undone alone.
    act(() => void editor.commands.setContent('<p>đầu</p>'));
    place(editor, 0);
    typeKeys(editor, ` ${typed} sau`);
    expect(editor.getHTML()).toBe(html.replace('</p>', ' sau</p>'));
    act(() => void editor.commands.undo());
    expect(editor.getHTML()).toBe(html);
    expect(await stored()).toHaveLength(1);
  });

  it('turns "> " into a quote and "---" into a scene break', async () => {
    const { editor } = await page(para('một'));
    place(editor, 0, 0);
    typeKeys(editor, '> ');
    expect(editor.getHTML()).toBe('<blockquote>một</blockquote>');
    act(() => void editor.commands.undo());
    expect(editor.getHTML()).toBe('<p>&gt; một</p>');
    act(() => void editor.commands.setContent('<p></p>'));
    place(editor, 0);
    typeKeys(editor, '---');
    expect(editor.getHTML()).toBe('<hr><p></p>');
    act(() => void editor.commands.undo());
    expect(editor.state.doc.textContent).toBe('---');
  });

  it('formats nothing while an input method composes, inside a word or in a heading', async () => {
    const { editor } = await page(para('một'), { kind: 'heading', sentences: [{ id: 'h', text: 'Mục' }] });
    place(editor, 1);
    typeKeys(editor, ' *x*');
    place(editor, 0);
    typeKeys(editor, ' 2*3*');
    const composing = vi.spyOn(editor.view, 'composing', 'get').mockReturnValue(true);
    typeKeys(editor, ' **chữ**');
    composing.mockRestore();
    expect(editor.getHTML()).toBe('<p>một 2*3* **chữ**</p><h2>Mục *x*</h2>');
  });

  it('keeps of pasted HTML only what a Chapter supports', async () => {
    const { editor, stored } = await page(para('đầu'));
    place(editor, 0);
    const html =
      '<p> <a href="javascript:alert(1)" onclick="alert(2)">liên kết</a></p><h1>Đề <b>mục</b></h1>' +
      '<blockquote><h3>Trong</h3><p>một <cite>sách</cite></p><blockquote><p>hai<br>ba</p></blockquote></blockquote><hr>' +
      '<p><span style="font-weight:700">bốn</span> <u>năm</u> &lt;script&gt;</p><script>alert(3)</script><iframe src="https://example.invalid"></iframe><ul><li>sáu</li></ul>';
    act(() => void fireEvent.paste(editor.view.dom, { clipboardData: { getData: (type: string) => (type === 'text/html' ? html : ''), files: [] } }));
    expect(editor.getHTML()).toBe(
      '<p>đầuliên kết</p><h2>Đề mục</h2><h2>Trong</h2><blockquote>một <em>sách</em></blockquote><blockquote>hai<br>ba</blockquote><hr><p><strong>bốn</strong> năm &lt;script&gt;</p><p>sáu</p>'
    );
    expect(await stored()).toHaveLength(8);
  });

  it('decides from the paste itself whether it is plain', async () => {
    const { editor } = await page(para('đầu'));
    const paste = () => act(() => void fireEvent.paste(editor.view.dom, { clipboardData: { getData: (type: string) => (type === 'text/html' ? '<b>đậm</b>' : 'trơn'), files: [] } }));
    const fresh = () => {
      act(() => void editor.commands.setContent('<p>đầu</p>'));
      place(editor, 0);
    };
    // Shift went down here and came up elsewhere; the paste comes from the context menu.
    fresh();
    press(editor, 'Shift', { shiftKey: true });
    press(editor, 'Tab', { shiftKey: true });
    paste();
    expect(editor.getHTML()).toBe('<p>đầu<strong>đậm</strong></p>');
    // The plain-paste keys mean their own paste only.
    for (const keys of [{ ctrlKey: true }, { metaKey: true }]) {
      fresh();
      press(editor, 'V', { shiftKey: true, ...keys });
      paste();
      expect(editor.getHTML()).toBe('<p>đầutrơn</p>');
    }
    fresh();
    press(editor, 'V', { shiftKey: true, ctrlKey: true });
    await act(() => new Promise((r) => setTimeout(r, 5)));
    paste();
    expect(editor.getHTML()).toBe('<p>đầu<strong>đậm</strong></p>');
  });

  it('keeps text that stands directly inside a pasted quote in the quote', async () => {
    const { editor } = await page(para(''));
    const html = '<blockquote><p>một</p>hai <b>ba</b><div>bốn</div>năm<blockquote>sáu<p>bảy</p></blockquote><h2>Đề</h2>tám</blockquote><p>ngoài</p>';
    act(() => void fireEvent.paste(editor.view.dom, { clipboardData: { getData: (type: string) => (type === 'text/html' ? html : ''), files: [] } }));
    expect(editor.getHTML()).toBe(
      '<blockquote>một</blockquote><blockquote>hai <strong>ba</strong></blockquote><blockquote>bốn</blockquote><blockquote>năm</blockquote><blockquote>sáu</blockquote><blockquote>bảy</blockquote><h2>Đề</h2><blockquote>tám</blockquote><p>ngoài</p>'
    );
  });

  it('keeps the paragraphs of pasted line breaks and preformatted text', async () => {
    const { editor } = await page(para(''));
    const pasted = (html: string) => {
      act(() => {
        editor.commands.setContent('<p></p>');
        editor.commands.setTextSelection(1);
      });
      act(() => void fireEvent.paste(editor.view.dom, { clipboardData: { getData: (type: string) => (type === 'text/html' ? html : ''), files: [] } }));
      return editor.getHTML();
    };
    // A text file opened in a browser.
    expect(pasted('<pre style="word-wrap: break-word; white-space: pre-wrap;">Đoạn một ngắt\r\ncứng ở đây.\n\nĐoạn hai.\n \n\nĐoạn ba.\n</pre>')).toBe('<p>Đoạn một ngắt cứng ở đây.</p><p>Đoạn hai.</p><p>Đoạn ba.</p>');
    expect(pasted('<div>a<br>b<br><br>c</div>')).toBe('<p>a<br>b</p><p>c</p>');
    expect(pasted('a<br> <br> <br>b')).toBe('<p>a</p><p>b</p>');
    expect(pasted('<p><b>một<br><br>hai</b> ba</p>')).toBe('<p><strong>một</strong></p><p><strong>hai</strong> ba</p>');
    expect(pasted('<blockquote>một<br><br>hai</blockquote>')).toBe('<blockquote>một</blockquote><blockquote>hai</blockquote>');
    // A blank line that two elements share, and line ends that are only layout.
    expect(pasted('<span style="white-space: pre">một\n</span><span style="white-space: pre">\nhai</span>')).toBe('<p>một</p><p>hai</p>');
    expect(pasted('<p>một\n\nhai</p>')).toBe('<p>một hai</p>');
  });

  it('keeps bold on after Enter in a quote, as in a paragraph', async () => {
    const { editor } = await page(para(''));
    for (const start of ['<blockquote></blockquote>', '<p></p>']) {
      act(() => {
        editor.commands.setContent(start);
        editor.commands.setTextSelection(1);
      });
      press(editor, 'b', { ctrlKey: true });
      act(() => void editor.view.dispatch(editor.state.tr.insertText('một')));
      press(editor, 'Enter');
      act(() => void editor.view.dispatch(editor.state.tr.insertText('hai')));
      expect(editor.getHTML()).toContain('<strong>hai</strong>');
    }
  });

  it('puts the cursor in the text of a Chapter that starts with a scene break', async () => {
    const { editor } = await page({ kind: 'break', sentences: [] }, para('Một.'), { kind: 'break', sentences: [] });
    act(() => void editor.view.dom.focus());
    // A real browser puts its caret before the break on focus, which jsdom does not: the editor then writes its own
    // cursor, in the text, back to the page.
    const rewrite = vi.spyOn(editor.view, 'focus');
    const caret = vi.spyOn(window, 'getSelection').mockReturnValueOnce({ anchorNode: editor.view.dom } as unknown as globalThis.Selection);
    act(() => void fireEvent.focus(editor.view.dom));
    expect(rewrite).toHaveBeenCalled();
    caret.mockRestore();
    rewrite.mockRestore();
    act(() => void editor.view.dispatch(editor.state.tr.insertText('Rồi ')));
    expect(editor.getHTML()).toBe('<hr><p>Rồi Một.</p><hr>');
    // Also when the title hands the cursor down.
    act(() => void editor.commands.setNodeSelection(0));
    fireEvent.keyDown(screen.getByRole('textbox', { name: 'Chapter title' }), { key: 'Enter' });
    expect(editor.state.selection.$from.parent.type.name).toBe('paragraph');
  });

  it('does not offer a split before the first words of a Chapter', async () => {
    window.scrollTo = vi.fn();
    const server = chapterServer(base, { id: 'c1', title: 'Một', paragraphs: [sceneBreak, para('Chương 1.'), para('Một.'), para('Chương 2.'), para('Hai.')] });
    const fetch = routeFetch({
      '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': detail,
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      ...server.routes,
      [`POST ${base}/split-many`]: () => new Response(JSON.stringify({ created: [], skipped: 0 }), { status: 201 }),
    });
    rememberFind('b1', { pattern: '^chương \\d', open: true });
    renderStudio('/books/b1/chapters/c1');
    await userEvent.click(await screen.findByRole('button', { name: 'Split at all matches (1)' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Split' }));
    const call = await waitFor(() => fetch.mock.calls.find(([url]) => String(url).endsWith('/split-many'))!);
    expect(JSON.parse(String(call[1]!.body))).toEqual({ paragraphs: [3] });
  });

  it('finds words across a line break and marks them where they are', async () => {
    const { editor } = await page(para('👍 một hai', {}, [{ t: 'br', s: 5 }]));
    act(() => void editor.view.dispatch(editor.state.tr.setMeta(findKey, { re: /một hai/g, active: null })));
    const [mark] = findKey.getState(editor.state)!.set.find();
    expect(editor.state.doc.textBetween(mark.from, mark.to, undefined, ' ')).toBe('một hai');
  });

  it('changes nothing while the page is read-only, whatever asks', async () => {
    const { editor, server } = await page(para('một'), para('hai'));
    act(() => editor.setEditable(false));
    select(editor, 0, 0, 3);
    expect(screen.queryByRole('toolbar', { name: 'Formatting' })).toBeNull();
    const before = editor.getHTML();
    press(editor, 'b', { ctrlKey: true });
    press(editor, 'Enter', { shiftKey: true });
    act(() => void editor.commands.toggleBold());
    act(() => void editor.commands.setHorizontalRule());
    act(() => void editor.commands.insertContent('x'));
    typeKeys(editor, ' **x**');
    expect(editor.getHTML()).toBe(before);
    expect(server.calls).toEqual([]);
    // Words that were being composed are on the screen already.
    act(() => void editor.view.dispatch(editor.state.tr.insertText('ữ', 1).setMeta('composition', 1)));
    expect(editor.state.doc.textContent).toContain('ữ');
  });
});

describe('Versions with formatting', () => {
  it('shows them formatted and marks a paragraph whose format changed', async () => {
    const server = chapterServer(base, { id: 'c1', title: 'Chương 1', paragraphs: [para('Một.'), para('Hai.', {}, [{ t: 'b', s: 0, e: 4 }]), sceneBreak] });
    routeFetch({
      '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': detail,
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      ...server.routes,
      [`${base}/versions`]: [{ n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ' }],
      [`${base}/versions/1`]: { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ', paragraphs: [para('Một.'), para('Hai.', { kind: 'quote' }, [{ t: 'i', s: 0, e: 4 }]), sceneBreak] },
    });
    renderStudio('/books/b1/chapters/c1');
    await findEditor();
    await userEvent.click((await openMenu('Chapter actions')).getByRole('menuitem', { name: 'Versions' }));
    const view = within(await screen.findByRole('region', { name: 'Versions' }));
    await userEvent.click((await view.findAllByRole('button', { name: /Cũ/ }))[0]);
    const quote = await view.findByText('Hai.');
    expect(quote.closest('em')).toBeTruthy();
    expect(quote.closest('blockquote')!.getAttribute('data-changed')).toBe('true');
    expect(view.getByText('Một.').getAttribute('data-changed')).toBeNull();
    expect(view.getByRole('separator')).toBeTruthy();
  });
});
