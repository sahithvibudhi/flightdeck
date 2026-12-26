import { useState, useRef, useEffect, useCallback } from 'react';
import { isErrorLine } from '../lib/deployLog';
import { toast } from './toastBus';

interface LogViewerProps {
  lines: string[];
  // Name used for the downloaded file, e.g. "my-app.log".
  filename: string;
  // Shown when there are no lines at all.
  emptyText?: string;
  // When the buffer is capped, tells the reader what they're looking at.
  capNotice?: string;
  compact?: boolean;
}

// Errors stand out; flightdeck's own lines step back.
function lineClass(line: string): string | undefined {
  if (/^===.*(fail|giving up|unexpectedly)/i.test(line)) return 'log-error';
  if (line.startsWith('===')) return 'log-stage';
  if (isErrorLine(line)) return 'log-error';
  return undefined;
}

/*
LogViewer renders a terminal pane with the tooling a log actually
needs: filter, copy, download, and follow. Follow auto-scrolls to new
output but steps aside the moment the reader scrolls up; scrolling back
to the bottom re-engages it.
*/
export default function LogViewer({ lines, filename, emptyText = 'No output yet', capNotice, compact = false }: LogViewerProps) {
  const [filter, setFilter] = useState('');
  const [follow, setFollow] = useState(true);
  const paneRef = useRef<HTMLDivElement>(null);

  const visible = filter
    ? lines.filter(l => l.toLowerCase().includes(filter.toLowerCase()))
    : lines;

  useEffect(() => {
    if (follow && paneRef.current) {
      paneRef.current.scrollTop = paneRef.current.scrollHeight;
    }
  }, [visible.length, follow]);

  const onScroll = useCallback(() => {
    const el = paneRef.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 16;
    setFollow(atBottom);
  }, []);

  function download() {
    const blob = new Blob([lines.join('\n') + '\n'], { type: 'text/plain' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
  }

  async function copyAll() {
    try {
      await navigator.clipboard.writeText(visible.join('\n'));
      toast('Copied to clipboard');
    } catch {
      toast('Could not copy to clipboard', 'error');
    }
  }

  return (
    <div className="logviewer">
      <div className="logviewer-toolbar">
        {!compact && <input
          className="logviewer-filter"
          type="search"
          placeholder="Filter"
          value={filter}
          onChange={e => setFilter(e.target.value)}
          aria-label="Filter log lines"
        />}
        <span className="logviewer-count">
          {filter ? `${visible.length} of ${lines.length}` : ''}
        </span>
        <div className="logviewer-actions">
          {!follow && (
            <button
              className="btn btn-small"
              onClick={() => {
                setFollow(true);
                if (paneRef.current) paneRef.current.scrollTop = paneRef.current.scrollHeight;
              }}
            >
              Jump to the newest
            </button>
          )}
          <button className="btn btn-small btn-quiet" onClick={copyAll}>
            Copy
          </button>
          <button className="btn btn-small btn-quiet" onClick={download}>
            Download
          </button>
        </div>
      </div>
      <div
        ref={paneRef}
        className={`log-output ${compact ? 'log-output-compact' : ''}`}
        onScroll={onScroll}
        tabIndex={0}
        aria-label="Log output"
      >
        {visible.length > 0
          ? visible.map((l, i) => <div key={i} className={lineClass(l)}>{l || ' '}</div>)
          : (filter ? 'No lines match.' : emptyText)}
      </div>
      {capNotice && lines.length > 0 && <div className="logviewer-notice">{capNotice}</div>}
    </div>
  );
}
