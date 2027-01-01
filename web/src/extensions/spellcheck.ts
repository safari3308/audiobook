import { Extension } from '@tiptap/core';
import type { Node } from '@tiptap/pm/model';
import { Plugin, PluginKey } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import type { SpellIssue } from '../api/spellcheck';
import { paragraphOffsetToPmPos } from '../lib/spellcheck';

export interface SpellcheckMeta {
  issues?: readonly SpellIssue[];
  /** Number of leading paragraphs outside the TipTap document (1 when the Chapter title is read aloud). */
  lead?: number;
  activeId?: string | null;
}

export interface SpellcheckPluginState {
  issues: readonly SpellIssue[];
  lead: number;
  activeId: string | null;
  set: DecorationSet;
}

export interface SpellcheckOptions {
  /** Called when the author clicks an underlined spell issue span. */
  onIssueClick?: (issue: SpellIssue, rect: DOMRect) => void;
}

export const spellcheckKey = new PluginKey<SpellcheckPluginState>('spellcheck');

function buildDecorations(
  doc: Node,
  issues: readonly SpellIssue[],
  lead: number,
  activeId: string | null
): DecorationSet {
  if (issues.length === 0) return DecorationSet.empty;
  const out: Decoration[] = [];
  for (const issue of issues) {
    const pos = paragraphOffsetToPmPos(doc, issue.paragraphIndex, issue.start, issue.end, lead);
    if (!pos) continue;
    const classes = [
      'spell-issue',
      issue.source === 'llm' ? 'spell-issue-llm' : 'spell-issue-offline',
      issue.id === activeId ? 'spell-issue-active' : '',
    ]
      .filter(Boolean)
      .join(' ');
    out.push(
      Decoration.inline(
        pos.from,
        pos.to,
        {
          class: classes,
          'data-spell-id': issue.id,
          'data-spell-source': issue.source,
          'data-spell-kind': issue.kind,
        },
        { spellId: issue.id }
      )
    );
  }
  return DecorationSet.create(doc, out);
}

/**
 * TipTap ProseMirror Decoration extension for inline Spell Check highlights.
 * Renders a wavy red underline for `source: "offline"` and reserves a distinct
 * sky-blue wavy underline for `source: "llm"` (Spec 047).
 */
export const Spellcheck = Extension.create<SpellcheckOptions>({
  name: 'spellcheck',
  addOptions() {
    return {
      onIssueClick: undefined,
    };
  },
  addProseMirrorPlugins() {
    const getOptions = () => this.options;
    return [
      new Plugin<SpellcheckPluginState>({
        key: spellcheckKey,
        state: {
          init: () => ({
            issues: [],
            lead: 0,
            activeId: null,
            set: DecorationSet.empty,
          }),
          apply(tr, value) {
            const meta = tr.getMeta(spellcheckKey) as SpellcheckMeta | undefined;
            if (meta) {
              const issues = meta.issues ?? value.issues;
              const lead = meta.lead ?? value.lead;
              const activeId = meta.activeId !== undefined ? meta.activeId : value.activeId;
              return {
                issues,
                lead,
                activeId,
                set: buildDecorations(tr.doc, issues, lead, activeId),
              };
            }
            if (tr.docChanged && value.issues.length > 0) {
              return {
                ...value,
                set: value.set.map(tr.mapping, tr.doc),
              };
            }
            return value;
          },
        },
        props: {
          decorations(state) {
            return spellcheckKey.getState(state)?.set ?? DecorationSet.empty;
          },
          handleDOMEvents: {
            click(view, event) {
              const onIssueClick = getOptions().onIssueClick;
              if (!onIssueClick) return false;
              const target = event.target as Element | null;
              const span = target?.closest?.('[data-spell-id]') as HTMLElement | null;
              if (!span || !view.dom.contains(span)) return false;
              const id = span.getAttribute('data-spell-id');
              if (!id) return false;
              const state = spellcheckKey.getState(view.state);
              const issue = state?.issues.find((i) => i.id === id);
              if (!issue) return false;
              onIssueClick(issue, span.getBoundingClientRect());
              return false;
            },
          },
        },
      }),
    ];
  },
});
