import { useState } from 'react';
import type { EnvVar } from '../api';
import { EyeIcon, EyeOffIcon } from './Icons';
import { parseEnvText, mergeEnvs } from '../lib/env';
import { toast } from './toastBus';

interface EnvEditorProps {
  envs: EnvVar[];
  onChange: (envs: EnvVar[]) => void;
}

// Key/value rows, plus a text box that takes a whole .env file.
export default function EnvEditor({ envs, onChange }: EnvEditorProps) {
  const [shown, setShown] = useState<Set<number>>(new Set());
  const [pasting, setPasting] = useState(false);
  const [text, setText] = useState('');

  function update(i: number, patch: Partial<EnvVar>) {
    onChange(envs.map((e, j) => (j === i ? { ...e, ...patch } : e)));
  }

  function toggle(i: number) {
    setShown(prev => {
      const next = new Set(prev);
      if (!next.delete(i)) next.add(i);
      return next;
    });
  }

  function importText() {
    const imported = parseEnvText(text);
    if (imported.length === 0) {
      toast('No KEY=value lines found', 'error');
      return;
    }
    onChange(mergeEnvs(envs, imported));
    setText('');
    setPasting(false);
  }

  return (
    <div>
      {envs.map((env, i) => {
        const visible = shown.has(i);
        return (
          <div key={i} className="env-row">
            <input placeholder="KEY" aria-label="Variable name" value={env.key} onChange={e => update(i, { key: e.target.value })} />
            <input
              placeholder="value"
              aria-label="Variable value"
              type={visible ? 'text' : 'password'}
              autoComplete="new-password"
              value={env.value}
              onChange={e => update(i, { value: e.target.value })}
            />
            <button
              type="button"
              className="btn btn-quiet btn-small"
              onClick={() => toggle(i)}
              aria-label={visible ? 'Hide value' : 'Show value'}
            >
              {visible ? <EyeOffIcon /> : <EyeIcon />}
            </button>
            <button type="button" className="btn btn-quiet btn-small" onClick={() => onChange(envs.filter((_, j) => j !== i))}>
              Remove
            </button>
          </div>
        );
      })}

      {pasting ? (
        <div>
          <textarea
            className="mono"
            aria-label="Contents of a .env file"
            placeholder={'DATABASE_URL=...\nAPI_KEY=...'}
            rows={5}
            value={text}
            onChange={e => setText(e.target.value)}
            autoFocus
          />
          <div className="actions">
            <button type="button" className="btn btn-small" onClick={importText} disabled={!text.trim()}>Add variables</button>
            <button type="button" className="btn btn-quiet btn-small" onClick={() => setPasting(false)}>Cancel</button>
          </div>
        </div>
      ) : (
        <div className="actions">
          <button type="button" className="btn btn-small" onClick={() => onChange([...envs, { key: '', value: '' }])}>Add a variable</button>
          <button type="button" className="btn btn-quiet btn-small" onClick={() => setPasting(true)}>Paste a .env file</button>
        </div>
      )}
    </div>
  );
}
