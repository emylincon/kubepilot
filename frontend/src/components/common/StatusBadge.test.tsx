import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { StatusBadge } from './StatusBadge';

const STATUSES = [
  { status: 'healthy', label: 'Healthy' },
  { status: 'degraded', label: 'Degraded' },
  { status: 'unhealthy', label: 'Unhealthy' },
  { status: 'unknown', label: 'Unknown' },
] as const;

describe('StatusBadge', () => {
  it.each(STATUSES)('conveys $status as text exposed to assistive technology', (testCase) => {
    render(<StatusBadge status={testCase.status} />);

    expect(screen.getByText(testCase.label).closest('[aria-hidden="true"]')).toBeNull();
  });

  it.each(STATUSES)('pairs $status text with a decorative indicator', ({ status }) => {
    const { container } = render(<StatusBadge status={status} />);

    expect(container.querySelector('[aria-hidden="true"]')).toBeInTheDocument();
  });

  it('preserves the health text alongside a custom label so health is never colour-only', () => {
    const { container } = render(<StatusBadge status="unhealthy" label="CrashLoopBackOff" />);

    expect(screen.getByText('CrashLoopBackOff (Unhealthy)')).toBeInTheDocument();
    expect(container.querySelector('[aria-hidden="true"]')).toBeInTheDocument();
  });

  it('falls back to the default health label when a custom label is empty', () => {
    render(<StatusBadge status="degraded" label="   " />);

    expect(screen.getByText('Degraded')).toBeInTheDocument();
  });
});
