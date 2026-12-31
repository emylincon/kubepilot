import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { EmptyState } from './EmptyState';

describe('EmptyState', () => {
  it('renders the title as a heading', () => {
    render(<EmptyState title="No pods found" />);

    expect(screen.getByRole('heading', { name: 'No pods found' })).toBeInTheDocument();
  });

  it('renders only the title when optional content is omitted', () => {
    const { container } = render(<EmptyState title="No pods found" />);

    expect(container).toHaveTextContent(/^No pods found$/);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('renders the description', () => {
    render(<EmptyState title="No pods found" description="Try another namespace." />);

    expect(screen.getByText('Try another namespace.')).toBeInTheDocument();
  });

  it('renders a usable action', () => {
    const onClear = vi.fn();
    render(
      <EmptyState
        title="No pods found"
        action={
          <button type="button" onClick={onClear}>
            Clear filters
          </button>
        }
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));

    expect(onClear).toHaveBeenCalledOnce();
  });
});
