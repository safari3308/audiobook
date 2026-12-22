import { Component, type ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';

interface Props {
  children: ReactNode;
}

/**
 * A part of the page whose code is loaded when first shown. When that fails (Studio stopped, or rebuilt while the
 * tab was open) this says so in its place, and the page around it stays.
 */
export class LoadBoundary extends Component<Props, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 p-6 text-error">
        <p>
          <Trans>This part of the page could not be loaded.</Trans>
        </p>
        <button type="button" onClick={() => window.location.reload()} className="min-h-8 rounded-lg bg-surface-high px-3 text-sm text-primary hover:bg-surface-highest">
          <Trans>Reload the page</Trans>
        </button>
      </div>
    );
  }
}
