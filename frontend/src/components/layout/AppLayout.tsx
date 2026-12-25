import type { ReactNode } from 'react';

export const NAVIGATION_SECTIONS = [
  'Overview',
  'Clusters',
  'Workloads',
  'AI Assistant',
  'Incidents',
  'Logs and Events',
  'Knowledge Base',
  'Settings',
] as const;

export type NavigationSection = (typeof NAVIGATION_SECTIONS)[number];

export interface AppLayoutProps {
  activeSection: NavigationSection;
  onSelectSection: (section: NavigationSection) => void;
  children: ReactNode;
}

const NAV_BUTTON_BASE_CLASS =
  'w-full rounded-md px-3 py-2 text-left text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400';

/**
 * Dark-first SRE operations dashboard layout shell with a top context bar,
 * primary sidebar navigation, and main content region.
 */
export function AppLayout({ activeSection, onSelectSection, children }: AppLayoutProps) {
  return (
    <div className="flex min-h-screen flex-col bg-slate-950 text-slate-100">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-800 bg-slate-900 px-6 py-3">
        <div className="flex items-center gap-3">
          <span className="text-lg font-semibold tracking-tight text-slate-50">KubePilot</span>
          <span className="rounded border border-slate-700 bg-slate-800 px-2 py-0.5 text-xs font-medium text-slate-300">
            Operations
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-4 text-sm text-slate-300">
          <div className="flex items-center gap-1.5">
            <span className="text-slate-400">Cluster:</span>
            <span className="font-medium text-slate-100">local</span>
          </div>
          <div className="flex items-center gap-1.5">
            <span className="text-slate-400">Namespace:</span>
            <span className="font-medium text-slate-100">all</span>
          </div>
          <div className="flex items-center gap-2 rounded-full border border-slate-700 bg-slate-800 px-3 py-1 text-xs font-medium text-amber-300">
            <span className="h-2 w-2 rounded-full bg-amber-400" aria-hidden="true" />
            <span>Disconnected</span>
          </div>
        </div>
      </header>

      <div className="flex flex-1 flex-col md:flex-row">
        <aside className="w-full border-b border-slate-800 bg-slate-900/60 p-4 md:w-64 md:border-r md:border-b-0">
          <nav aria-label="Primary">
            <ul className="space-y-1">
              {NAVIGATION_SECTIONS.map((section) => {
                const isActive = section === activeSection;
                return (
                  <li key={section}>
                    <button
                      type="button"
                      onClick={() => {
                        onSelectSection(section);
                      }}
                      aria-current={isActive ? 'page' : undefined}
                      className={
                        isActive
                          ? `${NAV_BUTTON_BASE_CLASS} border-l-2 border-sky-400 bg-slate-800 font-semibold text-sky-400`
                          : `${NAV_BUTTON_BASE_CLASS} border-l-2 border-transparent font-medium text-slate-300 hover:bg-slate-800/70 hover:text-slate-100`
                      }
                    >
                      {section}
                    </button>
                  </li>
                );
              })}
            </ul>
          </nav>
        </aside>

        <main className="flex-1 p-6">{children}</main>
      </div>
    </div>
  );
}
