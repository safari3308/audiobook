import { useState, type FormEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { BookDetail } from '../api/books';

interface Props {
  book: BookDetail;
  saving: boolean;
  onSave: (meta: { title: string; author: string; language: string }) => void;
}

export function BookMetadataForm({ book, saving, onSave }: Props) {
  const { t } = useLingui();
  const [title, setTitle] = useState(book.title);
  const [author, setAuthor] = useState(book.author);
  const [language, setLanguage] = useState<string>(book.language);

  function submit(e: FormEvent) {
    e.preventDefault();
    onSave({ title, author, language });
  }

  const field = 'mt-1 min-h-11 w-full rounded-xl bg-surface-high px-3';
  return (
    <form onSubmit={submit} className="grid gap-4 rounded-2xl bg-surface-low p-4">
      <label className="text-sm">
        <Trans>Title</Trans>
        <input aria-label={t`Title`} value={title} onChange={(e) => setTitle(e.target.value)} required className={field} />
      </label>
      <label className="text-sm">
        <Trans>Author</Trans>
        <input aria-label={t`Author`} value={author} onChange={(e) => setAuthor(e.target.value)} className={field} />
      </label>
      <label className="text-sm">
        <Trans>Language</Trans>
        <select aria-label={t`Language`} value={language} onChange={(e) => setLanguage(e.target.value)} className={field}>
          <option value="vi">Tiếng Việt</option>
          <option value="en">English</option>
        </select>
      </label>
      <button type="submit" disabled={saving} className="min-h-11 justify-self-start rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50">
        <Trans>Save</Trans>
      </button>
    </form>
  );
}
