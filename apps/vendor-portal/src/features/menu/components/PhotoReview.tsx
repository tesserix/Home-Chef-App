import { useEffect, useState } from 'react';
import { SimpleDialog } from '@/shared/components/ui/Dialog';
import { Button } from '@/shared/components/ui/Button';
import { apiClient } from '@/shared/services/api-client';
import { advice, type Suggestion } from '../../../../../../packages/chef-assist/menu';

export function Preview({ file, className }: { file: File; className: string }) {
  const [src, setSrc] = useState<string>();
  useEffect(() => {
    const url = URL.createObjectURL(file);
    setSrc(url);
    return () => URL.revokeObjectURL(url);
  }, [file]);
  return <img src={src} alt={file.name} className={className} />;
}

export function PhotoReview({
  file,
  remaining,
  canFill,
  finish,
}: {
  file: File;
  remaining: number;
  canFill: boolean;
  finish: (photo?: File, draft?: Suggestion) => void;
}) {
  const [draft, setDraft] = useState<Suggestion | null>();
  const [useText, setUseText] = useState(false);
  useEffect(() => {
    const abort = new AbortController();
    const timer = setTimeout(() => {
      const form = new FormData();
      form.append('file', file);
      apiClient
        .postForm<Suggestion>('/chef/menu/photo-review', form, { signal: abort.signal })
        .then(setDraft)
        .catch(() => setDraft(null));
    }, 0);
    const timeout = setTimeout(() => abort.abort(), 20000);
    return () => {
      clearTimeout(timer);
      clearTimeout(timeout);
      abort.abort();
    };
  }, [file]);
  const selected = useText && canFill && draft ? draft : undefined;
  const enhanced = draft?.jpeg;
  function accept() {
    if (!enhanced) return;
    const bytes = Uint8Array.from(atob(enhanced), (c) => c.charCodeAt(0));
    finish(new File([bytes], 'dish.jpg', { type: 'image/jpeg' }), selected);
  }
  return (
    <SimpleDialog
      open
      title="Review your dish"
      size="lg"
      onOpenChange={(open) => {
        if (!open) finish();
      }}
    >
      <div className="space-y-4">
        <p role="status" className="text-sm">
          {draft === undefined
            ? 'Checking lighting and drafting dish details…'
            : draft
              ? advice[draft.fix]
              : 'Photo check unavailable. You can still keep your original.'}
        </p>
        <div className="flex gap-3 text-sm">
          <figure className="min-w-0 flex-1">
            <Preview file={file} className="h-44 w-full rounded-lg object-contain" />
            <figcaption>Original</figcaption>
          </figure>
          {enhanced && (
            <figure className="min-w-0 flex-1">
              <img
                className="h-44 w-full rounded-lg object-contain"
                alt="Adjusted dish"
                src={'data:image/jpeg;base64,' + enhanced}
              />
              <figcaption>Adjusted</figcaption>
            </figure>
          )}
        </div>
        {canFill && draft && (draft.name || draft.description) && (
          <div className="space-y-2 rounded-lg bg-muted p-3 text-sm">
            <strong>{draft.name}</strong>
            <p>{draft.description}</p>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={useText}
                onChange={(e) => setUseText(e.target.checked)}
              />
              Fill empty fields with this draft
            </label>
            <p>Verify the dish details before saving.</p>
          </div>
        )}
        <div className="flex flex-wrap items-center justify-end gap-3">
          <button type="button" onClick={() => finish()}>
            Remove photo
          </button>
          <Button type="button" onClick={() => finish(file, selected)}>
            Keep original
          </Button>
          {enhanced && (
            <Button type="button" onClick={accept}>
              Use adjusted photo
            </Button>
          )}
        </div>
        {remaining > 1 && <p className="text-xs">{remaining - 1} more to review</p>}
      </div>
    </SimpleDialog>
  );
}
