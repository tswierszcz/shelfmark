import { useEffect, useState } from "react";

import {
  changeClassification,
  getClassification,
  type Category,
  type Classification,
} from "../lib/catalog";
import { Button } from "./button";

type Props = {
  libraryId: string;
  purl: string;
  categories: Category[];
  onSaved: () => Promise<void>;
  onClose: () => void;
};

export function ClassificationEditor({ libraryId, purl, categories, onSaved, onClose }: Props) {
  const [current, setCurrent] = useState<Classification | null>(null);
  const [scope, setScope] = useState<"library" | "package">("library");
  const [selected, setSelected] = useState<string[]>([]);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    getClassification(libraryId)
      .then((result) => {
        if (!cancelled) {
          setCurrent(result);
          setSelected(result.category_ids ?? []);
        }
      })
      .catch(() => {
        if (!cancelled) setError("Failed to load classification.");
      });
    return () => { cancelled = true; };
  }, [libraryId]);

  async function save(restore: boolean) {
    setSaving(true);
    setError(null);
    try {
      await changeClassification(libraryId, scope, selected, reason, restore);
      await onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save.");
    } finally {
      setSaving(false);
    }
  }

  const scopeDescription = current?.scope === "package"
    ? "all versions"
    : current?.scope === "library" ? "this version" : "no scope";

  return (
    <section
      aria-label="Edit classification"
      className="mt-4 space-y-3 rounded border border-rule bg-bg-soft p-4"
    >
      <h3 className="font-serif text-lg">Classification</h3>
      <p className="break-all font-mono text-sm">{purl}</p>
      {error && <p role="alert" className="text-destructive">{error}</p>}
      {!current && !error && <p>Loading classification…</p>}
      {current && (
        <>
          <p className="text-sm text-ink-faint">
            Current: {current.origin ?? "no classification"} · {current.state} · {scopeDescription}
            {current.author && ` · ${current.author}`}
            {current.release_id && ` · catalog ${current.release_id}`}
          </p>
          {current.reason && <p className="text-sm">{current.reason}</p>}
          <label className="block text-sm">
            Apply to
            <select
              aria-label="Classification scope"
              value={scope}
              disabled={saving}
              onChange={(event) => setScope(event.target.value as "library" | "package")}
              className="ml-2 rounded border border-rule bg-bg-soft p-2"
            >
              <option value="library">This version</option>
              <option value="package">All versions of this package</option>
            </select>
          </label>
          <p className="text-sm text-ink-faint">
            Version overrides take precedence over package decisions.
            Saving replaces the full set at the selected scope.
          </p>
          <fieldset disabled={saving} className="flex flex-wrap gap-3">
            <legend className="mb-2 text-sm">Categories</legend>
            {categories.map((category) => (
              <label key={category.id} className="text-sm">
                <input
                  type="checkbox"
                  checked={selected.includes(category.id)}
                  onChange={(event) => setSelected((previous) => event.target.checked
                    ? [...previous, category.id]
                    : previous.filter((id) => id !== category.id))}
                /> {category.name}
              </label>
            ))}
          </fieldset>
          <label className="block text-sm">
            Reason
            <input
              aria-label="Classification reason"
              value={reason}
              disabled={saving}
              onChange={(event) => setReason(event.target.value)}
              className="mt-1 block w-full rounded border border-rule bg-bg-soft p-2"
            />
          </label>
          <p className="text-sm text-ink-faint">
            An empty set is an explicit decision that blocks inherited categories.
            Restore inheritance removes the override at the selected scope.
          </p>
          <div className="flex flex-wrap gap-2">
            <Button disabled={saving || !reason.trim()} onClick={() => save(false)}>
              Save override
            </Button>
            <Button disabled={saving || !reason.trim()} onClick={() => save(true)}>
              Restore inheritance
            </Button>
          </div>
        </>
      )}
      <Button disabled={saving} onClick={onClose}>Close</Button>
    </section>
  );
}
