import './editor.css';
import { useCallback, useEffect, useId, useImperativeHandle, useRef, useState, type MouseEvent, type Ref } from 'react';
import { Editor } from '@tiptap/core';
import { Document } from '@tiptap/extension-document';
import { Heading } from '@tiptap/extension-heading';
import { Paragraph } from '@tiptap/extension-paragraph';
import { Text } from '@tiptap/extension-text';
import { UndoRedo } from '@tiptap/extensions';
import { TextSelection } from '@tiptap/pm/state';
import { GripVertical } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import { blocksOf, clean, docOf, filled, type Block, type DocNode } from '../../lib/editorText';
import type { CommandId, CommandItem } from '../../lib/slashCommands';
import { iconButton, Menu, type MenuAction } from '../Menu';
import { CommandMenu, optionId, type OpenCommands } from './CommandMenu';
import { Commands, Find, findKey, insertPlainText, Keys, plainTextOf, type FindMarks } from './extensions';

/** A place in the text. */
export interface Cursor {
  index: number;
  /** The block's text, and the part of it before the cursor. */
  text: string;
  before: string;
  /** No text of the Chapter is before the cursor, or after it. */
  atStart: boolean;
  atEnd: boolean;
}

export interface EditorHandle {
  blocks: () => Block[];
  cursor: () => Cursor;
  focus: (where?: 'start' | 'end') => void;
  composing: () => boolean;
  setKind: (index: number, kind: Block['kind']) => void;
  deleteBlock: (index: number) => void;
}

interface Props {
  ref: Ref<EditorHandle>;
  /** The text when the editor is made; later changes come from typing only. */
  initial: Block[];
  onChange: (blocks: Block[]) => void;
  find: FindMarks;
  /** Changes when the current match is to be scrolled to. */
  reveal: number;
  readOnly?: boolean;
  /** The commands at a place, filtered by what was typed. */
  commands: (query: string, at: Cursor) => CommandItem[];
  onCommand: (id: CommandId, at: Cursor) => void;
  /** The menu of the handle beside a paragraph. */
  paragraphActions: (at: Cursor) => MenuAction[];
  /** ArrowUp on the first line. */
  onUp: () => boolean;
  autoFocus?: boolean;
}

const childBlocks = (editor: Editor) => Array.from(editor.view.dom.children) as HTMLElement[];

/** Describes the place at a document position, leaving out `skip` characters after it (the "/query" typed there). */
function cursorAt(editor: Editor, pos: number, skip = 0): Cursor {
  const $pos = editor.state.doc.resolve(pos);
  const index = $pos.index(0);
  const whole = index < editor.state.doc.childCount ? editor.state.doc.child(index).textContent : '';
  const offset = $pos.depth > 0 ? $pos.parentOffset : 0;
  const before = whole.slice(0, offset);
  const text = before + whole.slice(offset + skip);
  const blocks = blocksOf(editor.getJSON() as DocNode);
  return {
    index,
    text,
    before,
    atStart: clean(before) === '' && filled(blocks.slice(0, index)).length === 0,
    atEnd: clean(text.slice(before.length)) === '' && filled(blocks.slice(index + 1)).length === 0,
  };
}

/** The position inside block `index`, at its start. */
function blockStart(editor: Editor, index: number) {
  let pos = 0;
  for (let i = 0; i < index; i++) pos += editor.state.doc.child(i).nodeSize;
  return pos;
}

/** The Chapter's text as one page: paragraphs and headings, nothing else. */
export function TextEditor({ ref, initial, onChange, find, commands, onCommand, paragraphActions, onUp, reveal, readOnly = false, autoFocus = false }: Props) {
  const { t } = useLingui();
  const menuId = useId();
  const host = useRef<HTMLDivElement>(null);
  const wrapper = useRef<HTMLDivElement>(null);
  const editorRef = useRef<Editor | null>(null);
  const [open, setOpen] = useState<OpenCommands | null>(null);
  const openRef = useRef(open);
  const [handle, setHandle] = useState<{ index: number; top: number } | null>(null);
  const runRef = useRef<(item: CommandItem) => void>(() => {});
  const props = useRef({ onChange, commands, onCommand, onUp });
  useEffect(() => {
    props.current = { onChange, commands, onCommand, onUp };
  });

  const show = useCallback((next: OpenCommands | null) => {
    openRef.current = next;
    setOpen(next);
  }, []);

  const placeHandle = useCallback((index: number) => {
    const editor = editorRef.current;
    const box = wrapper.current;
    if (!editor || !box) return;
    const blocks = childBlocks(editor);
    const i = Math.max(0, Math.min(index, blocks.length - 1));
    const top = blocks[i] ? blocks[i].getBoundingClientRect().top - box.getBoundingClientRect().top : 0;
    setHandle((h) => (h && h.index === i && h.top === top ? h : { index: i, top }));
  }, []);

  const label = t`Chapter text`;
  const initialRef = useRef(initial);
  const labelRef = useRef(label);
  const autoFocusRef = useRef(autoFocus);

  useEffect(() => {
    let choose: (item: CommandItem) => void = () => {};
    const editor = new Editor({
      element: host.current!,
      injectCSS: false,
      // Typed text is never turned into something else.
      enableInputRules: false,
      enablePasteRules: false,
      content: docOf(initialRef.current),
      extensions: [
        Document,
        Paragraph,
        Heading.configure({ levels: [2] }),
        Text,
        UndoRedo,
        Find,
        Keys.configure({ onUp: () => props.current.onUp() }),
        Commands.configure({
          items: (query, e) => props.current.commands(query, cursorAt(e, e.state.selection.from - query.length - 1, query.length + 1)),
          run: (e, item, range) => {
            e.commands.deleteRange(range);
            props.current.onCommand(item.id, cursorAt(e, e.state.selection.from));
          },
          render: () => {
            const update = (p: { items: CommandItem[]; clientRect?: (() => DOMRect | null) | null; command: (item: CommandItem) => void }) => {
              choose = p.command;
              const rect = p.clientRect?.();
              const at = { left: rect?.left ?? 0, top: rect?.top ?? 0, bottom: rect?.bottom ?? 0 };
              // A new list starts at the first command that can run here; the arrows' choice stays while it is the same.
              const same = openRef.current?.items.map((i) => i.id).join() === p.items.map((i) => i.id).join();
              const kept = same ? openRef.current!.index : Math.max(0, p.items.findIndex((i) => !i.reason));
              show(p.items.length > 0 ? { items: p.items, index: kept, at } : null);
            };
            return {
              onStart: update,
              onUpdate: update,
              onKeyDown: ({ event }) => {
                const current = openRef.current;
                if (event.key === 'Escape') {
                  // The "/" stays as text; the key goes no further.
                  event.stopPropagation();
                  show(null);
                  return current !== null;
                }
                if (!current || event.isComposing) return false;
                const move = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : 0;
                if (move !== 0) {
                  show({ ...current, index: (current.index + move + current.items.length) % current.items.length });
                  return true;
                }
                if (event.key === 'Enter') {
                  const item = current.items[current.index];
                  if (!item.reason) choose(item);
                  return true;
                }
                return false;
              },
              onExit: () => show(null),
            };
          },
        }),
      ],
      editorProps: {
        attributes: { 'aria-label': labelRef.current, 'aria-multiline': 'true', role: 'textbox', 'data-editor': '' },
        handlePaste: (view, event) => {
          if (!event.clipboardData) return false;
          insertPlainText(view, plainTextOf(event.clipboardData));
          return true;
        },
        // Text moved inside the editor keeps its own way; anything dropped from outside comes in as plain text.
        handleDrop: (view, event, _slice, moved) => {
          if (moved || !event.dataTransfer) return false;
          event.preventDefault();
          // Where the mouse let go, not where the cursor was.
          const at = view.posAtCoords({ left: event.clientX, top: event.clientY });
          if (at) view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(at.pos))));
          insertPlainText(view, plainTextOf(event.dataTransfer));
          return true;
        },
      },
      onUpdate: ({ editor: e }) => {
        props.current.onChange(blocksOf(e.getJSON() as DocNode));
        // The handle stays on a paragraph that exists, also when the one it was on is gone.
        setHandle((h) => (h && h.index >= e.state.doc.childCount ? { ...h, index: e.state.doc.childCount - 1 } : h));
      },
      onSelectionUpdate: ({ editor: e }) => placeHandle(e.state.selection.$from.index(0)),
    });
    runRef.current = (item) => choose(item);
    editorRef.current = editor;
    placeHandle(0);
    if (autoFocusRef.current) editor.view.focus();
    return () => {
      editorRef.current = null;
      editor.destroy();
      show(null);
    };
  }, [placeHandle, show]);

  const { re, active } = find;
  useEffect(() => {
    const editor = editorRef.current;
    if (editor) editor.view.dispatch(editor.state.tr.setMeta(findKey, { re, active }));
  }, [re, active]);
  // Scrolling follows the author's steps only: editing above a match moves it without moving the page.
  const shown = useRef(0);
  useEffect(() => {
    const editor = editorRef.current;
    if (!editor || shown.current === reveal || active === null) return;
    shown.current = reveal;
    childBlocks(editor)[active]?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [reveal, active]);
  useEffect(() => {
    editorRef.current?.setEditable(!readOnly, false);
  }, [readOnly]);

  // The text keeps the focus while the list is open; it says which command the arrows are on.
  const selected = open?.items[open.index];
  useEffect(() => {
    const dom = editorRef.current?.view.dom;
    if (!dom) return;
    if (selected) {
      dom.setAttribute('aria-controls', menuId);
      dom.setAttribute('aria-activedescendant', optionId(menuId, selected.id));
    } else {
      dom.removeAttribute('aria-controls');
      dom.removeAttribute('aria-activedescendant');
    }
  }, [menuId, selected]);

  useImperativeHandle(
    ref,
    () => ({
      blocks: () => blocksOf(editorRef.current!.getJSON() as DocNode),
      cursor: () => cursorAt(editorRef.current!, editorRef.current!.state.selection.from),
      focus: (where) => {
        const editor = editorRef.current;
        if (!editor) return;
        if (where) editor.commands.setTextSelection(where === 'start' ? 1 : editor.state.doc.content.size - 1);
        editor.view.focus();
      },
      composing: () => editorRef.current?.view.composing ?? false,
      setKind: (index, kind) => {
        const editor = editorRef.current;
        // A command dispatched by hand is not stopped by the editor being read-only.
        if (!editor?.isEditable || index >= editor.state.doc.childCount) return;
        const { heading, paragraph } = editor.schema.nodes;
        const from = blockStart(editor, index) + 1;
        const to = from + editor.state.doc.child(index).content.size;
        editor.view.dispatch(editor.state.tr.setBlockType(from, to, kind === 'heading' ? heading : paragraph, kind === 'heading' ? { level: 2 } : undefined));
        editor.view.focus();
      },
      deleteBlock: (index) => {
        const editor = editorRef.current;
        if (!editor?.isEditable || index >= editor.state.doc.childCount) return;
        const from = blockStart(editor, index);
        const node = editor.state.doc.child(index);
        // The last block stays, empty: there is always a place to type.
        const tr = editor.state.doc.childCount === 1 ? editor.state.tr.delete(from + 1, from + node.nodeSize - 1) : editor.state.tr.delete(from, from + node.nodeSize);
        editor.view.dispatch(tr.scrollIntoView());
        editor.view.focus();
      },
    }),
    []
  );

  /** The handle follows the mouse, down the whole height of a paragraph, also beside it. */
  function follow(e: MouseEvent) {
    const editor = editorRef.current;
    if (!editor || (e.target as Element).closest('[data-handle]') || wrapper.current?.querySelector('[data-handle] [aria-expanded="true"]')) return;
    const blocks = childBlocks(editor);
    let low = 0;
    let high = blocks.length - 1;
    while (low < high) {
      const mid = (low + high) >> 1;
      if (blocks[mid].getBoundingClientRect().bottom < e.clientY) low = mid + 1;
      else high = mid;
    }
    placeHandle(low);
  }

  const at = (): Cursor => {
    const editor = editorRef.current!;
    const index = Math.min(handle?.index ?? 0, editor.state.doc.childCount - 1);
    // The paragraph's commands act from its start.
    return cursorAt(editor, blockStart(editor, index) + 1);
  };

  return (
    <div ref={wrapper} onMouseMove={follow} className="chapter-editor group/editor relative pl-10 pr-10">
      {/* Before the text, so Shift+Tab reaches it. While it is hidden it takes no clicks. */}
      <div
        data-handle=""
        hidden={readOnly}
        className="pointer-events-none absolute left-1 opacity-0 focus-within:pointer-events-auto focus-within:opacity-100 group-hover/editor:pointer-events-auto group-hover/editor:opacity-100"
        style={{ top: handle?.top ?? 0 }}
      >
        <Menu label={t`Paragraph actions`} actions={() => (editorRef.current ? paragraphActions(at()) : [])} className={`${iconButton} mt-0.5 size-7`}>
          <GripVertical aria-hidden="true" className="size-4" />
        </Menu>
      </div>
      <div ref={host} />
      {open ? <CommandMenu id={menuId} {...open} onChoose={(item) => runRef.current(item)} /> : null}
    </div>
  );
}
