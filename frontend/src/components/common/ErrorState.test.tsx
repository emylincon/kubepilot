import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { ErrorState } from './ErrorState';

const MESSAGE = 'Pod payments/payments-api was not found.';
const REQUEST_ID = '0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11';

describe('ErrorState', () => {
  it('announces the message as an alert', () => {
    render(<ErrorState message={MESSAGE} />);

    expect(screen.getByRole('alert')).toHaveTextContent(MESSAGE);
  });

  it('renders a custom title', () => {
    render(<ErrorState title="Unable to load pod" message={MESSAGE} />);

    expect(screen.getByRole('alert')).toHaveTextContent('Unable to load pod');
  });

  it('shows the error code and request ID for support', () => {
    render(<ErrorState message={MESSAGE} code="pod_not_found" requestId={REQUEST_ID} />);

    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('pod_not_found');
    expect(alert).toHaveTextContent(REQUEST_ID);
  });

  it('omits metadata labels and the retry button when they are not provided', () => {
    render(<ErrorState message={MESSAGE} />);

    const alert = screen.getByRole('alert');
    expect(alert).not.toHaveTextContent(/code/i);
    expect(alert).not.toHaveTextContent(/request id/i);
    expect(alert).not.toHaveTextContent('undefined');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('calls onRetry once each time Retry is activated', () => {
    const onRetry = vi.fn();
    render(<ErrorState message={MESSAGE} onRetry={onRetry} />);
    const retry = screen.getByRole('button', { name: 'Retry' });

    expect(onRetry).not.toHaveBeenCalled();
    fireEvent.click(retry);

    expect(onRetry).toHaveBeenCalledOnce();
  });

  it('renders markup in untrusted messages as plain text', () => {
    const message = '<img src="x" alt="injected">';
    render(<ErrorState message={message} />);

    expect(screen.getByRole('alert')).toHaveTextContent(message);
    expect(screen.queryByRole('img', { name: 'injected' })).not.toBeInTheDocument();
  });
});
