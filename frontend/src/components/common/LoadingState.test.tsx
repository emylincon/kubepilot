import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { LoadingState } from './LoadingState';

describe('LoadingState', () => {
  it('politely announces a default loading message', () => {
    render(<LoadingState />);

    const status = screen.getByRole('status');
    expect(status).toHaveAttribute('aria-live', 'polite');
    expect(status).toHaveTextContent(/loading/i);
  });

  it('replaces the default with a custom message', () => {
    render(<LoadingState message="Fetching pods" />);

    const status = screen.getByRole('status');
    expect(status).toHaveTextContent('Fetching pods');
    expect(status).not.toHaveTextContent(/loading/i);
  });
});
