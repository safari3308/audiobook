import './editor.css';
import { useCallback, useEffect, useId, useImperativeHandle, useRef, useState, type MouseEvent, type Ref } from 'react';
import { Editor } from '@tiptap/core';
import { Document } from '@tiptap/extension-document';
import { Paragraph } from '@tiptap/extension-paragraph';
import { Text } from '@tiptap/extension-text';
import { Gapcursor, UndoRedo } from '@tiptap/extensions';
import { Selection, TextSelection } from '@tiptap/pm/state';
import { GripVertical } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import { clean, docOf, type Block } from '../../lib/editorText';
import type { CommandId, CommandItem } from '../../lib/slashCommands';
import { iconButton, Menu, type MenuAction } from '../Menu';
import { blocksOf, textOf } from './blocks';
import { CommandMenu, optionId, type OpenCommands } from './CommandMenu';
import { formatting, insertSceneBreak, preparePasted, setKind, splitAtBlankLines } from './formatting';
import { barAt, FormatBar, type Bar, type Format } from './FormatBar';
import { Commands, Find, findKey, insertPlainText, Keys, plainTextOf, type FindMarks } from './extensions';
import { Spellcheck, spellcheckKey } from '../../extensions/spellcheck';
import type { SpellIssue } from '../../api/spellcheck';
import { paragraphOffsetToPmPos } from '../../lib/spellcheck';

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
  setKind: (index: number, kind: Exclude<Block['kind'], 'break'>) => void;
  /** Puts a scene break after a paragraph, or in place of an empty one. */
  sceneBreak: (index: number) => void;
  deleteBlock: (index: number) => void;
  /** Replaces one Spell Check issue span in-place, preserving Formatting Marks and Undo. */
  replaceSpellSpan: (paragraphIndex: number, start: number, end: number, original: string, replacement: string, lead?: number) => boolean;
  /** Scrolls a paragraph block (offset by `lead` for read-aloud titles) into view. */
  scrollToBlock: (paragraphIndex: number, lead?: number) => void;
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
  /** Inline Spell Check issues to decorate in TipTap. */
  spellIssues?: readonly SpellIssue[];
  /** Number of leading paragraphs outside TipTap (1 when the Chapter title is read aloud). */
  spellLead?: number;
  /** Currently focused/jumped Spell Check issue ID. */
  activeSpellId?: string | null;
  /** Called when the author clicks an underlined Spell Check span. */
  onSpellIssueClick?: (issue: SpellIssue, rect: DOMRect) => void;
}

/** The first or last place in the text where the cursor can stand: a scene break is not one. */
function textEnd(editor: Editor, where: 'start' | 'end') {
  const { doc } = editor.state;
  return Selection.findFrom(doc.resolve(where === 'start' ? 0 : doc.content.size), where === 'start' ? 1 : -1, true);
}

const childBlocks = (editor: Editor) => Array.from(editor.view.dom.children) as HTMLElement[];

/** Describes the place at a document position, leaving out `skip` characters after it (the "/query" typed there). */
function cursorAt(editor: Editor, pos: number, skip = 0): Cursor {
  const $pos = editor.state.doc.resolve(pos);
  const index = $pos.index(0);
  const whole = index < editor.state.doc.childCount ? textOf(editor.state.doc.child(index)) : '';
  const offset = $pos.depth > 0 ? $pos.parentOffset : 0;
  const before = whole.slice(0, offset);
  const text = before + whole.slice(offset + skip);
  const blocks = blocksOf(editor.state.doc);
  const empty = (list: Block[]) => list.every((b) => clean(b.text) === '');
  return {
    index,
    text,
    before,
    atStart: clean(before) === '' && empty(blocks.slice(0, index)),
    atEnd: clean(text.slice(before.length)) === '' && empty(blocks.slice(index + 1)),
  };
}

/** The position inside block `index`, at its start. */
function blockStart(editor: Editor, index: number) {
  let pos = 0;
  for (let i = 0; i < index; i++) pos += editor.state.doc.child(i).nodeSize;
  return pos;
}

const EMPTY_SPELL_ISSUES: readonly SpellIssue[] = [];

/** The Chapter's text as one page: paragraphs, headings, quotes and scene breaks. */
export function TextEditor({
  ref,
  initial,
  onChange,
  find,
  commands,
  onCommand,
  paragraphActions,
  onUp,
  reveal,
  readOnly = false,
  autoFocus = false,
  spellIssues = EMPTY_SPELL_ISSUES,
  spellLead = 0,
  activeSpellId = null,
  onSpellIssueClick,
}: Props) {
  const { t } = useLingui();
  const menuId = useId();
  const host = useRef<HTMLDivElement>(null);
  const wrapper = useRef<HTMLDivElement>(null);
  const editorRef = useRef<Editor | null>(null);
  const [open, setOpen] = useState<OpenCommands | null>(null);
  const openRef = useRef(open);
  const [handle, setHandle] = useState<{ index: number; top: number } | null>(null);
  const runRef = useRef<(item: CommandItem) => void>(() => {});
  const [bar, setBar] = useState<Bar | null>(null);
  // Set by the plain-paste keys for the paste they make, and only that one.
  const plainPaste = useRef(false);
  // Set while this editor hands pasted HTML to itself.
  const pastingHTML = useRef(false);
  const props = useRef({ onChange, commands, onCommand, onUp, onSpellIssueClick });
  useEffect(() => {
    props.current = { onChange, commands, onCommand, onUp, onSpellIssueClick };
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
        Text,
        ...formatting,
        Gapcursor,
        UndoRedo,
        Find,
        Spellcheck.configure({
          onIssueClick: (issue, rect) => props.current.onSpellIssueClick?.(issue, rect),
        }),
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
        handleKeyDown: (_view, event) => {
          if (event.shiftKey && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'v') {
            plainPaste.current = true;
            // The paste is what the browser does with this very key: nothing later is meant.
            window.setTimeout(() => (plainPaste.current = false));
          }
          return false;
        },
        handleDOMEvents: {
          // A browser that focuses a text starting with a scene break puts its caret before the break, outside every
          // paragraph, and typing there makes a new one. The cursor the editor holds is in the text.
          focus: (view) => {
            const caret = window.getSelection();
            if (caret?.anchorNode === view.dom && view.state.selection.$from.parent.isTextblock) view.focus();
            return false;
          },
        },
        // HTML goes through the editor's schema, which keeps the supported formatting and nothing else.
        handlePaste: (view, event) => {
          if (!event.clipboardData || pastingHTML.current) return false;
          const html = event.clipboardData.getData('text/html');
          if (!plainPaste.current && html) {
            // Read again as HTML: the editor itself takes a paste for plain text when it believes Shift is down, which
            // it goes on believing after a Shift that was released outside it.
            pastingHTML.current = true;
            try {
              view.pasteHTML(html, event);
            } finally {
              pastingHTML.current = false;
            }
            return true;
          }
          insertPlainText(view, plainTextOf(event.clipboardData));
          return true;
        },
        transformPastedHTML: preparePasted,
        transformPasted: (slice, view) => splitAtBlankLines(slice, view.state.schema),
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
      onTransaction: ({ editor: e }) => setBar(barAt(e, wrapper.current)),
      onUpdate: ({ editor: e }) => {
        props.current.onChange(blocksOf(e.state.doc));
        // The handle stays on a paragraph that exists, also when the one it was on is gone.
        setHandle((h) => (h && h.index >= e.state.doc.childCount ? { ...h, index: e.state.doc.childCount - 1 } : h));
      },
      onSelectionUpdate: ({ editor: e }) => placeHandle(e.state.selection.$from.index(0)),
    });
    runRef.current = (item) => choose(item);
    editorRef.current = editor;
    // Without this the cursor of a text that starts with a scene break is the break itself, which typing replaces.
    const start = textEnd(editor, 'start');
    if (start) editor.view.dispatch(editor.state.tr.setSelection(start));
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
  useEffect(() => {
    const editor = editorRef.current;
    if (editor) editor.view.dispatch(editor.state.tr.setMeta(spellcheckKey, { issues: spellIssues, lead: spellLead, activeId: activeSpellId }));
  }, [spellIssues, spellLead, activeSpellId]);
  // Scrolling follows the author's steps only: editing above a match moves it without moving the page.
  const shown = useRef(0);
  useEffect(() => {
    const editor = editorRef.current;
    if (!editor || shown.current === reveal || active === null) return;
    shown.current = reveal;
    childBlocks(editor)[active]?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [reveal, active]);
  useEffect(() => {
    const editor = editorRef.current;
    editor?.setEditable(!readOnly, false);
    if (editor) setBar(barAt(editor, wrapper.current));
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
      blocks: () => blocksOf(editorRef.current!.state.doc),
      cursor: () => cursorAt(editorRef.current!, editorRef.current!.state.selection.from),
      focus: (where) => {
        const editor = editorRef.current;
        if (!editor) return;
        const end = where && textEnd(editor, where);
        if (end) editor.view.dispatch(editor.state.tr.setSelection(end));
        editor.view.focus();
      },
      composing: () => editorRef.current?.view.composing ?? false,
      setKind: (index, kind) => {
        const editor = editorRef.current;
        if (!editor?.isEditable || index >= editor.state.doc.childCount) return;
        const from = blockStart(editor, index);
        setKind(editor, from + 1, from + editor.state.doc.child(index).nodeSize - 1, kind);
        editor.view.focus();
      },
      sceneBreak: (index) => {
        const editor = editorRef.current;
        if (!editor?.isEditable) return;
        insertSceneBreak(editor, index);
        editor.view.focus();
      },
      deleteBlock: (index) => {
        const editor = editorRef.current;
        if (!editor?.isEditable || index >= editor.state.doc.childCount) return;
        const from = blockStart(editor, index);
        const node = editor.state.doc.child(index);
        // The last block stays, empty: there is always a place to type.
        const only = editor.state.doc.childCount === 1;
        const tr = only && node.isTextblock ? editor.state.tr.delete(from + 1, from + node.nodeSize - 1) : only ? editor.state.tr.replaceWith(from, from + node.nodeSize, editor.schema.nodes.paragraph.create()) : editor.state.tr.delete(from, from + node.nodeSize);
        editor.view.dispatch(tr.scrollIntoView());
        editor.view.focus();
      },
      replaceSpellSpan: (paragraphIndex, start, end, original, replacement, lead = 0) => {
        const editor = editorRef.current;
        if (!editor?.isEditable) return false;
        const pos = paragraphOffsetToPmPos(editor.state.doc, paragraphIndex, start, end, lead);
        if (!pos) return false;
        const current = editor.state.doc.textBetween(pos.from, pos.to, undefined, ' ');
        if (original && current !== original) return false;
        // Preserve inline formatting marks (bold/italic) of the first text node in the replaced span.
        let marks: readonly import('@tiptap/pm/model').Mark[] | null = null;
        editor.state.doc.nodesBetween(pos.from, pos.to, (node) => {
          if (marks === null && node.isText) marks = node.marks;
          return marks === null;
        });
        const node = editor.schema.text(replacement, marks ?? undefined);
        editor.view.dispatch(editor.state.tr.replaceWith(pos.from, pos.to, node).scrollIntoView());
        editor.view.focus();
        return true;
      },
      scrollToBlock: (paragraphIndex, lead = 0) => {
        const editor = editorRef.current;
        if (!editor) return;
        const blockIndex = paragraphIndex - lead;
        if (blockIndex < 0 || blockIndex >= editor.state.doc.childCount) return;
        childBlocks(editor)[blockIndex]?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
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
    // The paragraph's commands act from its start. A scene break has no inside.
    return cursorAt(editor, blockStart(editor, index) + (editor.state.doc.child(index).isTextblock ? 1 : 0));
  };

  function toggle(format: Format) {
    const editor = editorRef.current;
    if (!editor?.isEditable) return;
    if (format === 'bold') editor.commands.toggleBold();
    else if (format === 'italic') editor.commands.toggleItalic();
    else {
      const { from, to } = editor.state.selection;
      setKind(editor, from, to, bar?.quote ? 'text' : 'quote');
    }
  }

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
      {/* After the text, so Tab reaches it from a selection. */}
      {bar && !readOnly ? <FormatBar {...bar} onToggle={toggle} onClose={() => editorRef.current?.view.focus()} /> : null}
      {open ? <CommandMenu id={menuId} {...open} onChoose={(item) => runRef.current(item)} /> : null}
    </div>
  );
}
