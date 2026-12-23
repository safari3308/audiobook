/** The commands of "/" and of the paragraph handle. */
export type CommandId = 'split-chapter' | 'merge-next' | 'reflow' | 'heading' | 'text' | 'quote' | 'scene-break';

export interface CommandItem {
  id: CommandId;
  label: string;
  /** Why it cannot run here; it is then shown, and does nothing. */
  reason?: string;
}

// Both languages find a command whatever the language of the page.
const NAMES: Record<CommandId, string[]> = {
  'split-chapter': ['split-chapter', 'split chapter', 'tách chương'],
  'merge-next': ['merge-next', 'merge with next', 'gộp chương sau'],
  reflow: ['reflow', 'reflow long paragraphs', 'ngắt đoạn', 'chia lại đoạn'],
  heading: ['heading', 'tiêu đề'],
  text: ['text', 'paragraph', 'đoạn văn', 'văn bản'],
  quote: ['quote', 'trích dẫn'],
  'scene-break': ['scene-break', 'scene break', 'ngắt cảnh'],
};

/** Lower case without Vietnamese accents. */
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').replace(/[đĐ]/g, 'd').toLowerCase();

/** The items whose English or Vietnamese name has a word starting with what was typed after "/". */
export function filterCommands(items: CommandItem[], query: string): CommandItem[] {
  const q = fold(query).replace(/-/g, ' ');
  if (q === '') return items;
  return items.filter((item) => NAMES[item.id].some((name) => ` ${fold(name).replace(/-/g, ' ')}`.includes(` ${q}`) || fold(name).replace(/[- ]/g, '').startsWith(q.replace(/ /g, ''))));
}
