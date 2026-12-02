import { useEffect, useState } from 'react';

interface RaidbotsExportProps {
  characterName: string;
  rawSimc: string;
  disabled?: boolean;
}

export function RaidbotsExport({ characterName, rawSimc, disabled = false }: RaidbotsExportProps) {
  const [copyStatus, setCopyStatus] = useState<{ kind: 'success' | 'error'; text: string } | null>(null);

  useEffect(() => {
    setCopyStatus(null);
  }, [rawSimc, characterName]);

  const handleCopy = async () => {
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(rawSimc);
        setCopyStatus({
          kind: 'success',
          text: 'Copied raw .simc to clipboard — ready to paste into raidbots.com Top Gear.',
        });
      } else {
        setCopyStatus({
          kind: 'error',
          text: 'Clipboard API unavailable in this browser context. Select and copy from the box below or click Download .simc.',
        });
      }
    } catch {
      setCopyStatus({
        kind: 'error',
        text: 'Clipboard write was blocked. Select and copy from the box below or click Download .simc.',
      });
    }
  };

  const handleDownload = () => {
    const blob = new Blob([rawSimc], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${characterName.toLowerCase().replace(/[^a-z0-9_-]/g, '_')}.simc`;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  return (
    <section className="card" aria-labelledby="raidbots-export-heading">
      <h2 id="raidbots-export-heading">Option A: Export Raw .simc for Raidbots / QE Live</h2>
      <p className="small-muted" style={{ marginTop: 0 }}>
        Generates your exact current item levels, talents, and bag gear in SimC format (paste into{' '}
        <a href="https://www.raidbots.com/simbot/topgear" target="_blank" rel="noreferrer">
          raidbots.com<span className="sr-only"> (opens in new tab)</span>
        </a>{' '}
        or{' '}
        <a href="https://questionablyepic.com/live/" target="_blank" rel="noreferrer">
          questionablyepic.com/live<span className="sr-only"> (opens in new tab)</span>
        </a>
        ). Upgrade mode settings apply only to local optimization below.
      </p>

      <div className="actions-bar">
        <button type="button" className="primary" onClick={handleCopy} disabled={disabled || !rawSimc}>
          Copy .simc for Raidbots
        </button>
        <button type="button" onClick={handleDownload} disabled={disabled || !rawSimc}>
          Download .simc
        </button>
      </div>

      {copyStatus && (
        <div
          className={`banner ${copyStatus.kind === 'error' ? 'error' : 'success'}`}
          role={copyStatus.kind === 'error' ? 'alert' : 'status'}
        >
          {copyStatus.text}
        </div>
      )}

      <textarea
        className="mono"
        aria-label="Raw SimulationCraft export"
        readOnly
        value={rawSimc}
      />
    </section>
  );
}
