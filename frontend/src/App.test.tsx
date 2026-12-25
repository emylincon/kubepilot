import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { App } from './App';

const SECTIONS = [
  'Overview',
  'Clusters',
  'Workloads',
  'AI Assistant',
  'Incidents',
  'Logs and Events',
  'Knowledge Base',
  'Settings',
] as const;

const NON_DEFAULT_SECTIONS = SECTIONS.filter((section) => section !== 'Overview');

function getPrimaryNavigation(): HTMLElement {
  return screen.getByRole('navigation', { name: 'Primary' });
}

/** Returns navigation controls in DOM order; items may be all links or all buttons. */
function getNavigationItems(): HTMLElement[] {
  const navigation = within(getPrimaryNavigation());
  const links = navigation.queryAllByRole('link');

  return links.length > 0 ? links : navigation.getAllByRole('button');
}

function getNavigationItem(name: string): HTMLElement {
  const navigation = within(getPrimaryNavigation());

  return navigation.queryByRole('link', { name }) ?? navigation.getByRole('button', { name });
}

function expectOnlyActiveSection(name: string): void {
  const currentItems = getNavigationItems().filter((item) => item.hasAttribute('aria-current'));

  expect(currentItems).toEqual([getNavigationItem(name)]);
  expect(currentItems[0]).toHaveAttribute('aria-current', 'page');
}

describe('App', () => {
  describe('layout shell', () => {
    it('renders the banner, sidebar, primary navigation and main landmarks', () => {
      render(<App />);

      expect(screen.getByRole('banner')).toBeInTheDocument();
      expect(screen.getByRole('main')).toBeInTheDocument();
      expect(screen.getByRole('complementary')).toContainElement(getPrimaryNavigation());
    });

    it('shows the KubePilot brand in the top bar', () => {
      render(<App />);

      expect(within(screen.getByRole('banner')).getByText('KubePilot')).toBeInTheDocument();
    });

    it('shows cluster and namespace context in the top bar', () => {
      render(<App />);

      const banner = screen.getByRole('banner');
      expect(banner).toHaveTextContent(/cluster/i);
      expect(banner).toHaveTextContent(/namespace/i);
    });

    it('conveys connection status as text rather than colour alone', () => {
      render(<App />);

      expect(screen.getByRole('banner')).toHaveTextContent(/connected/i);
    });
  });

  describe('primary navigation', () => {
    it('lists every section in the planned order', () => {
      render(<App />);

      const items = getNavigationItems();
      expect(items).toHaveLength(SECTIONS.length);
      SECTIONS.forEach((section, index) => {
        expect(items[index]).toHaveAccessibleName(section);
      });
    });

    it('keeps every item reachable by keyboard', () => {
      render(<App />);

      for (const item of getNavigationItems()) {
        expect(item).toBeEnabled();
        expect(item.tabIndex).toBe(0);
      }
    });

    it('shows Overview as the active section by default', () => {
      render(<App />);

      expectOnlyActiveSection('Overview');
      expect(
        within(screen.getByRole('main')).getByRole('heading', { name: 'Overview' }),
      ).toBeInTheDocument();
    });

    it.each(NON_DEFAULT_SECTIONS)(
      'activates %s and shows its placeholder when selected',
      (name) => {
        render(<App />);

        fireEvent.click(getNavigationItem(name));

        const main = within(screen.getByRole('main'));
        expectOnlyActiveSection(name);
        expect(main.getByRole('heading', { name })).toBeInTheDocument();
        expect(main.queryByRole('heading', { name: 'Overview' })).not.toBeInTheDocument();
      },
    );

    it('returns to Overview after visiting another section', () => {
      render(<App />);

      fireEvent.click(getNavigationItem('Workloads'));
      fireEvent.click(getNavigationItem('Overview'));

      expectOnlyActiveSection('Overview');
      const main = within(screen.getByRole('main'));
      expect(main.getByRole('heading', { name: 'Overview' })).toBeInTheDocument();
      expect(main.queryByRole('heading', { name: 'Workloads' })).not.toBeInTheDocument();
    });

    it('keeps the active section when it is selected again', () => {
      render(<App />);

      fireEvent.click(getNavigationItem('Overview'));

      expectOnlyActiveSection('Overview');
    });
  });
});
